// Runs the microphone for an instruction about the plan: the real page, with app.mjs and voice.mjs, against a small document, microphone
// and server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "", watchers: [] });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get lastElementChild() { return this.children.at(-1) ?? null; }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); this.changed("attributes"); }
  removeAttribute(name) { if (this.attributes.delete(name)) this.changed("attributes"); }
  changed(kind) { for (const w of this.watchers) if (w[kind]) queueMicrotask(w.callback); }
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
    this.changed("childList");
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
  setPointerCapture() {}
  requestSubmit() { assert.equal(this.fire("submit"), false, "the form would leave the page"); }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  // fire returns false if a listener prevented what the browser does.
  fire(type, more = {}) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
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

const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(setImmediate); };
const idOf = (n) => String(n).padStart(16, "0");

let loads = 0;

// open loads the page with two sessions and shows the first.
async function open(t, storage = new Map()) {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] });
  let hash = `#/s/${idOf(1)}`;
  const listeners = {};
  const page = { focused: null, storage, sent: [], uploads: [], tracks: [], text: "Hello there.", refuse: null, spoken: [], hushed: 0 };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.problem = () => page.id("speak-problem").textContent;
  page.live = () => page.tracks.some((track) => track.live);
  page.hear = (value) => page.node.port.onmessage({ data: new Float32Array(480).fill(value) });
  page.down = (id) => page.id(id).fire("pointerdown", { button: 0, pointerId: 1 });
  page.up = (id) => {
    page.id(id).fire("pointerup", { button: 0, pointerId: 1 });
    page.id(id).fire("click", { detail: 1 });
  };
  page.tap = async (id) => { page.down(id); page.up(id); await settle(); };
  page.key = (type, key, more) => (page.focused ?? page.root).fire(type, { key, ...more });
  page.tick = async (ms) => { t.mock.timers.tick(ms); await settle(); };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    listeners.hashchange.forEach((listener) => listener());
    await settle();
  };

  const plan = { summary: "", milestones: [], epics: [], tickets: [] };
  const sessions = [1, 2].map((n) => ({ id: idOf(n), title: "Same title", created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {}, plan }));
  const fetch = async (url, { method, body, signal }) => {
    const reply = (status, answer) => ({ ok: status < 400, status, json: async () => structuredClone(answer) });
    if (url === "api/transcribe") {
      assert.equal(method, "POST");
      page.uploads.push({ file: body.get("file"), signal });
      return reply(200, { text: page.text });
    }
    if (url === "api/sessions") return reply(200, sessions);
    if (url.endsWith("/readiness")) return reply(200, { plan, plan_sha256: "abc", approved: false, problems: [], scores: [], waves: [] });
    const [, id, messages] = /^api\/sessions\/([0-9]+)(\/messages)?$/.exec(url);
    if (!messages) {
      return reply(200, sessions.find((s) => s.id === id));
    }
    page.sent.push([Number(id), JSON.parse(body).text]);
    const session = sessions.find((s) => s.id === id);
    session.messages.push({ role: "ideamill", text: "Go on." });
    return reply(200, session);
  };
  const getUserMedia = async () => {
    if (page.refuse) throw new DOMException("no", page.refuse);
    const track = { live: true, stop() { this.live = false; }, addEventListener() {} };
    page.tracks.push(track);
    return { getTracks: () => [track] };
  };
  class AudioContext {
    sampleRate = 48000;
    audioWorklet = { addModule: async () => {} };
    createMediaStreamSource() { return { connect() {} }; }
    async resume() {}
    async close() {}
  }
  class AudioWorkletNode {
    port = {};
    constructor() { page.node = this; }
    connect() {}
  }
  class MutationObserver {
    constructor(callback) { this.callback = callback; }
    observe(element, kinds) { element.watchers.push({ callback: this.callback, ...kinds }); }
  }
  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    addEventListener: (type, listener) => page.root.addEventListener(type, listener),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  const speechSynthesis = { getVoices: () => [], speak: (utterance) => page.spoken.push(utterance.text), cancel: () => { page.hushed++; } };
  const window = { addEventListener: (type, listener) => (listeners[type] ??= []).push(listener), speechSynthesis };
  class SpeechSynthesisUtterance {
    constructor(text) { this.text = text; }
  }
  const localStorage = { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) };
  Object.assign(globalThis, { document, window, fetch, AudioContext, AudioWorkletNode, MutationObserver, SpeechSynthesisUtterance, location: { pathname: "/", get hash() { return hash; } } });
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: localStorage });
  page.devices = (mediaDevices) => Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices } });
  page.devices({ getUserMedia });
  loads++;
  await import(`./app.mjs?planvoice=${loads}`);
  await import(`./voice.mjs?planload=${loads}`);
  await settle();
  return page;
}

const news = (page) => page.id("instruct-speak-news").textContent;

test("the words go into the instruction and are never sent by themselves", async (t) => {
  const page = await open(t);
  page.id("instruct").value = "Typed.";
  await page.tap("instruct-speak");
  assert.match(page.id("instruct-speak-words").textContent, /Listening/);
  assert.equal(page.id("instruct-speak-level").visible, true);
  page.hear(0.5);
  assert.ok(page.id("instruct-speak-level").value > 0);
  page.text = "Split the login ticket.";
  await page.tap("instruct-speak");
  assert.equal(page.id("instruct").value, "Typed. Split the login ticket.");
  assert.match(news(page), /Press Show the changes/);
  assert.match(page.id("instruct-speak-words").textContent, /to speak/);
  await page.tick(5000);
  assert.equal(page.id("message").value, "");
  assert.deepEqual(page.sent, []);
});

test("a hold and the Enter key work too", async (t) => {
  const page = await open(t);
  page.down("instruct-speak");
  await settle();
  page.hear(0.5);
  await page.tick(600);
  page.up("instruct-speak");
  await settle();
  assert.equal(page.id("instruct").value, "Hello there.");
  page.id("instruct-speak").focus();
  assert.equal(page.key("keydown", " "), true, "the space bar presses this button as any other");
  for (const live of [true, false]) {
    page.id("instruct-speak").fire("click", { detail: 0 });
    await settle();
    assert.equal(page.live(), live);
  }
});

test("there is one recording at a time, and Escape cancels it", async (t) => {
  const page = await open(t);
  await page.tap("instruct-speak");
  await page.tap("speak");
  assert.match(page.id("speak-news").textContent, /other recording/);
  assert.equal(page.tracks.length, 1);
  assert.equal(page.live(), true);
  page.key("keydown", "Escape");
  await settle();
  assert.equal(page.live(), false);
  assert.equal(page.id("instruct").value, "");
  assert.match(page.id("instruct-speak-words").textContent, /to speak/);

  await page.tap("speak");
  await page.tap("instruct-speak");
  assert.match(news(page), /other recording/);
  page.hear(0.5);
  await page.tap("speak");
  assert.equal(page.id("message").value, "Hello there.", "the interview works as before");
  await page.tap("instruct-speak"); // the message that waits is kept
  await page.tick(5000);
  assert.deepEqual(page.sent, []);
  assert.equal(page.id("message").value, "Hello there.");
});

test("a failure is said at the button that was pressed", async (t) => {
  const page = await open(t);
  page.refuse = "NotAllowedError";
  await page.tap("instruct-speak");
  assert.match(page.id("instruct-speak-problem").textContent, /Allow the microphone.*can still type/);
  assert.equal(page.problem(), "");
  page.refuse = null;
  page.text = "";
  await page.tap("instruct-speak");
  page.hear(0.5);
  await page.tap("instruct-speak");
  assert.match(news(page), /Nothing was heard/);
});

test("another session gets no words of this one", async (t) => {
  const page = await open(t);
  await page.tap("instruct-speak");
  page.hear(0.5);
  await page.go(2);
  assert.equal(page.live(), false);
  assert.equal(page.uploads.length, 0);
  assert.equal(page.id("instruct").value, "");
});

test("a conversation does not touch the instruction", async (t) => {
  const page = await open(t, new Map([["ideamill.voice.conversation", "on"]]));
  await page.tap("instruct-speak");
  page.hear(0.5);
  await page.tick(3000);
  page.hear(0);
  await page.tick(3000);
  page.hear(0);
  assert.equal(page.live(), true, "silence does not end it");
  page.id("message").value = "Typed.";
  page.id("message-form").requestSubmit(); // the answer comes while the person speaks
  await settle();
  assert.deepEqual(page.spoken, []);
  await page.tap("instruct-speak");
  assert.equal(page.id("instruct").value, "Hello there.");
  assert.equal(page.sent.length, 1);

  page.id("message").value = "Again.";
  page.id("message-form").requestSubmit();
  await settle();
  assert.equal(page.spoken.length, 1);
  await page.tap("instruct-speak"); // stops the voice
  assert.equal(page.hushed > 0, true);
  assert.equal(page.live(), true);
});
