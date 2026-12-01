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
