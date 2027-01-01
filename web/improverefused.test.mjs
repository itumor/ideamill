// Runs the improvement of writespec.mjs with the controls of index.html, when the server refused a part or all of it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startWriteSpec, stopText } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const spec = { last: 1, requirements: [{ id: "R1", scenarios: [] }] };
const session = { id, plan: { tickets: [] }, specs: { h: spec }, revisions: {}, refused: {} };
const report = { score: 88, threshold: 90, failed: [], stop: "no_gain", rounds: 1, calls: 3, asked: 0, changed: false };
const whole = "Ideamill could not use the last improvement, because it did not fit the rules for a specification.";
const part = "Ideamill could not use 3 of 9 changes, because they did not fit the rules for a specification.";

class Element {
  constructor() { Object.assign(this, { attributes: new Map(), listeners: {}, hidden: false, textContent: "" }); }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };

// open shows a session. result is what the server answers to an improvement.
async function open(t, { result, ...more } = {}) {
  const ids = new Map([...html.matchAll(/<[a-z0-9]+ id="(writespec[a-z-]*)"/g)].map(([, name]) => [name, new Element()]));
  const shown = { ...session, ...more };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch, setTimeout: globalThis.setTimeout };
  t.after(() => Object.assign(globalThis, old));
  globalThis.setTimeout = () => {};
  globalThis.document = { getElementById: (name) => ids.get(name) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    if (url === `${api}/readiness`) return Response.json({ plan: shown.plan, plan_sha256: "h" });
    if (url === `${api}/improve`) return Response.json(method === "POST" ? result : { running: false });
    return Response.json(shown);
  };
  const page = startWriteSpec((next) => page.show(next));
  page.show(shown);
  await settle();
  return {
    says: (name) => ids.get(`writespec-${name}`).textContent,
    improve: async () => { ids.get("writespec-improve").listeners.click(); await settle(); },
  };
}

test("a refused improvement is not called no better", async (t) => {
  const page = await open(t, { result: { ...report, refused: whole } });
  await page.improve();
  assert.ok(page.says("working").includes(whole), page.says("working"));
  assert.doesNotMatch(page.says("working"), /nothing better/);
});

test("the refusal stands there after the page was loaded again", async (t) => {
  const revisions = { s: { plan_sha256: "h", spec, stop: "no_gain", rounds: 1 } };
  const page = await open(t, { revisions, refused: { s: whole, other: part } });
  assert.ok(page.says("ended").includes(whole), page.says("ended"));
  assert.doesNotMatch(page.says("ended"), /nothing better|3 of 9/);
});

test("an accepted improvement with fewer points keeps the sentence of today", async (t) => {
  const page = await open(t, { result: report });
  await page.improve();
  assert.match(page.says("working"), /^Improving ended after 1 round: the last one brought nothing better\. The best specification was kept\./);
  // A session of a server without the field says the same.
  const revisions = { s: { plan_sha256: "h", spec, stop: "no_gain", rounds: 1 } };
  const again = await open(t, { revisions, refused: undefined });
  assert.match(again.says("ended"), /the last one brought nothing better/);
});

test("a part that was refused is told beside every other reason", () => {
  assert.equal(stopText({ stop: "passed", rounds: 2, refused: part }), `Improving ended after 2 rounds: the specification is good enough. ${part}`);
});
