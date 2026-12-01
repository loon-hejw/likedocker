export interface SandboxSpec {
  kind?: "session" | "job" | "stage";
  driver?: "container" | "microvm" | "native";
  image?: string;
  storage?: string;
  arch?: string;
  working_dir?: string;
  network?: "none" | "egress";
  writable_root?: boolean;
  allow_package_install?: boolean;
  cpus?: number;
  memory_mib?: number;
  disk_gib?: number;
  hard_disk_quota?: boolean;
  workspace_id?: string;
  args?: string[];
  timeout_seconds?: number;
  policy?: Record<string, unknown>;
  cache_project?: string;
  cache_mounts?: { tool: string; mode: "readonly" | "locked"; lockfile: string }[];
}

export interface Task {
  id: string;
  tenant: string;
  owner: string;
  node_id?: string;
  arch?: string;
  kernel_sha256?: string;
  template_version?: string;
  fork_parent?: string;
  provisioned: boolean;
  deleting?: boolean;
  created_at: string;
  queued_at: string;
  placed_at?: string;
  ready_at?: string;
  first_exec_at?: string;
  disk_ms: number;
  boot_ms: number;
  state: string;
  spec: SandboxSpec & { readonly policy_digest?: string };
  error?: string;
  result?: ExecResult;
}

export interface WorkspaceReport {
  status: string;
  revision: string;
  base_revision: string;
  conflicts?: string[];
}

export interface ExecResult {
  exit_code: number;
  stdout?: string;
  stderr?: string;
  timed_out: boolean;
  truncated: boolean;
  execution_id?: string;
  error?: string;
  outcome_unknown?: boolean;
}

export class APIError extends Error {
  constructor(readonly status: number, message: string, readonly outcomeUnknown = false) {
    super(message);
  }
}

export class Client {
  private readonly base: string;

  constructor(url: string, private readonly token: string, private readonly transport: typeof fetch = fetch, private readonly timeoutMs = 660_000) {
    const address = new URL(url);
    if (address.protocol !== "https:" || address.username || address.password || address.search || address.hash) {
      throw new TypeError("controller URL must be HTTPS");
    }
    if (!Number.isSafeInteger(timeoutMs) || timeoutMs <= 0) throw new RangeError("timeoutMs must be positive");
    this.base = url.replace(/\/+$/, "") + "/v1";
  }

  private id(value: string) {
    if (!/^[0-9a-f]{24}$/.test(value)) throw new TypeError("invalid sandbox ID");
    return value;
  }

  private task(id: string) { return "/sandboxes/" + this.id(id); }

  private async send(method: string, path: string, body?: unknown, key?: string, signal?: AbortSignal, accept = "application/json") {
    const headers = new Headers({ Authorization: "Bearer " + this.token, Accept: accept });
    if (key) headers.set("Idempotency-Key", key);
    if (body !== undefined) headers.set("Content-Type", "application/json");
    const response = await this.transport(this.base + path, {
      method, headers, body: JSON.stringify(body), redirect: "error", signal: signal ?? AbortSignal.timeout(this.timeoutMs),
    });
    if (!response.ok) {
      const problem = await response.json().catch(() => ({}));
      if (path.endsWith("/merge") && response.status === 409 && problem?.status === "conflict") {
        return Response.json(problem);
      }
      throw new APIError(response.status, problem?.error || response.statusText, Boolean(problem?.outcome_unknown));
    }
    return response;
  }

  private async request<T>(method: string, path: string, body?: unknown, key?: string, signal?: AbortSignal): Promise<T> {
    const response = await this.send(method, path, body, key, signal);
    return response.json() as Promise<T>;
  }

  create(spec: SandboxSpec, key: string = crypto.randomUUID()) {
    return this.request<Task>("POST", "/sandboxes", spec, key);
  }

  claim(template: string, workspace?: string, key: string = crypto.randomUUID()) {
    return this.request<Task>("POST", "/sandboxclaims", { template, workspace_id: workspace }, key);
  }

  release(id: string) { return this.request<Task>("DELETE", "/sandboxclaims/" + this.id(id)); }

  get(id: string) {
    return this.request<Task>("GET", this.task(id));
  }

  list(after?: string) {
    const cursor = after === undefined ? "" : "?after=" + this.id(after);
    return this.request<Task[]>("GET", "/sandboxes" + cursor);
  }

  async wait(id: string, state = "running", timeoutMs = 120_000): Promise<Task> {
    const deadline = performance.now() + timeoutMs;
    while (performance.now() < deadline) {
      const remaining = Math.max(1, Math.ceil(deadline - performance.now()));
      const task = await this.request<Task>("GET", this.task(id), undefined, undefined, AbortSignal.timeout(remaining));
      if (task.state === state) return task;
      if (["completed", "failed", "deleted", "faulted"].includes(task.state)) throw new Error(task.error || "sandbox entered " + task.state);
      await new Promise(resolve => setTimeout(resolve, Math.max(0, Math.min(250, deadline - performance.now()))));
    }
    throw new Error(`sandbox ${id} did not reach ${state}`);
  }

  exec(id: string, args: string[], timeoutSeconds = 0) {
    return this.request<ExecResult>("POST", this.task(id) + "/call", { op: "exec", args, timeout_seconds: timeoutSeconds });
  }

  fork(id: string, count = 1, key: string = crypto.randomUUID()) {
    return this.request<{children: string[]}>("POST", this.task(id) + "/fork", {count}, key);
  }

  merge(child: string) { return this.request<WorkspaceReport>("POST", this.task(child) + "/merge"); }

  async workspaceSave(id: string, revision?: string, resolve?: string[]) {
    const result = await this.request<{workspace: WorkspaceReport}>("POST", this.task(id) + "/call", {op: "workspace_save", revision, resolve});
    return result.workspace;
  }

  async workspaceSync(id: string, revision?: string, resolve?: string[]) {
    const result = await this.request<{workspace: WorkspaceReport}>("POST", this.task(id) + "/call", {op: "workspace_sync", revision, resolve});
    return result.workspace;
  }

  async execStream(id: string, args: string[], onOutput: (channel: "stdout" | "stderr", bytes: Uint8Array) => void, timeoutSeconds = 0, signal?: AbortSignal): Promise<ExecResult> {
    const deadline = AbortSignal.timeout(this.timeoutMs);
    const response = await this.send("POST", this.task(id) + "/call", {op: "exec", args, timeout_seconds: timeoutSeconds}, undefined,
      signal ? AbortSignal.any([signal, deadline]) : deadline, "application/vnd.likedocker.exec-ndjson").catch(err => {
        if (err instanceof APIError) throw err;
        throw new APIError(502, "exec outcome unknown after disconnect", true);
      });
    if (!response.body) throw new APIError(502, "exec stream missing", true);
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let pending = "";
    try {
      for (;;) {
        const {done, value} = await reader.read().catch(() => {
          throw new APIError(502, "exec outcome unknown after disconnect", true);
        });
        if (done) throw new APIError(502, "exec outcome unknown after disconnect", true);
        pending += value;
        let end: number;
        while ((end = pending.indexOf("\n")) >= 0) {
          if (end > 12 * 1024 * 1024) throw new APIError(502, "exec record too large", true);
          let frame;
          try {
            frame = JSON.parse(pending.slice(0, end));
          } catch {
            throw new APIError(502, "invalid exec frame", true);
          }
          if (!frame || typeof frame !== "object") throw new APIError(502, "invalid exec frame", true);
          pending = pending.slice(end + 1);
          if (frame.channel === "result" && frame.result && Number.isInteger(frame.result.exit_code)) {
            if (frame.result.error) throw new APIError(502, frame.result.error, !!frame.result.outcome_unknown);
            return frame.result as ExecResult;
          }
          if (frame.channel !== "stdout" && frame.channel !== "stderr") throw new APIError(502, "invalid exec frame", true);
          onOutput(frame.channel, Uint8Array.from(atob(frame.data ?? ""), c => c.charCodeAt(0)));
        }
        if (pending.length > 12 * 1024 * 1024) throw new APIError(502, "exec record too large", true);
      }
    } finally {
      await reader.cancel().catch(() => undefined);
      reader.releaseLock();
    }
  }

  async put(id: string, path: string, bytes: Uint8Array) {
    const chunks: string[] = [];
    for (let i = 0; i < bytes.length; i += 16384) chunks.push(String.fromCharCode(...bytes.subarray(i, i + 16384)));
    await this.request("POST", this.task(id) + "/call", { op: "write", path, data: btoa(chunks.join("")) });
  }

  async read(id: string, path: string) {
    const result = await this.request<{ data?: string }>("POST", this.task(id) + "/call", { op: "read", path });
    return Uint8Array.from(atob(result.data || ""), char => char.charCodeAt(0));
  }

  install(id: string, packages: string[]) {
    return this.request<ExecResult>("POST", this.task(id) + "/install", { packages });
  }

  start(id: string) { return this.request<Task>("POST", this.task(id) + "/start"); }
  stop(id: string) { return this.request<Task>("POST", this.task(id) + "/stop"); }
  remove(id: string) { return this.request<Task>("DELETE", this.task(id)); }
}
