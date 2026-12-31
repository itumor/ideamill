// Runs quality.mjs with the places of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { categoryText, lostText, nameOf, scoreText, startQuality } from "./quality.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const session = { id, stage: "planned", plan: { tickets: [] }, specs: { h: { last: 1, requirements: [] } }, brief: {}, statements: {} };
const finding = { category: "design", severity: "major", place: "Design", evidence: "The depth is small.", wrong: "A topic is missing.", write: "Write it.", lost: 4 };
const blocker = { category: "acceptance", severity: "blocker", place: "R1.1", evidence: "<b>none</b>", wrong: "No scenario.", write: "Write one.", lost: 15 };
const report = (...findings) => ({
  plan_sha256: "h", spec_sha256: "s", score: 81, threshold: 90, findings, failed: findings.filter((f) => f.severity === "blocker").map((f) => f.wrong),
  categories: [{ name: "intent", points: 15, of: 15, counted: true }, { name: "repository", points: 0, of: 0, counted: false }],
});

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
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(quality[a-z-]*)"/g)) ids.set(name, new Element(tag));
  ids.get("quality").hidden = true;
  const page = { calls: [], at: (name) => ids.get(name), answer: () => Response.json(report(blocker, finding)) };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    return page.answer();
  };
  const part = startQuality();
  page.show = async (value) => {
    part.show(value);
    await settle();
  };
  return page;
}

test("score, categories and findings stand below the plan, the worst first", async (t) => {
  assert.ok(html.indexOf('id="quality"') > html.indexOf('id="plan"'));
  const page = open(t);
  await page.show(session);
  assert.deepEqual(page.calls, [`GET api/sessions/${id}/quality`]);
  assert.equal(page.at("quality").hidden, false);
  assert.match(page.at("quality-state").textContent, /81 of 100 points, below the 90.*1 mandatory check failed/);
  assert.deepEqual(page.at("quality-categories").nodes.map((node) => node.textContent), ["Intent: 15 of 15", "Repository: not counted, because the idea has no repo"]);
  const [first, second] = page.at("quality-findings").nodes;
  assert.match(first.textContent, /^Blocker in Acceptance, R1\.1: 15 points lost.*Evidence: <b>none<\/b>.*Write one\./);
  assert.match(second.textContent, /^Major in Design, Design: 4 points lost.*A topic is missing\..*Write it\./);
});

test("without findings only score and categories are shown", async (t) => {
  const page = open(t);
  page.answer = () => Response.json({ ...report(), score: 100 });
  await page.show(session);
  assert.match(page.at("quality-state").textContent, /^100 of 100 points, at least the 90[^.]*\.$/);
  assert.equal(page.at("quality-findings").hidden, true);
  assert.equal(page.at("quality-categories").hidden, false);
});

test("without a specification nothing is asked and nothing is shown", async (t) => {
  const page = open(t);
  for (const other of [null, { id }, { ...session, plan: undefined }, { ...session, specs: {} }]) {
    await page.show(other);
    assert.equal(page.at("quality").hidden, true);
  }
  assert.equal(page.calls.length, 0);
  page.answer = () => Response.json({ error: "Store the requirements first." }, { status: 404 });
  await page.show(session);
  assert.equal(page.at("quality").hidden, true);
});

test("it asks again only after a change that counts", async (t) => {
  const page = open(t);
  await page.show(session);
  await page.show({ ...session, title: "Other" });
  assert.equal(page.calls.length, 1);
  await page.show({ ...session, checks: { S1: { state: "refuted" } } });
  await page.show({ ...session, brief: { outcome: "x" } });
  assert.equal(page.calls.length, 3);
});

test("a slow answer about another session is dropped", async (t) => {
  const page = open(t);
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  page.answer = async () => {
    await gate;
    return Response.json(report(finding));
  };
  await page.show(session);
  await page.show(null);
  release();
  await settle();
  assert.equal(page.at("quality").hidden, true);
});

test("an error is shown and the next change asks again", async (t) => {
  const page = open(t);
  const good = page.answer;
  page.answer = () => Response.json({ error: "Try again." }, { status: 500 });
  await page.show(session);
  assert.equal(page.at("quality-problem").textContent, "Try again.");
  assert.equal(page.at("quality-categories").hidden, true);
  page.answer = good;
  await page.show(session);
  assert.equal(page.at("quality-problem").textContent, "");
  assert.equal(page.at("quality-findings").nodes.length, 2);
});

test("the words fit the numbers", () => {
  assert.equal(lostText(1), "1 point lost");
  assert.equal(lostText(0), "no further points lost");
  assert.equal(nameOf("a_new_one"), "A new one");
  assert.equal(categoryText({ name: "scope", points: 0, of: 11, counted: true }), "Scope: 0 of 11");
  assert.match(scoreText({ score: 90, threshold: 90, failed: ["a", "b"] }), /at least the 90.* 2 mandatory checks failed\.$/);
});
