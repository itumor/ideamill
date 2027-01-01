// Runs the real page, index.html with app.mjs, and loads it again with words in the message field. Document, storage,
// microphone and server are written here and know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "", writes: 0 });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get lastElementChild() { return this.children.at(-1) ?? null; }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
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
    this.writes++;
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
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return true;
  }
  focus() { if (this.visible) this.page.focused = this; }
  scrollIntoView() {}
  setPointerCapture() {}
  requestSubmit() { this.fire("submit"); }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) {
    const event = { type, target: this, preventDefault() {}, stopPropagation() {}, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
  }
  // click does what a person can do: only visible buttons.
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click", { detail: 0 });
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
      element.checked = element.attributes.has("checked");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  return root;
}

const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };

const id = "0123456789abcdef";
const other = "0123456789abcde0";
const nothing = { running: false, name: "" };

// newTab is what outlives a load of the page: the storage of the tab and the sessions of the server.
function newTab() {
  const kept = new Map();
  return {
    kept,
    storage: { getItem: (key) => kept.get(key) ?? null, setItem: (key, value) => kept.set(key, String(value)), removeItem: (key) => kept.delete(key) },
    sessions: [id, other].map((one) => ({ id: one, title: "Plants", stage: "interview", created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {} })),
    step: nothing, sent: [], error: null, gate: null,
  };
}

let loads = 0;

// open loads the page in the tab; calling it again is a reload. With voice it can record too.
async function open(t, tab, { voice = false, storage = () => tab.storage } = {}) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval", "Date"] });
  const page = { focused: null, hash: `#/s/${id}`, listeners: {} };
  page.root = parse(page);
  const ids = new Map(page.root.all().map((e) => [e.getAttribute("id"), e]));
  page.id = (name) => ids.get(name) ?? null;
  page.field = () => page.id("message").value;
  page.type = (text) => { page.id("message").value = text; page.id("message").fire("input"); };
  page.tick = async (ms) => { t.mock.timers.tick(ms); await settle(); };
  page.press = async (name) => { page.id(name).click(); await settle(); };
  page.go = async (to) => {
    page.hash = `#/s/${to}`;
    for (const listener of page.listeners.hashchange) listener();
    await settle();
  };
  const answer = async (method, url, body) => {
    if (url === "api/sessions") return [200, tab.sessions];
    if (url === "api/transcribe") return [200, { text: "A garden." }];
    const [, one, what] = /^api\/sessions\/([0-9a-f]+)(?:\/(.*))?$/.exec(url) ?? [];
    const session = tab.sessions.find((s) => s.id === one);
    if (session && !what) return [200, session];
    if (what === "step") return [200, tab.step];
    if (what !== "messages") return [404, { error: "There is none." }];
    const { text } = JSON.parse(body);
    tab.sent.push(text);
    if (tab.gate) await tab.gate;
    if (tab.error) return [502, { error: tab.error }];
    session.messages = [...session.messages, { role: "person", text }, { role: "ideamill", text: "Go on." }];
    return [200, session];
  };
  const put = (name, value) => Object.defineProperty(globalThis, name, { configurable: true, writable: true, value });
  put("fetch", async (url, { method, body }) => {
    const [status, value] = await answer(method, url, body);
    return Response.json(value, { status });
  });
  put("document", {
    title: "", visibilityState: "visible", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    addEventListener: (type, listener) => page.root.addEventListener(type, listener),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  });
  put("window", { addEventListener: (type, listener) => (page.listeners[type] ??= []).push(listener), get sessionStorage() { return storage(); } });
  put("location", { pathname: "/", get hash() { return page.hash; } });
  loads++;
  await import(`./app.mjs?draft=${loads}`);
  if (voice) {
    put("localStorage", { getItem: () => "off", setItem() {} }); // what was said is not sent by itself
    put("navigator", { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop() {}, addEventListener() {} }] }) } });
    put("AudioContext", class {
      sampleRate = 48000;
      audioWorklet = { addModule: async () => {} };
      createMediaStreamSource() { return { connect() {} }; }
      async resume() {}
      async close() {}
    });
    put("AudioWorkletNode", class {
      port = {};
      constructor() { page.node = this; }
      connect() {}
    });
    put("MutationObserver", class { observe() {} });
    await import(`./voice.mjs?draft=${loads}`);
  }
  await settle();
  return page;
}

test("a typed text survives a reload and is gone after it was sent", async (t) => {
  const tab = newTab();
  let page = await open(t, tab);
  page.type("A shop for plants");
  await page.go(other);
  assert.equal(page.field(), "", "each idea has its own");
  page.type("Something else");

  page = await open(t, tab);
  assert.equal(page.field(), "A shop for plants");
  await page.press("send");
  assert.deepEqual(tab.sent, ["A shop for plants"]);
  assert.equal(page.field(), "");
  page = await open(t, tab);
  assert.equal(page.field(), "");
  await page.go(other);
  assert.equal(page.field(), "Something else");
});

test("a message that failed is still there after a reload", async (t) => {
  const tab = newTab();
  let page = await open(t, tab);
  tab.error = "The model failed.";
  page.type("A shop");
  await page.press("send");
  page = await open(t, tab);
  assert.equal(page.field(), "A shop");
});

test("a message that is answered after a reload leaves the field, and what was typed below it stays", async (t) => {
  const tab = newTab();
  tab.gate = new Promise(() => {}); // the first page never gets the answer
  let page = await open(t, tab);
  page.type("A shop");
  await page.press("send");
  page.type("A shop\nAnd a garden");
  tab.step = { running: true, name: "interview", began: new Date().toISOString() };
  page = await open(t, tab);
  assert.equal(page.field(), "A shop\nAnd a garden", "it can still fail");
  tab.sessions[0].messages = [{ role: "person", text: "A shop" }, { role: "ideamill", text: "Go on." }];
  tab.step = nothing;
  await page.tick(2000);
  assert.equal(page.field(), "And a garden");
  page = await open(t, tab);
  assert.equal(page.field(), "And a garden");
});

test("spoken words survive a reload", async (t) => {
  const tab = newTab();
  let page = await open(t, tab, { voice: true });
  await page.press("speak");
  page.node.port.onmessage({ data: new Float32Array(480).fill(0.5) });
  await page.press("speak");
  assert.equal(page.field(), "A garden.");
  page = await open(t, tab);
  assert.equal(page.field(), "A garden.");
});

test("a message can be sent when sessionStorage throws", async (t) => {
  const refuse = () => { throw new DOMException("no", "SecurityError"); };
  const broken = { getItem: refuse, setItem: refuse, removeItem: refuse };
  for (const storage of [refuse, () => broken, () => undefined]) {
    const tab = newTab();
    const page = await open(t, tab, { storage });
    page.type("A shop");
    await page.press("send");
    assert.deepEqual(tab.sent, ["A shop"]);
    assert.equal(page.field(), "");
    assert.equal(page.id("messages").children.length, 2);
  }
});

test("a broken entry in the storage counts as none", async (t) => {
  const tab = newTab();
  for (const entry of ["{", "7", '{"text": 7}', "null"]) {
    tab.kept.set(`ideamill.draft.${id}`, entry);
    assert.equal((await open(t, tab)).field(), "");
  }
});
