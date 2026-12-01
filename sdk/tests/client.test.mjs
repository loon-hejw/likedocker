import test from "node:test";
import assert from "node:assert/strict";
import { Client, APIError } from "../typescript/dist/index.js";

const id = "a".repeat(24);

test("fork sends the caller's retry key and a bounded request", async () => {
  const client = new Client("https://controller.test", "token", async (url, init) => {
    assert.equal(url, "https://controller.test/v1/sandboxes/" + id + "/fork");
    assert.equal(init.headers.get("Idempotency-Key"), "batch");
    assert.deepEqual(JSON.parse(init.body), { count: 2 });
    assert.ok(init.signal instanceof AbortSignal);
    return Response.json({children: [id]});
  });
  assert.deepEqual(await client.fork(id, 2, "batch"), {children: [id]});
});

test("stream decodes channel data and distinguishes a missing result", async () => {
  const frames = [{channel: "stderr", data: "aGk="}, {channel: "result", result: {exit_code: 9}}];
  const client = new Client("https://controller.test", "token", async () =>
    new Response(frames.map(frame => JSON.stringify(frame) + "\n").join("")));
  const output = [];
  const result = await client.execStream(id, ["tool"], (channel, bytes) => output.push([channel, new TextDecoder().decode(bytes)]));
  assert.equal(result.exit_code, 9);
  assert.deepEqual(output, [["stderr", "hi"]]);
  frames[1].result = null;
  await assert.rejects(client.execStream(id, ["tool"], () => {}), e => e instanceof APIError && e.outcomeUnknown);
});

test("disconnect during streaming reports an unknown command outcome", async () => {
  const response = new Response(new ReadableStream({
    start(controller) { controller.error(new TypeError("closed connection")); }
  }));
  const client = new Client("https://controller.test", "token", async () => response);
  await assert.rejects(client.execStream(id, ["work"], () => {}), error => error instanceof APIError && error.outcomeUnknown);
});

test("invalid base64 is an unknown execution outcome", async () => {
  for (const data of [null, "%", 42]) {
    const client = new Client("https://controller.test", "token", async () =>
      new Response(JSON.stringify({channel: "stdout", data}) + "\n"));
    await assert.rejects(client.execStream(id, ["work"], () => assert.fail("invalid output")), e => e instanceof APIError && e.outcomeUnknown);
  }
});

test("claim source, conflict reports and error response headers", async () => {
  const calls = [];
  const replies = [
    Response.json({id}, {headers: {"X-Likedocker-Claim": "warm"}}),
    Response.json({status: "conflict"}, {status: 409}),
    new Response("Unavailable", {status: 503, headers: {"Retry-After": "3"}}),
  ];
  const client = new Client("https://controller.test", "test", async (url, init) => {
    calls.push([url, init]);
    return replies.shift();
  });
  assert.deepEqual(await client.claimWithInfo("python", "project", "batch"), {task: {id}, source: "warm"});
  assert.equal(calls[0][0], "https://controller.test/v1/sandboxclaims");
  assert.equal(calls[0][1].headers.get("Authorization"), "Bearer test");
  assert.equal(calls[0][1].headers.get("Idempotency-Key"), "batch");
  assert.deepEqual(JSON.parse(calls[0][1].body), {template: "python", workspace_id: "project"});
  assert.deepEqual(await client.merge(id), {status: "conflict"});
  await assert.rejects(client.get(id), e => e instanceof APIError && e.message.includes("503") && e.retryAfter === "3");
  assert.equal(calls.length, 3);
});

test("exec options, paginated resources and nodes use v1 wire formats", async () => {
  const calls = [];
  const client = new Client("https://controller.test", "test", async (url, init) => {
    const cmd = JSON.parse(init.body ?? "{}");
    calls.push(cmd);
    if (cmd.op === "exec") {
      if (init.headers.get("Accept").endsWith("ndjson")) return new Response('{"channel":"result","result":{"exit_code":0}}\n');
      return Response.json({exit_code: 0});
    }
    if (url.endsWith("/nodes")) return Response.json([{id: "node-a"}]);
    const data = cmd.op === "execution_log" ? {exit_code: 2} : {entries: [], next: "more"};
    return Response.json({data: btoa(JSON.stringify(data))});
  });
  const opts = {timeoutSeconds: 2, env: ["A=1"], workingDir: "/workspace"};
  await client.exec(id, ["tool"], opts);
  await client.execStream(id, ["tool"], () => {}, opts);
  for (const cmd of calls) assert.deepEqual(cmd, {op: "exec", args: ["tool"], timeout_seconds: 2, env: ["A=1"], working_dir: "/workspace"});
  assert.equal((await client.workspaceTree(id, "src", "a")).next, "more");
  assert.deepEqual(calls.at(-1), {op: "workspace_tree", path: "src", cursor: "a"});
  assert.deepEqual((await client.executionLogs(id)).entries, []);
  assert.equal((await client.executionLog(id, id)).exit_code, 2);
  assert.deepEqual(await client.listNodes(), [{id: "node-a"}]);
});
