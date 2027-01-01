// Runs the real page, index.html with app.mjs, against a small document and a server written here: archived ideas.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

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
    if (this.fire("click") && this.tag === "a") this.page.go(this.href);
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
const idOf = (n) => String(n).padStart(16, "0");
let loads = 0;

// open loads the page at an address. answer gets the method, the address and the body of a call and returns what the server says.
async function open(hash, answer) {
  let changed;
  const page = { focused: null };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.go = (to) => {
    hash = to;
    setImmediate(() => changed());
  };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.active = () => document.activeElement;
  const fetch = async (url, { method, body }) => Response.json(await answer(method, url, body && JSON.parse(body)));
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  const location = { pathname: "/", get hash() { return hash; }, set hash(to) { page.go(to); } };
  Object.assign(globalThis, { document, window, location, fetch });
  await import(`./app.mjs?archived=${++loads}`);
  await settle();
  return page;
}

// start opens the start page with one idea for each entry, which says whether it is archived.
async function start(...archived) {
  const sessions = archived.map((over, i) => ({
    id: idOf(i + 1), title: `Idea ${i + 1}`, created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {}, archived: over,
  }));
  const page = await open("", (method, url, body) => {
    if (url === "api/sessions") return sessions;
    const session = sessions.find(({ id }) => url === `api/sessions/${id}`);
    assert.ok(session, `unexpected call ${url}`);
    return method === "PATCH" ? Object.assign(session, body) : session;
  });
  page.sessions = sessions;
  page.links = (list) => page.id(list).all().filter((e) => e.tag === "a" && e.visible);
  page.titles = (list) => page.links(list).map((link) => link.children[0].textContent);
  return page;
}

test("an archived idea is opened with two clicks and brought back", async () => {
  const page = await start(true, false, true);
  assert.deepEqual(page.titles("sessions"), ["Idea 2"]);
  assert.deepEqual(page.titles("archived"), []);
  assert.equal(page.text("archived-show"), "Show archived (2)");

  page.id("archived-show").click();
  assert.deepEqual(page.titles("archived"), ["Idea 1", "Idea 3"]);
  page.links("archived")[0].click();
  await settle();
  assert.equal(page.text("session-title"), "Idea 1");
  assert.equal(page.links("archived")[0].getAttribute("aria-current"), "page");

  assert.equal(page.text("archive"), "Bring back");
  page.id("archive").click();
  await settle();
  assert.equal(page.sessions[0].archived, false);
  assert.deepEqual(page.titles("sessions"), ["Idea 1", "Idea 2"]);
  assert.deepEqual(page.titles("archived"), ["Idea 3"]);
  assert.equal(page.text("archived-show"), "Show archived (1)");
});

test("without archived ideas there is no button", async () => {
  for (const ideas of [[], [false, false]]) {
    const page = await start(...ideas);
    assert.equal(page.id("archived-show").visible, false);
    assert.equal(page.id("archived").visible, false);
  }
});

test("the button closes the list again, and the list closes with its last idea", async () => {
  const page = await start(true);
  const button = page.id("archived-show");
  assert.equal(button.getAttribute("aria-expanded"), "false");
  button.click();
  assert.equal(button.getAttribute("aria-expanded"), "true");
  button.click();
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(page.id("archived").visible, false);

  button.click();
  page.links("archived")[0].click();
  await settle();
  page.id("archive").click();
  await settle();
  assert.equal(button.visible, false);
  page.id("archive").click(); // the first archived one again
  await settle();
  assert.equal(button.visible, true);
  assert.equal(page.id("archived").visible, false);
});
