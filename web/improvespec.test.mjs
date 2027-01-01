// Runs the improvement of writespec.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { improvement, progressText, startWriteSpec, stopText } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const spec = { last: 1, requirements: [{ id: "R1", scenarios: [] }] };
const session = { id, plan: { tickets: [] }, specs: { h: spec }, revisions: {} };
const report = { score: 88, threshold: 90, failed: [], stop: "no_gain", rounds: 2, calls: 5, asked: 0, changed: true };

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), listeners: {}, hidden: false, textContent: "" }); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };

// open shows a session. answers has what the server says, by the call; each can wait.
async function open(t, { answers = {}, list, ...more } = {}) {
  const page = { calls: [], ids: new Map(), session: { ...session, ...more }, waits: [] };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(writespec[a-z-]*)"/g)) page.ids.set(name, new Element(tag));
  page.at = (name) => page.ids.get(`writespec-${name}`);
  page.press = async (name) => {
    page.at(name).listeners.click();
    await settle();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch, setTimeout: globalThis.setTimeout };
  t.after(() => Object.assign(globalThis, old));
  globalThis.setTimeout = (next) => { page.waits.push(next); };
  globalThis.document = { getElementById: (name) => page.ids.get(name) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    const call = `${method} ${url}`;
    if (url === `${api}/readiness`) return Response.json({ plan: page.session.plan, plan_sha256: "h" });
    if (call === `GET ${api}`) return Response.json(page.session);
    page.calls.push([call, body && JSON.parse(body)]);
    const [status, answer] = await answers[call](page);
    return Response.json(answer, { status });
  };
  page.part = startWriteSpec((next) => page.part.show(next), list);
  page.part.show(page.session);
  return page;
}

test("the button and the stop stand below the plan", async (t) => {
  assert.match(html, /<button id="writespec-improve" type="button"[^>]*>Improve the specification<\/button>/);
  assert.match(html, /<button id="writespec-stop" type="button"[^>]*>[^<]+<\/button>/);
  const page = await open(t);
  assert.equal(page.at("improve").hidden, false);
  assert.equal(page.at("stop").hidden, true);
  page.part.show({ ...session, specs: {} });
  assert.equal(page.at("improve").hidden, true);
  page.part.show({ ...session, revisions: undefined });
  assert.equal(page.at("improve").hidden, true);
});

test("the page shows the round and the calls, can stop, and says why it ended", async (t) => {
  let end;
  let now = { running: true, round: 0, limit: 3, calls: 1 };
  const page = await open(t, { answers: {
    [`POST ${api}/improve`]: () => new Promise((resolve) => { end = (answer) => resolve([200, answer]); }),
    [`GET ${api}/improve`]: () => [200, now],
    [`POST ${api}/improve/stop`]: () => [200, now],
  } });
  await page.press("improve");
  await page.press("send"); // it runs already
  assert.deepEqual(page.calls[0], [`GET ${api}/improve`, undefined]);
  assert.deepEqual(page.calls.filter(([call]) => call.startsWith("POST")), [[`POST ${api}/improve`, { plan_sha256: "h" }]]);
  assert.match(page.at("working").textContent, /before round 1, 1 call of the model/);
  now = { running: true, round: 2, limit: 3, calls: 4 };
  page.waits.shift()();
  await settle();
  assert.match(page.at("working").textContent, /Round 2 of at most 3, 4 calls of the model/);
  assert.equal(page.at("improve").getAttribute("aria-disabled"), "true");
  assert.equal(page.at("stop").hidden, false);

  await page.press("stop");
  assert.equal(page.calls.at(-1)[0], `POST ${api}/improve/stop`);
  end({ ...report, stop: "stopped", asked: 1 });
  await settle();
  const said = page.at("working").textContent;
  assert.match(said, /you stopped it.*88 of 100 points.*open points for you: 1\..*new approval/);
  assert.equal(page.at("stop").hidden, true);
  assert.equal(page.at("improve").getAttribute("aria-disabled"), null);
  const before = page.calls.length;
  page.waits.shift()();
  await settle();
  assert.equal(page.calls.length, before, "nothing is asked after the end");
});

test("improving is the last step of writing the specification", async (t) => {
  const answers = {
    [`POST ${api}/spec`]: () => [200, { spec }],
    [`POST ${api}/design`]: () => [200, { spec: { design: { depth: "small", parts: [], decisions: [] } } }],
    [`POST ${api}/review`]: () => [200, report],
    [`POST ${api}/improve`]: () => [200, { ...report, stop: "passed", score: 95 }],
    [`GET ${api}/improve`]: () => [200, { running: false }],
  };
  const page = await open(t, { answers, reviews: {} });
  await page.press("send");
  assert.deepEqual(page.calls.filter(([call]) => call.startsWith("POST")).map(([call]) => call.split("/").at(-1)), ["spec", "design", "review", "improve"]);
  assert.match(page.at("working").textContent, /good enough\. 95 of 100/);
});

test("a server without revisions is not asked, and an error is only a problem", async (t) => {
  const error = "Start Ideamill with a model.";
  const page = await open(t, { answers: { [`POST ${api}/improve`]: () => [503, { error }], [`GET ${api}/improve`]: () => [200, { running: false }] } });
  assert.deepEqual(await improvement.run({ ...session, revisions: undefined }, "h"), {});
  assert.deepEqual(await improvement.run({ ...session, specs: {} }, "h"), {});
  assert.equal(page.calls.length, 0);
  assert.deepEqual(await improvement.run(session, "h"), { problem: error });
});

test("the reason stands there after the page was loaded again, as long as the specification is the same", async (t) => {
  const revisions = { s: { plan_sha256: "h", spec, stop: "limit", rounds: 3 } };
  const page = await open(t, { revisions });
  assert.match(page.at("ended").textContent, /after 3 rounds: that is the limit/);
  page.part.show({ ...session, revisions, specs: { h: { ...spec, last: 2 } } });
  assert.equal(page.at("ended").textContent, "");
});

test("each reason has words of its own", () => {
  const texts = ["passed", "limit", "no_gain", "questions", "stopped", "failed", "off"].map((stop) => stopText({ stop, rounds: 1 }));
  assert.equal(new Set(texts).size, texts.length);
  assert.match(texts[0], /after 1 round:/);
  assert.match(progressText({ round: 1, limit: 3, calls: 2 }), /^Round 1 of at most 3, 2 calls/);
});
