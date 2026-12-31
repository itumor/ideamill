// Runs the step that checks the assumptions, against a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { steps } from "./writespec.mjs";

const id = "0123456789abcdef";
const step = steps.find(({ name }) => name === "assumptions");
const statement = (kind, gone = false) => ({ kind, gone });

function serve(t, answer) {
  const sent = [];
  const old = { location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    sent.push([`${method} ${url}`, JSON.parse(body)]);
    return answer();
  };
  return sent;
}

test("the assumptions are checked after the code is read and before the requirements", () => {
  const names = steps.map(({ name }) => name);
  assert.ok(names.indexOf("read the code") < names.indexOf("assumptions"));
  assert.ok(names.indexOf("assumptions") < names.indexOf("requirements"));
});

test("the step says how many assumptions have which state", async (t) => {
  const checks = { S1: { state: "refuted" }, S2: { state: "unknown" }, S3: { state: "unknown" } };
  const sent = serve(t, () => Response.json({ checks }));
  const { done, problem } = await step.run({ id, statements: { S1: statement("assumption") } }, "h");
  assert.deepEqual(sent, [[`POST api/sessions/${id}/assumptions`, { plan_sha256: "h" }]]);
  assert.match(done, /0 confirmed, 1 refuted, 2 unknown/);
  assert.equal(problem, undefined);
});

test("nothing is sent without an assumption in the brief", async (t) => {
  const sent = serve(t, () => assert.fail("the server was called"));
  for (const statements of [undefined, {}, { S1: statement("risk"), S2: statement("assumption", true) }]) {
    assert.deepEqual(await step.run({ id, statements }, "h"), {});
  }
  assert.equal(sent.length, 0);
});

test("an error does not end the list", async (t) => {
  serve(t, () => Response.json({ error: "Try again." }, { status: 502 }));
  const { problem } = await step.run({ id, statements: { S1: statement("assumption") } }, "h");
  assert.match(problem, /^Try again\..*goes on/);
});
