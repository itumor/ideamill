// Runs the real page, index.html with app.mjs, against a small document and a server written here: the keys that send a message.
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
  await import(`./app.mjs?sendkeys=${++loads}`);
  await settle();
  return page;
}

// start opens an idea. page.sent has the messages that the server got.
async function start(more = {}) {
  const session = { id: idOf(1), title: "Idea", created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {}, ...more };
  const sent = [];
  const page = await open(`#/s/${session.id}`, (method, url, body) => {
    if (url === "api/sessions") return [session];
    if (url.endsWith("/messages")) {
      sent.push(body.text);
      session.messages = [...session.messages, { role: "person", text: body.text }, { role: "ideamill", text: "Go on." }];
    }
    return session;
  });
  page.sent = sent;
  // press returns whether the key still does what it does in a text, which is a new line for Enter.
  page.press = async (more) => {
    const typed = page.id("message").fire("keydown", { key: "Enter", ...more });
    await settle();
    return typed;
  };
  return page;
}

test("Cmd+Enter and Ctrl+Enter send one message and none from an empty field", async () => {
  for (const key of [{ metaKey: true }, { ctrlKey: true }]) {
    const page = await start();
    await page.press(key);
    page.id("message").value = " \n";
    await page.press(key);
    assert.deepEqual(page.sent, []);

    page.id("message").value = "A shop for plants";
    page.id("message").fire("keydown", { key: "Enter", ...key });
    page.id("message").fire("keydown", { key: "Enter", ...key }); // pressed twice before the answer
    assert.equal(await page.press({ ...key, repeat: true }), false);
    assert.deepEqual(page.sent, ["A shop for plants"]);
    assert.equal(page.id("message").value, "");
  }
});

test("a key that is held does not send what was typed for the next message", async () => {
  const page = await start();
  page.id("message").value = "Next";
  await page.press({ metaKey: true, repeat: true });
  assert.deepEqual(page.sent, []);
});

test("Enter alone sends nothing and the label names the keys", async () => {
  const page = await start();
  page.id("message").value = "First line";
  for (const key of [{}, { shiftKey: true }, { ctrlKey: true, isComposing: true }, { ctrlKey: true, altKey: true }]) {
    assert.equal(await page.press(key), true);
  }
  assert.deepEqual(page.sent, []);
  const label = () => page.root.all().find((e) => e.tag === "label" && e.getAttribute("for") === "message").textContent;
  assert.match(label(), /^What do you want to build\?.*Ctrl\+Enter.*Cmd\+Enter/);
  await page.press({ ctrlKey: true });
  assert.match(label(), /^Your message.*Ctrl\+Enter.*Cmd\+Enter/);
});
