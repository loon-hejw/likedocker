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
  state: string;
  spec: SandboxSpec;
  error?: string;
  result?: ExecResult;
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

  constructor(url: string, private readonly token: string, private readonly transport: typeof fetch = fetch) {
    const address = new URL(url);
    if (address.protocol !== "https:" || address.username || address.password || address.search || address.hash) {
      throw new TypeError("controller URL must be HTTPS");
    }
    this.base = url.replace(/\/+$/, "") + "/v1";
  }

  private id(value: string) {
    if (!/^[0-9a-f]{24}$/.test(value)) throw new TypeError("invalid sandbox ID");
    return value;
  }

  private task(id: string) { return "/sandboxes/" + this.id(id); }

  private async request<T>(method: string, path: string, body?: unknown, key?: string, signal?: AbortSignal): Promise<T> {
    const headers = new Headers({ Authorization: "Bearer " + this.token, Accept: "application/json" });
    if (key) headers.set("Idempotency-Key", key);
    if (body !== undefined) headers.set("Content-Type", "application/json");
    const response = await this.transport(this.base + path, {
      method, headers, body: JSON.stringify(body), redirect: "error", signal,
    });
    if (!response.ok) {
      const problem = await response.json().catch(() => ({}));
      throw new APIError(response.status, problem?.error || response.statusText, Boolean(problem?.outcome_unknown));
    }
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
