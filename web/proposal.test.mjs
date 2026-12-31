// The parts of the proposal that are still missing: the rule, and their place beside the brief.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { missingParts, startInterview } from "./interview.mjs";

const full = {
  needs: [{ text: "The team needs a reminder" }],
  success: [{ text: "No plant dies in a month" }],
  depends: [{ text: "The chat" }],
  impact: [{ text: "The paper list goes away" }],
  alternatives: [{ text: "There is none" }],
};

test("a part without an entry is named", () => {
  assert.deepEqual(missingParts(full), [], "none is an answer");
  assert.deepEqual(missingParts({ ...full, success: undefined }), ["How success is measured"]);
  assert.deepEqual(missingParts({ ...full, success: [{ text: " " }] }), ["How success is measured"]);
  assert.equal(missingParts({}).length, 5);
  assert.deepEqual(missingParts(undefined), []);
});

test("the page has a place of its own below the brief", () => {
  const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
  assert.match(html, /<div id="brief"><\/div>\s*<section id="missing" aria-labelledby="missing-title" hidden>/);
  assert.match(html, /<ul id="missing-parts"><\/ul>/);
});

// A stand-in for each element. It knows only what these tests use.
class Element {
  constructor(tag) { Object.assign(this, { tagName: tag.toUpperCase(), children: [], dataset: {}, value: "", textContent: "", hidden: true }); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  contains() { return false; }
  setAttribute() {}
  removeAttribute() {}
  addEventListener() {}
}

test("the page shows what is missing, and hides the place when nothing is", () => {
  const elements = new Map();
  const byId = (id) => {
    if (!elements.has(id)) elements.set(id, new Element("div"));
    return elements.get(id);
  };
  globalThis.window = new Element("window");
  globalThis.document = { getElementById: byId, createElement: (tag) => new Element(tag) };
  const { show } = startInterview(() => {});
  const names = () => byId("missing-parts").children.map((item) => item.textContent);

  show({ id: "1", proposal: { ...full, success: [] } });
  assert.deepEqual(names(), ["How success is measured"]);
  assert.equal(byId("missing").hidden, false);
  show({ id: "1", proposal: full });
  assert.equal(byId("missing").hidden, true);
  show({ id: "2" });
  assert.equal(byId("missing").hidden, true, "a session without a proposal");
});
