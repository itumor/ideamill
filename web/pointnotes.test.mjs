// What an open point is about: the card of a Quick start, its spoken summary and the brief show the title of point_notes before
// the text. The real page runs with a document and a server that are written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { briefParts } from "./interview.mjs";
import { openPointsOf, summaryText } from "./roadmap.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, style: {}, value: "", className: "", scrollTop: 0, scrollHeight: 0, clientHeight: 0 });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  set innerHTML(_) { assert.fail("text must not become HTML"); }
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
  remove() {
    if (this.parent) this.parent.childNodes = this.parent.childNodes.filter((n) => n !== this);
    this.parent = null;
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
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) {
    const event = { type, target: this, preventDefault() {} };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
  }
  click() {
    if (this.tag === "a" && !this.parent) { // a download
      this.page.saved.push(this.getAttribute("download"));
      return;
    }
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click");
    if (this.getAttribute("type") !== "submit") return;
    let form = this;
    while (form.tag !== "form") form = form.parent;
    form.fire("submit");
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

const id = "0123456789abcdef";
const text = "This describes visible behaviour of the page. Should it stay?";
const older = "Who pays for the mails?";
const title = "Note on the currency";
const brief = { risks: [`Open point: ${text}`, `Open point: ${older}`, "It can rain"] };
const notes = { q1: { text, title, recommended: "The note stays." } };
const plan = {
  summary: "", milestones: [{ key: "m1", title: "First use", goal: "" }], epics: [{ key: "care", title: "Care", milestone: "m1" }],
  tickets: [{ key: "list", epic: "care", title: "Show the list", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: [text], covers: [] }],
};

const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };
let loads = 0;

// open loads the page with a session that is ready. hash is "#/quick/" for the chat and "#/s/" for the page of the session.
async function open(t, more, hash) {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const session = {
    id, title: "Prices", stage: "planned", mode: "autonomous", repo: "", created: "2027-01-01T00:00:00Z", messages: [], questions: [], brief, plan,
    approvals: {}, issues: {}, doubles: {}, quick_text: { latest: "Prices" }, quick: { latest: { state: "ready", began: "2027-01-01T00:00:00Z", steps: [] } }, ...more,
  };
  const answers = {
    "api/health": { ok: true }, "api/sessions": [{ id, title: session.title, created: session.created, quick_state: "ready" }],
    [`api/sessions/${id}`]: session, [`api/sessions/${id}/quick`]: { ...session.quick.latest, target: {} },
    [`api/sessions/${id}/readiness`]: { plan, plan_sha256: "p", problems: [], waves: [["list"]], scores: [{ key: "list", result: "ready", score: 100, problems: [] }] },
  };
  const fetch = async (url) => {
    const found = answers[url];
    return { ok: Boolean(found), status: found ? 200 : 404, headers: { get: () => "application/json" }, json: async () => structuredClone(found ?? { error: "Not here." }) };
  };
  const page = { focused: null, saved: [] };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : page.root; },
  };
  const window = { addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) };
  Object.assign(globalThis, { document, window, location: { pathname: "/", hash: `${hash}${id}` }, fetch });
  await import(`./app.mjs?pointnotes=${++loads}`);
  await settle();
  return page;
}

const itemsOf = (part) => part.all().filter((e) => e.tag === "li").map((e) => e.textContent);

test("the card shows the title and the text of an open point", async (t) => {
  const page = await open(t, { point_notes: notes }, "#/quick/");
  const items = itemsOf(page.id("roadmap-open"));
  assert.equal(items.length, 2);
  assert.ok(items[0].startsWith(`${title}: ${text}`), items[0]);
  assert.ok(items[1].startsWith(older), items[1]);
});

test("an open point without an entry is shown as today", async (t) => {
  const page = await open(t, {}, "#/quick/"); // an idea of an older version has no point_notes
  const items = itemsOf(page.id("roadmap-open"));
  assert.ok(items[0].startsWith(text), items[0]);
  assert.ok(items[1].startsWith(older), items[1]);
  assert.ok(openPointsOf(brief, plan).every((point) => !("title" in point)));
  assert.match(summaryText({ session: { brief }, report: { plan } }), /2 open points are left that only you can decide\.$/);
  assert.deepEqual(briefParts(brief).find((part) => part.title === "Open points").items, [text, older]);
});

test("the spoken summary says the titles of the open points", () => {
  const say = (point_notes) => summaryText({ session: { brief, point_notes }, report: { plan } });
  assert.match(say(notes), /2 open points are left that only you can decide, among them: Note on the currency\.$/);
  const both = { ...notes, q2: { text: older, title: "The **price** of the mails.", recommended: "" } };
  assert.match(say(both), /2 open points are left that only you can decide: Note on the currency; The price of the mails\.$/);
});

test("the brief shows the title before the text of an open point", async (t) => {
  const page = await open(t, { point_notes: notes }, "#/s/");
  const part = page.id("brief").children.find((section) => section.children[0].textContent === "Open points");
  assert.deepEqual(itemsOf(part), [`${title}: ${text}`, older]);
});

test("a title that the text begins with stands there once", () => {
  const items = (point, name) => briefParts({ risks: [`Open point: ${point}`] }, { q: { text: point, title: name } })[7].items;
  assert.deepEqual(items("The currency: what should it be?", "The currency"), ["The currency: what should it be?"]);
  assert.deepEqual(items("Only mine?", "Who can read it?"), ["Who can read it? Only mine?"]);
  assert.deepEqual(items("Should it stay?", "It is open."), ["It is open: Should it stay?"]);
});
