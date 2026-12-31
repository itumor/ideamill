// Runs trace.mjs with the places of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { coverageText, gapsText, kindText, startTrace } from "./trace.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const session = { id, stage: "planned", plan: { tickets: [] }, specs: { h: { last: 1, requirements: [] } }, statements: {}, issues: {} };
const gap = { kind: "not_specified", numbers: ["S2"], text: "Write a requirement for S2.", critical: false };
const report = (...gaps) => ({ plan_sha256: "h", spec_sha256: "s", links: [], gaps, needed: 4, covered: 3 });

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], hidden: false, className: "" }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

function open(t) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(trace[a-z-]*)"/g)) ids.set(name, new Element(tag));
  ids.get("trace").hidden = true;
  const page = { calls: [], at: (name) => ids.get(name), answer: () => Response.json(report(gap)) };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    return page.answer();
  };
  const part = startTrace();
  page.show = async (value) => {
    part.show(value);
    await settle();
  };
  return page;
}

test("coverage and gaps stand below the plan", async (t) => {
  assert.ok(html.indexOf('id="trace"') > html.indexOf('id="plan"'));
  const page = open(t);
  page.answer = () => Response.json(report(gap, { kind: "double", numbers: ["R1", "R4"], text: "<b>Keep one.</b>", critical: true }));
  await page.show(session);
  assert.deepEqual(page.calls, [`GET api/sessions/${id}/trace`]);
  assert.equal(page.at("trace").hidden, false);
  assert.match(page.at("trace-state").textContent, /3 of 4 confirmed statements.*2 gaps, 1 of them critical/);
  const [first, second] = page.at("trace-gaps").nodes;
  assert.match(first.textContent, /S2.*Write a requirement for S2\./);
  assert.doesNotMatch(first.textContent, /Critical/);
  assert.match(second.textContent, /Double: R1, R4 Critical<b>Keep one/);
});

test("without gaps the page says so", async (t) => {
  const page = open(t);
  page.answer = () => Response.json(report());
  await page.show(session);
  assert.equal(page.at("trace").hidden, false);
  assert.equal(page.at("trace-gaps").hidden, true);
  assert.match(page.at("trace-state").textContent, /Nothing is missing/);
});

test("without a specification nothing is asked and nothing is shown", async (t) => {
  const page = open(t);
  for (const other of [null, { id }, { ...session, plan: undefined }, { ...session, specs: undefined }, { ...session, specs: {} }]) {
    await page.show(other);
    assert.equal(page.at("trace").hidden, true);
  }
  assert.equal(page.calls.length, 0);
  page.answer = () => Response.json({ error: "Store the requirements first." }, { status: 404 });
  await page.show(session);
  assert.equal(page.at("trace").hidden, true);
});

test("it asks again only after a change", async (t) => {
  const page = open(t);
  await page.show(session);
  await page.show({ ...session, title: "Other" });
  assert.equal(page.calls.length, 1);
  await page.show({ ...session, statements: { S1: {} } });
  assert.equal(page.calls.length, 2);
});

test("a slow answer about another session is dropped", async (t) => {
  const page = open(t);
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  page.answer = async () => {
    await gate;
    return Response.json(report(gap));
  };
  await page.show(session);
  await page.show(null);
  release();
  await settle();
  assert.equal(page.at("trace").hidden, true);
});

test("an error is shown and the next change asks again", async (t) => {
  const page = open(t);
  const good = page.answer;
  page.answer = () => Response.json({ error: "Try again." }, { status: 500 });
  await page.show(session);
  assert.equal(page.at("trace-problem").textContent, "Try again.");
  assert.equal(page.at("trace-gaps").hidden, true);
  page.answer = good;
  await page.show(session);
  assert.equal(page.at("trace-problem").textContent, "");
  assert.equal(page.at("trace-gaps").nodes.length, 1);
});

test("the sentences fit the numbers", () => {
  assert.match(coverageText({ needed: 1, covered: 1 }), /^1 of 1 confirmed statement leads/);
  assert.match(coverageText({ needed: 0, covered: 0 }), /no confirmed statement/);
  assert.equal(gapsText([gap]), "1 gap, none of them critical.");
  assert.equal(kindText("constructor"), "constructor");
  assert.equal(kindText("not_built"), "No ticket");
});
