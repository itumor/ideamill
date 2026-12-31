// Runs the real page against a small document and a server written here: the choice of the
// mode, for a new idea and in an open session, and the open points of the brief.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { briefParts } from "./interview.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(tag) {
    Object.assign(this, { tagName: tag.toUpperCase(), tag, attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, chosen: null });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get lastElementChild() { return this.children.at(-1) ?? null; }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
  get options() { return this.children.map((o) => o.getAttribute("value")); }
  // A select shows its first option until another one is chosen, and has no other values.
  get value() { return this.chosen ?? (this.tag === "select" ? this.options[0] : ""); }
  set value(value) {
    if (this.tag === "select") assert.ok(this.options.includes(value), `there is no option ${value}`);
    this.chosen = value;
  }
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
    this.childNodes = [];
    this.append(...nodes);
  }
  contains(other) {
    for (let e = other; e; e = e.parent) if (e === this) return true;
    return false;
  }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  focus() {}
  scrollIntoView() {}
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) { for (const listener of this.listeners[type] ?? []) listener({ type, target: this, preventDefault() {} }); }
  choose(value) {
    this.value = value;
    this.fire("change");
  }
}

function parse() {
  const root = new Element("#document");
  let at = root;
  for (const [, close, tag, attributes, text] of html.matchAll(/<(\/?)([a-z][a-z0-9]*)([^>]*)>|([^<]+)/g)) {
    if (text !== undefined) {
      if (text.trim()) at.append(text.trim());
    } else if (close) at = at.parent;
    else {
      const element = new Element(tag);
      for (const [, name, value] of attributes.matchAll(/([a-z-]+)(?:="([^"]*)")?/g)) element.setAttribute(name, value ?? "");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  return root;
}

let loads = 0;

// open loads the page with a session for each entry and shows the first, if there is one.
async function open(...entries) {
  const add = (more) => {
    const session = { id: String(sessions.length + 1), title: "Plants", mode: "guided", created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {}, ...more };
    sessions.push(session);
    return session;
  };
  const sessions = [];
  entries.forEach(add);
  let hash = sessions.length ? "#/s/1" : "";
  let changed;
  const root = parse();
  const page = { root, sessions, sent: [], gate: null, down: false };
  page.id = (id) => root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.go = async (n) => {
    hash = `#/s/${n}`;
    changed();
    await settle();
  };
  const fetch = async (url, { method, body }) => {
    const sent = body && JSON.parse(body);
    if (method !== "GET") page.sent.push(`${method} ${url} ${body}`);
    if (method === "PATCH" && page.gate) await page.gate;
    if (page.down) return { ok: false, status: 500, json: async () => ({ error: "Look at the output of Ideamill." }) };
    let answer = sessions;
    if (method === "POST") answer = add(sent);
    else if (url !== "api/sessions") {
      answer = sessions.find((s) => url === `api/sessions/${s.id}`);
      if (method === "PATCH") Object.assign(answer, sent);
    }
    const text = JSON.stringify(answer);
    return { ok: true, status: 200, json: async () => JSON.parse(text) };
  };
  const document = { title: "", activeElement: null, getElementById: page.id, createElement: (tag) => new Element(tag) };
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  const location = { pathname: "/", get hash() { return hash; }, set hash(value) { hash = value; changed(); } };
  Object.assign(globalThis, { document, window, location, fetch });
  await import(`./app.mjs?mode=${++loads}`);
  await settle();
  return page;
}

async function settle() {
  for (let i = 0; i < 10; i++) await new Promise(setImmediate);
}

// hold lets changes wait until the returned function is called.
function hold(page) {
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  return async () => {
    page.gate = null;
    release();
    await settle();
  };
}

test("both choices have a name and the three modes", async () => {
  const page = await open({});
  for (const id of ["new-mode", "mode"]) {
    assert.deepEqual(page.id(id).options, ["guided", "assisted", "autonomous"]);
    assert.ok(page.root.all().some((e) => e.tag === "label" && e.getAttribute("for") === id && e.textContent !== ""), id);
  }
});

test("a new idea gets the chosen mode, and guided without a choice", async () => {
  const page = await open();
  const create = async (title, mode) => {
    page.id("new-idea").fire("click");
    page.id("new-name").value = title;
    if (mode) page.id("new-mode").value = mode;
    page.id("new-form").fire("submit");
    await settle();
  };
  await create("One", "autonomous");
  assert.equal(page.id("mode").value, "autonomous", "the open session shows it");
  await create("Two");
  assert.deepEqual(page.sessions.map((s) => s.mode), ["autonomous", "guided"], "the last choice does not stay");
});

test("the mode changes in the middle of a session", async () => {
  const page = await open({ mode: "assisted", messages: [{ role: "person", text: "Plants" }, { role: "ideamill", text: "Who?" }] }, {});
  assert.equal(page.id("mode").value, "assisted");
  page.id("message").value = "half a sen";
  page.id("mode").choose("autonomous");
  await settle();
  assert.deepEqual(page.sent, ['PATCH api/sessions/1 {"mode":"autonomous"}']);
  assert.equal(page.id("mode").value, "autonomous");
  assert.match(page.id("done").textContent, /next answer.*autonomous/);
  assert.equal(page.id("message").value, "half a sen", "typed text is kept");

  await page.go(2);
  assert.equal(page.id("mode").value, "guided", "each session has its own");
  await page.go(1);
  assert.equal(page.id("mode").value, "autonomous");
});

test("the newest of quick choices wins", async () => {
  const page = await open({});
  const release = hold(page);
  page.id("mode").choose("assisted");
  page.id("mode").choose("autonomous");
  await release();
  assert.equal(page.sessions[0].mode, "autonomous");
  assert.equal(page.id("mode").value, "autonomous");
  assert.equal(page.sent.length, 2);
});

test("a choice stays with its session when another one opens", async () => {
  const page = await open({}, {});
  const release = hold(page);
  page.id("mode").choose("autonomous");
  await page.go(2);
  assert.equal(page.id("mode").value, "guided");
  await release();
  assert.deepEqual(page.sessions.map((s) => s.mode), ["autonomous", "guided"]);
  assert.equal(page.id("mode").value, "guided");
});

test("a choice that is not saved goes back and says why", async () => {
  const page = await open({ mode: "assisted" });
  page.down = true;
  page.id("mode").choose("autonomous");
  await settle();
  assert.equal(page.id("mode").value, "assisted");
  assert.match(page.id("problem").textContent, /Look at the output/);
});

test("open points have their own part, only when there are some", async () => {
  const titles = (brief) => briefParts(brief).map((part) => part.title);
  for (const brief of [{}, { risks: [] }, { risks: ["Nobody reads it"] }]) assert.ok(!titles(brief).includes("Open points"));

  const brief = { risks: ["Advised against: no need", "Open point: Who <b>pays</b>?", "Nobody reads it"] };
  const items = (title) => briefParts(brief).find((part) => part.title === title).items;
  assert.deepEqual(items("Open points"), ["Who <b>pays</b>?"]);
  assert.deepEqual(items("Risks"), ["Advised against: no need", "Nobody reads it"]);

  const page = await open({ brief });
  const part = page.id("brief").children.find((section) => section.children[0].textContent === "Open points");
  assert.equal(part.children[1].textContent, "Who <b>pays</b>?");
});
