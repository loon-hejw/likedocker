const test = require("node:test");
const assert = require("node:assert");
const { greeting, VERSION } = require("./main.js");

test("greeting", () => {
  const g = greeting();
  assert.ok(g.startsWith("hello from likedocker CI"));
  assert.ok(g.includes(VERSION));
});
