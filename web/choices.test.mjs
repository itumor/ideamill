// What Ideamill chose for small questions: the rule, the card of Quick start, an earlier card and the brief. It runs the
// modules with a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { briefParts, choicesTitle, smallChoices, startInterview, unconfirmed } from "./interview.mjs";
import { assumptionsOf, choicesOf } from "./roadmap.mjs";
import { drawEarlier, startRoadmap } from "./roadmappage.mjs";

const id = "0123456789abcdef";
const sorted = "The list is sorted by name. Why: People look for a name.";
const wrong = "For a wrong number the page shows: Enter 1 to 99. Why: It helps.";
const assumed = "The team is small. Why: Nobody said more.";
const statement = (number, text) => [number, { id: number, kind: "assumption", text, gone: false }];
const plan = { milestones: [], epics: [{ key: "e", title: "Epic" }], tickets: [{ key: "t", epic: "e", title: "Ticket", open: [] }] };
const sessionWith = (more = {}) => ({
  id, title: "Plants", stage: "planned", repo: "octo/shop", messages: [], questions: [], plan, issues: {}, doubles: {}, checks: {},
  brief: { assumptions: [assumed, sorted, wrong] },
  statements: Object.fromEntries([statement("S1", assumed), statement("S2", sorted), statement("S3", wrong)]),
  settled: {
    a: { question: "How?", answer: "The list is sorted by name.", by: "ideamill", reason: "People look for a name." },
    b: { question: "What?", answer: "For a wrong number the page shows: Enter 1 to 99.", by: "ideamill", reason: "It helps." },
  },
  small_choices: { a: sorted, b: wrong }, ...more,
});

// A stand-in for each element. It knows only what these tests use.
class Element {
  constructor(page, tag) { Object.assign(this, { page, tagName: tag.toUpperCase(), nodes: [], listeners: {}, attributes: {}, dataset: {}, value: "", hidden: false }); }
  get children() { return this.nodes.filter((node) => node instanceof Element); }
  get lastElementChild() { return this.children.at(-1); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [String(text)] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  contains(other) { return this.all().includes(other); }
  getAttribute(name) { return this.attributes[name] ?? null; }
  setAttribute(name, value) { this.attributes[name] = value; }
  removeAttribute(name) { delete this.attributes[name]; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() { this.page.focused = this; }
  all() { return [this, ...this.children.flatMap((child) => child.all())]; }
  part(title) { return this.all().find((e) => e.tagName === "SECTION" && e.children[0]?.textContent === title); }
}

function open(t, answer = () => ({})) {
  const elements = new Map();
  const page = { focused: null };
  page.at = (name) => {
    if (!elements.has(name)) elements.set(name, new Element(page, "div"));
    return elements.get(name);
  };
  const names = ["document", "window", "location", "fetch"];
  const old = names.map((name) => [name, globalThis[name]]);
  t.after(() => { for (const [name, value] of old) globalThis[name] = value; });
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(page, tag), get activeElement() { return page.focused; } };
  globalThis.window = new Element(page, "window");
  globalThis.location = { pathname: "/", hash: "" };
  globalThis.fetch = async (url) => Response.json(answer(url));
  return page;
}

test("a choice counts only as long as it is the answer of Ideamill", () => {
  const counts = (more) => smallChoices(sessionWith(more)).includes(sorted);
  const settled = (one) => ({ settled: { a: { answer: "The list is sorted by name.", by: "ideamill", ...one } } });
  assert.ok(counts());
  assert.ok(!counts({ small_choices: undefined }), "a session of an older version");
  assert.ok(!counts({ settled: {} }));
  assert.ok(!counts(settled({ by: "person" })));
  assert.ok(!counts(settled({ answer: "The list is sorted by date." })));
  for (const state of ["refuted", "unknown", "confirmed"]) assert.ok(!counts({ checks: { S2: { state } } }), state);
});

test("nobody is asked to confirm a choice", () => {
  assert.deepEqual(unconfirmed(sessionWith()), [assumed]);
  assert.deepEqual(unconfirmed(sessionWith({ small_choices: {} })), [assumed, sorted, wrong]);
});

test("other words make an assumption of a choice", () => {
  const session = sessionWith({ brief: { assumptions: ["The list is sorted by date."] } });
  assert.deepEqual(choicesOf(session.brief, smallChoices(session)), []);
  assert.equal(assumptionsOf(session.brief, smallChoices(session)).length, 1);
});

test("the card shows each choice under a heading of its own", async (t) => {
  const page = open(t, (url) => (url.endsWith("/readiness") ? { plan, plan_sha256: "p", spec_sha256: "s", waves: [["t"]], scores: [], problems: [] } : {}));
  const card = startRoadmap({ reload() {}, announce() {} });
  const run = { state: "ready", target: { repo: "octo/shop", public: false } };
  await card.show(sessionWith(), run);
  const view = page.at("roadmap-view");
  const chosen = view.part(choicesTitle).textContent;
  assert.equal(choicesTitle, "Small things that Ideamill chose. Say so if one is wrong.");
  assert.match(chosen, /sorted by name\. Why: People look/);
  assert.match(chosen, /Enter 1 to 99\. Why: It helps/);
  assert.doesNotMatch(chosen, /team is small/);
  assert.match(view.part("What Ideamill assumed").textContent, /team is small/);
  assert.doesNotMatch(view.part("What Ideamill assumed").textContent, /sorted|Enter/);

  await card.show(sessionWith({ brief: { assumptions: [sorted] } }), run);
  assert.equal(view.part("What Ideamill assumed"), undefined);
  assert.ok(view.part(choicesTitle));
  // The code can say something about it later, and then the card is drawn again although the brief is the same.
  await card.show(sessionWith({ brief: { assumptions: [sorted] }, checks: { S2: { state: "refuted" } } }), run);
  assert.equal(view.part(choicesTitle), undefined);
  assert.match(view.part("What Ideamill assumed").textContent, /sorted/);
});

test("an earlier card shows the choices apart too", (t) => {
  open(t);
  const stored = { plan, repo: "octo/shop", stage: "planned", assumptions: [assumed, sorted], risks: [], waves: [], results: {}, issues: {}, doubles: {} };
  const card = drawEarlier(stored, smallChoices(sessionWith()));
  assert.match(card.part(choicesTitle).textContent, /sorted by name/);
  assert.doesNotMatch(card.part("What Ideamill assumed").textContent, /sorted/);
  assert.match(drawEarlier(stored).part("What Ideamill assumed").textContent, /sorted/);
});

test("the brief shows a choice without Confirm, and it can be corrected", (t) => {
  const page = open(t);
  startInterview(() => {}).show(sessionWith());
  const brief = page.at("brief");
  const buttons = (part, name) => part.all().filter((e) => e.tagName === "BUTTON" && e.textContent === name);
  const chosen = brief.part(choicesTitle);
  assert.equal(buttons(chosen, "Confirm").length, 0);
  assert.equal(buttons(chosen, "Correct").length, 2);
  assert.equal(buttons(brief.part("Assumptions"), "Confirm").length, 1);
  assert.equal(buttons(brief, "Confirm all").length, 0, "one assumption is left");
  buttons(chosen, "Correct")[0].listeners.click();
  assert.equal(page.at("message").value, `This assumption is not right: ${sorted}\nInstead: `);
  assert.ok(!briefParts({ assumptions: [assumed] }).some(({ title }) => title === choicesTitle));
});
