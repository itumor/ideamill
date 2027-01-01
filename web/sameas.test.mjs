// Questions that the model found to ask the same: the page shows, counts and sends each group once. The real page runs with
// a document and a server that are written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { placeOf, signatureOf } from "./quality.mjs";
import { openPointsOf, summaryText } from "./roadmap.mjs";
import { openQuestions } from "./settle.mjs";

const first = "Who may open the page: everybody at home, or only certain people?";
const second = "May guests in your home open the page without a login?";
const groups = { q1: [first, second] };
const ticket = (key, ...open) => ({
  key, epic: "care", title: `Title ${key}`, goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open, covers: [],
});
const planOf = (...tickets) => ({
  summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }], tickets,
});
const plan = planOf(ticket("list", second), ticket("send", "How is it sorted?", first));

test("a group is one open question with all of its tickets", () => {
  const list = openQuestions({ plan, same_questions: groups });
  assert.deepEqual(list.map(({ text, tickets }) => [text, tickets]), [[first, ["list", "send"]], ["How is it sorted?", ["send"]]]);
  assert.equal(openQuestions({ plan }).length, 3, "without a group nothing changes");
  assert.equal(openQuestions({ plan: planOf(ticket("list", second)), same_questions: groups })[0].text, second, "the other one is not open any more");
});

test("the card of a Quick start shows a group once", () => {
  const brief = { risks: [`Open point: ${second}`, `Open point: ${first}`] };
  const both = planOf(ticket("list", first, second), ticket("send", second));
  const points = openPointsOf(brief, both, groups);
  assert.deepEqual(points.map(({ text }) => text), [first]);
  assert.equal(points[0].tickets.length, 2, "each ticket is named once");
  assert.equal(openPointsOf(brief, both).length, 2);
  assert.match(summaryText({ session: { brief, same_questions: groups }, report: { plan: both } }), /1 open point is left/);
});

test("the quality leads to the question in each wording and is read again after grouping", () => {
  const session = { id: "x", plan, same_questions: groups };
  for (const text of [first, second]) assert.equal(placeOf(session, "open", { place: "Brief", text: `Decide: "${text}".` }), "settle-title");
  assert.notEqual(signatureOf(session), signatureOf({ ...session, same_questions: {} }));
});

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "" });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get lastElementChild() { return this.children.at(-1) ?? null; }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
  get href() { return this.getAttribute("href"); }
  set href(value) { this.setAttribute("href", value); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) {
    for (const node of nodes) {
      if (node instanceof Element) node.parent = this;
      this.childNodes.push(node);
    }
  }
  replaceChildren(...nodes) {
    for (const child of this.children) child.parent = null;
    this.childNodes = [];
    this.append(...nodes);
  }
  contains(other) {
    for (let e = other; e; e = e.parent) if (e === this) return true;
    return false;
  }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  get visible() {
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return this.page.root.contains(this);
  }
  focus() { if (this.visible) this.page.focused = this; }
  scrollIntoView() {}
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  // fire returns whether the browser does what it does by itself.
  fire(type, more = {}) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
  // click does what a person can do: only what is visible, and a link opens its address.
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    if (this.fire("click") && this.tag === "a") this.page.go(this.href);
    if (this.getAttribute("type") === "submit") this.closest("form").requestSubmit();
  }
  closest(tag) { return this.tag === tag ? this : this.parent.closest(tag); }
  // type writes into a field.
  type(text) {
    this.value = text;
    this.fire("input");
  }
  // requestSubmit stops at an empty required field, as a browser does.
  requestSubmit() {
    if (this.all().some((e) => e.attributes.has("required") && e.value === "")) return;
    assert.equal(this.fire("submit"), false, "the form would leave the page");
  }
}

function parse(page) {
  const root = new Element(page, "#document");
  let at = root;
  for (const [, close, tag, attributes, text] of html.matchAll(/<(\/?)([a-z][a-z0-9]*)([^>]*)>|([^<]+)/g)) {
    if (text !== undefined) {
      if (text.trim()) at.append(text.trim());
    } else if (close) at = at.parent;
    else {
      const element = new Element(page, tag);
      for (const [, name, value] of attributes.matchAll(/([a-z-]+)(?:="([^"]*)")?/g)) element.setAttribute(name, value ?? "");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  return root;
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
const id = "0123456789abcdef";

test("the page shows two questions that ask the same once, and sends one answer", async () => {
  const entry = (text, answer) => ({ text, question: `Plain: ${text}`, answer, reason: "It is a home.", for: "person" });
  let session = {
    id, title: "Plants", stage: "planned", repo: "", created: "2027-01-01T10:00:00Z", messages: [], questions: [], brief: {}, approvals: {}, issues: {}, settled: {},
    plan: planOf(ticket("list", second), ticket("send", first)), same_questions: groups,
    recommendations: { q1: entry(first, "Everybody at home can open it."), q2: entry(second, "Guests can open it.") },
  };
  const sent = [];
  const answer = (url, body) => {
    const what = url.split("/")[3] ?? "";
    if (url === "api/sessions") return [session];
    if (what === "settle") {
      sent.push(body);
      session = { ...session, plan: planOf(ticket("list"), ticket("send")), same_questions: {}, recommendations: {} };
      return { session, settled: 1, questions: [] };
    }
    if (what === "readiness") return { plan: session.plan, plan_sha256: "h", approved: false, problems: [], waves: [], scores: [] };
    if (what === "step") return { running: false, name: "" };
    return what === "" ? session : null;
  };
  const page = { focused: null };
  page.root = parse(page);
  const find = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  const document = { title: "", getElementById: find, createElement: (tag) => new Element(page, tag), get activeElement() { return page.focused; } };
  const fetch = async (url, { body }) => {
    const value = answer(url, body && JSON.parse(body));
    return value ? Response.json(value) : Response.json({ error: "There is none." }, { status: 404 });
  };
  const sessionStorage = { getItem: () => null, setItem() {}, removeItem() {} };
  Object.assign(globalThis, { document, window: { confirm: () => true, addEventListener() {}, sessionStorage }, location: { pathname: "/", hash: `#/s/${id}` }, fetch });
  await import("./app.mjs?sameas");
  await settle();

  const cards = () => find("settle-questions").children;
  assert.equal(cards().length, 1);
  assert.ok(cards()[0].textContent.includes("Everybody at home can open it."));
  assert.equal(find("settle-state").textContent, "1 question is open.");
  find("settle-all").click();
  await settle();
  assert.deepEqual(sent.map(({ answers }) => answers.map((one) => one.id)), [["q1"]]);
  assert.equal(cards().length, 0);
  assert.equal(find("settle-state").textContent, "No question is open.");
});
