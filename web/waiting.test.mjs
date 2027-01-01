// A finding for which a question is open stays in the list and says that it waits.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { costText, startQuality } from "./quality.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const session = { id: "0123456789abcdef", stage: "planned", plan: { tickets: [] }, specs: { h: { last: 1, requirements: [] } }, brief: {}, statements: {} };
const finding = { category: "specification", severity: "major", place: "R1", evidence: "nobody else", wrong: "Nobody is named.", write: "Name them." };
const findings = [{ ...finding, lost: 4, waits: false }, { ...finding, place: "R2", lost: 0, waits: true }];

class Element {
  constructor() { Object.assign(this, { nodes: [], hidden: false }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

test("a finding that waits says so instead of its points", () => {
  assert.match(costText({ lost: 0, waits: true }), /waits for an answer/);
  assert.equal(costText({ lost: 4, waits: false }), "4 points lost");
  assert.equal(costText({ lost: 0 }), "no further points lost");
});

test("the page still shows the finding, and asks again after a new question", async (t) => {
  const ids = new Map([...html.matchAll(/id="(quality[a-z-]*)"/g)].map(([, name]) => [name, new Element()]));
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  let calls = 0;
  globalThis.document = { getElementById: (name) => ids.get(name), createElement: () => new Element() };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async () => {
    calls++;
    return Response.json({ score: 92, threshold: 90, findings, failed: [], categories: [] });
  };
  const part = startQuality();
  part.show(session);
  await settle();
  const [first, second] = ids.get("quality-findings").nodes.map((node) => node.textContent);
  assert.match(first, /R1: 4 points lost/);
  assert.match(second, /R2: waits for an answer.*Nobody is named\./);
  part.show({ ...session, revisions: { s: { time: "2027-01-01T00:00:00Z", asked: [{ text: "Who?", place: "R1", quote: "nobody else" }] } } });
  await settle();
  assert.equal(calls, 2);
});
