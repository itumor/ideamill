// Runs the last step of writespec.mjs and what quality.mjs shows of it, with the places of index.html against a small
// document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startQuality } from "./quality.mjs";
import { startWriteSpec, steps } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const session = { id, plan: { tickets: [] }, specs: { h: { requirements: [] } }, reviews: {} };
const finding = {
  category: "specification", severity: "major", place: "R1", evidence: '"a mail is sent" against "no <b>mail</b> is sent"',
  wrong: "Both cannot hold.", write: "Write one of them. Only you can decide: Which one?", lost: 4,
};
const report = { score: 81, threshold: 90, failed: [], findings: [finding], categories: [] };

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], hidden: false, className: "", listeners: {} }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  setAttribute() {}
  removeAttribute() {}
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };
const step = steps.at(-1);

function open(t, answer) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="((?:quality|writespec)[a-z-]*)"/g)) ids.set(name, new Element(tag));
  const page = { calls: [], session, at: (name) => ids.get(name) };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    page.calls.push([`${method} ${url}`, body && JSON.parse(body)]);
    if (url === `${api}/readiness`) return Response.json({ plan: page.session.plan, plan_sha256: "h" });
    if (url === `${api}/quality`) return Response.json(Object.keys(page.session.reviews).length ? report : { ...report, score: 85, findings: [] });
    return method === "GET" ? Response.json(page.session) : answer(page);
  };
  return page;
}

test("the review is the last step and sends the hash of the plan", async (t) => {
  assert.equal(step.name, "another look at the whole");
  const page = open(t, () => Response.json(report));
  const { done, problem } = await step.run(session, "h");
  assert.deepEqual(page.calls, [[`POST ${api}/review`, { plan_sha256: "h" }]]);
  assert.match(done, /81 of 100 points/);
  assert.equal(problem, undefined);
});

test("without the field reviews or a specification nothing is asked", async (t) => {
  const page = open(t);
  for (const other of [{ ...session, reviews: undefined }, { ...session, specs: {} }, { ...session, specs: { old: {} } }]) {
    assert.deepEqual(await step.run(other, "h"), {});
  }
  assert.equal(page.calls.length, 0);
});

test("a review that fails is a problem that says what to do", async (t) => {
  const error = "Start Ideamill with a model, then write the specification again.";
  open(t, () => Response.json({ error }, { status: 503 }));
  assert.deepEqual(await step.run(session, "h"), { problem: error });
});

test("after the review its findings stand under the score as text", async (t) => {
  const page = open(t, (p) => {
    p.session = { ...session, reviews: { s: { plan_sha256: "h", findings: [finding] } } };
    return Response.json(report);
  });
  const quality = startQuality();
  const write = startWriteSpec((next) => {
    write.show(next);
    quality.show(next);
  }, [step]);
  write.show(session);
  quality.show(session);
  await settle();
  assert.equal(page.at("quality-findings").nodes.length, 0);
  page.at("writespec-send").listeners.click();
  await settle();
  assert.match(page.at("writespec-working").textContent, /81 of 100/);
  const [item] = page.at("quality-findings").nodes;
  assert.match(item.textContent, /R1: 4 points lost.*Both cannot hold\..*"a mail is sent" against "no <b>mail<\/b> is sent".*Which one\?/);
});
