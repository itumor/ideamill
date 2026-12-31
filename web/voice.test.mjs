// Runs the real page, index.html with app.mjs and voice.mjs, against a small document, microphone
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
  const page = { focused: null, storage, sent: [], uploads: [], tracks: [], text: "Hello there.", refuse: null, failure: null, gate: null, loading: null };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.state = () => page.id("speak-words").textContent;
  page.problem = () => page.id("speak-problem").textContent;
  page.live = () => page.tracks.some((track) => track.live);
  page.hear = (value) => page.node.port.onmessage({ data: new Float32Array(480).fill(value) });
  page.down = () => page.id("speak").fire("pointerdown", { button: 0, pointerId: 1 });
  page.up = () => {
    page.id("speak").fire("pointerup", { button: 0, pointerId: 1 });
    page.id("speak").fire("click", { detail: 1 });
  };
  page.tap = async () => { page.down(); page.up(); await settle(); };
  page.key = (type, key, more) => (page.focused ?? page.root).fire(type, { key, ...more });
  page.blur = () => listeners.blur.forEach((listener) => listener());
  page.tick = async (ms) => { t.mock.timers.tick(ms); await settle(); };
  // say records something until its text is in the field.
  page.say = async (text = page.text) => {
    page.text = text;
    await page.tap();
    page.hear(0.5);
    await page.tap();
  };
  page.type = (text) => {
    page.id("message").value = text;
    page.id("message").fire("input");
  };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    listeners.hashchange.forEach((listener) => listener());
    await settle();
  };

  const sessions = [1, 2].map((n) => ({ id: idOf(n), title: "Same title", created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {} }));
  const fetch = async (url, { method, body, signal }) => {
    const reply = (status, answer) => ({ ok: status < 400, status, json: async () => structuredClone(answer) });
    if (url === "api/transcribe") {
      assert.equal(method, "POST");
      page.uploads.push({ file: body.get("file"), signal });
      if (page.gate) await page.gate;
      return page.failure ? reply(503, { error: page.failure }) : reply(200, { text: page.text });
    }
    if (url === "api/sessions") return reply(200, sessions);
    const [, id, messages] = /^api\/sessions\/([0-9]+)(\/messages)?$/.exec(url);
    if (!messages) {
      if (page.loading) await page.loading;
      return reply(200, sessions.find((s) => s.id === id));
    }
    page.sent.push([Number(id), JSON.parse(body).text]);
    if (page.round) await page.round;
    const session = sessions.find((s) => s.id === id);
    session.messages.push({ role: "ideamill", text: "Go on." });
    return reply(200, session);
  };
  const getUserMedia = async () => {
    if (page.asking) await page.asking;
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
  const window = { addEventListener: (type, listener) => (listeners[type] ??= []).push(listener) };
  const localStorage = { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) };
  Object.assign(globalThis, { document, window, fetch, AudioContext, AudioWorkletNode, MutationObserver, location: { pathname: "/", get hash() { return hash; } } });
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: localStorage });
  page.devices = (mediaDevices) => Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices } });
  page.devices({ getUserMedia });
  loads++;
  await import(`./app.mjs?voice=${loads}`);
  await import(`./voice.mjs?load=${loads}`);
  await settle();
  return page;
}

// gate returns a promise and the function that ends it.
function gate() {
  let release;
  const promise = new Promise((resolve) => { release = resolve; });
  return [promise, release];
}

test("the states ready, listening and writing down each have their own words", async (t) => {
  const page = await open(t);
  assert.match(page.state(), /to speak/);
  await page.tap();
  assert.match(page.state(), /Listening/);
  page.hear(0.5);
  const [wait, release] = gate();
  page.gate = wait;
  await page.tap();
  assert.match(page.state(), /Writing down/);
  assert.equal(page.id("speak").getAttribute("aria-disabled"), "true");
  await page.tap();
  assert.equal(page.uploads.length, 1, "a tap while writing changes nothing");
  release();
  await settle();
  assert.match(page.state(), /to speak/);
  assert.equal(page.id("speak").getAttribute("aria-disabled"), null);
  assert.equal(page.id("speak-news").getAttribute("role"), "status");
});

test("listening shows the level of the sound", async (t) => {
  const page = await open(t);
  const level = page.id("speak-level");
  assert.equal(level.visible, false);
  await page.tap();
  assert.equal(level.visible, true);
  assert.notEqual(level.getAttribute("aria-label"), null);
  page.hear(0.01);
  const low = level.value;
  page.hear(0.5);
  assert.ok(low > 0 && level.value > low && level.value <= 1);
  await page.tap();
  assert.equal(level.visible, false);
});

test("a tap or a hold on the button records", async (t) => {
  const page = await open(t);
  await page.say("By tapping.");
  assert.equal(page.id("message").value, "By tapping.");
  assert.equal(page.live(), false);
  const { file } = page.uploads[0];
  assert.equal(file.type, "audio/wav");
  assert.equal(file.size, 44 + 160 * 2);

  page.type("");
  page.text = "By holding.";
  page.down();
  await settle();
  page.hear(0.5);
  await page.tick(600);
  assert.equal(page.live(), true);
  page.up();
  await settle();
  assert.equal(page.live(), false);
  assert.equal(page.id("message").value, "By holding.");

  // The Enter key and screen readers click without a pointer.
  page.id("speak").fire("click", { detail: 0 });
  await settle();
  assert.match(page.state(), /Listening/);
  page.id("speak").fire("click", { detail: 0 });
  await settle();
  assert.equal(page.live(), false);
});

test("who lets go to allow the microphone goes on as after a tap", async (t) => {
  const page = await open(t);
  const [asking, allow] = gate();
  page.asking = asking;
  page.down();
  await page.tick(3000);
  assert.match(page.state(), /Waiting/);
  page.up();
  allow();
  await settle();
  assert.match(page.state(), /Listening/);
});

test("the space bar records only when no text field has the focus", async (t) => {
  const page = await open(t);
  for (const id of ["message", "rename-name", "archive", "speak-send"]) {
    page.id(id).focus();
    assert.equal(page.key("keydown", " "), true, `the space bar keeps its meaning in ${id}`);
    page.key("keyup", " ");
    await settle();
    assert.equal(page.tracks.length, 0, id);
  }
  for (const id of ["session-title", "speak"]) {
    page.type("");
    page.id(id).focus();
    assert.equal(page.key("keydown", " "), false, "the page does not scroll");
    await settle();
    page.hear(0.5);
    await page.tick(600);
    assert.equal(page.key("keydown", " ", { repeat: true }), false);
    assert.equal(page.live(), true);
    assert.equal(page.key("keyup", " "), false, "no click follows");
    await settle();
    assert.equal(page.live(), false);
    assert.equal(page.id("message").value, "Hello there.", id);
  }
  page.focused = null; // a tap starts and the next one stops
  for (const live of [true, false]) {
    page.key("keydown", " ");
    page.key("keyup", " ");
    await settle();
    assert.equal(page.live(), live);
  }
  page.key("keydown", " ", { ctrlKey: true });
  await settle();
  assert.equal(page.live(), false);

  page.key("keydown", " ");
  await settle();
  await page.tick(600);
  page.blur(); // the key comes up in another window
  await settle();
  assert.equal(page.live(), false);
});

test("the text goes into the field and is sent after 2 seconds", async (t) => {
  const page = await open(t);
  page.id("message").value = "Typed before.";
  await page.say(" A shop. ");
  assert.equal(page.id("message").value, "Typed before. A shop.");
  assert.match(page.id("speak-news").textContent, /2 seconds/);
  await page.tick(1999);
  assert.deepEqual(page.sent, []);
  await page.tick(1);
  assert.deepEqual(page.sent, [[1, "Typed before. A shop."]]);
  assert.equal(page.id("message").value, "");
  assert.equal(page.id("speak-news").textContent, "");
});

test("speaking again before the sending adds to the text", async (t) => {
  const page = await open(t);
  await page.say("One.");
  await page.tick(1000);
  await page.tap();
  await page.tick(5000);
  assert.deepEqual(page.sent, []);
  page.hear(0.5);
  page.text = "Two.";
  await page.tap();
  await page.tick(2000);
  assert.deepEqual(page.sent, [[1, "One. Two."]]);
});

test("an edit or Escape stops the sending", async (t) => {
  const page = await open(t);
  const stops = {
    edit: () => page.type("Changed."),
    escape: () => page.key("keydown", "Escape"),
    "another part of the page writes into the field": () => { page.id("message").value += " More."; },
  };
  for (const [name, stop] of Object.entries(stops)) {
    page.id("message").value = "";
    await page.say();
    await page.tick(1000);
    stop();
    await page.tick(5000);
    assert.deepEqual(page.sent, [], name);
    assert.notEqual(page.id("message").value, "", name);
  }

  // Typing while the words are written down counts as an edit too.
  const [wait, release] = gate();
  page.gate = wait;
  await page.say();
  page.type("Half a");
  release();
  await settle();
  await page.tick(5000);
  assert.equal(page.id("message").value, "Half a Hello there.");
  assert.deepEqual(page.sent, []);
});

test("Escape cancels a recording and its way to text", async (t) => {
  const page = await open(t);
  await page.tap();
  page.hear(0.5);
  page.key("keydown", "Escape");
  await settle();
  assert.equal(page.live(), false);
  assert.equal(page.uploads.length, 0);

  const [wait, release] = gate();
  page.gate = wait;
  await page.say();
  page.key("keydown", "Escape");
  assert.equal(page.uploads[0].signal.aborted, true);
  release();
  await settle();
  assert.equal(page.id("message").value, "");
  assert.match(page.state(), /to speak/);
  assert.equal(page.problem(), "");
});

test("a message sent by hand is not sent twice", async (t) => {
  const page = await open(t);
  await page.say();
  const [round, answer] = gate();
  page.round = round;
  page.id("message-form").requestSubmit();
  await page.tick(5000);
  assert.equal(page.sent.length, 1);

  // While the model works, the next words wait in the field.
  page.type("");
  await page.say("Next.");
  await page.tick(2000);
  assert.equal(page.sent.length, 1);
  assert.match(page.id("speak-news").textContent, /still working/);
  answer();
  await settle();
  assert.equal(page.id("message").value, "Next.");
});

test("the setting turns the sending off", async (t) => {
  const page = await open(t);
  const setting = page.id("speak-send");
  assert.equal(setting.checked, true);
  await page.say();
  setting.checked = false;
  setting.fire("change");
  await page.tick(5000);
  assert.deepEqual(page.sent, [], "also what waits already");

  t.mock.timers.reset();
  const again = await open(t, page.storage);
  assert.equal(again.id("speak-send").checked, false, "the browser keeps it");
  await again.say();
  await again.tick(5000);
  assert.equal(again.id("message").value, "Hello there.");
  assert.deepEqual(again.sent, []);
});

const failures = [
  ["forbidden", (page) => { page.refuse = "NotAllowedError"; }, /Allow the microphone/],
  ["missing", (page) => { page.refuse = "NotFoundError"; }, /Connect a microphone/],
  ["in use", (page) => { page.refuse = "NotReadableError"; }, /other programs/],
  ["an address without microphone", (page) => page.devices(undefined), /localhost/],
  ["no whisper server", (page) => { page.failure = "Start the speech server."; }, /not written down.*Start the speech server\./],
];

// failed opens a page on which speaking has just failed.
async function failed(t, fail) {
  t.mock.timers.reset();
  const page = await open(t);
  fail(page);
  await page.tap();
  if (page.live()) {
    page.hear(0.5);
    await page.tap();
  }
  return page;
}

test("a forbidden microphone, a missing one and no whisper server each get clear words", async (t) => {
  for (const [name, fail, words] of failures) {
    const page = await failed(t, fail);
    assert.match(page.problem(), words, name);
    assert.match(page.problem(), /can still type/, name);
    assert.equal(page.id("speak-problem").getAttribute("role"), "alert");
    assert.match(page.state(), /to speak/, name);
    assert.equal(page.live(), false, name);
  }
});

test("typing works after every failure", async (t) => {
  for (const [name, fail] of failures) {
    const page = await failed(t, fail);
    page.type("Typed.");
    page.id("message-form").requestSubmit();
    await settle();
    assert.deepEqual(page.sent, [[1, "Typed."]], name);
  }
});

test("silence is not sent", async (t) => {
  const page = await open(t);
  await page.say("");
  await page.tick(5000);
  assert.match(page.id("speak-news").textContent, /Nothing was heard/);
  assert.deepEqual(page.sent, []);
});

test("opening another session stops the recording and the sending", async (t) => {
  const page = await open(t);
  await page.tap(); // it listens
  page.hear(0.5);
  await page.go(2);
  assert.equal(page.live(), false);
  assert.equal(page.uploads.length, 0);
  assert.match(page.state(), /to speak/);

  const [wait, release] = gate();
  page.gate = wait;
  await page.say(); // it writes down
  await page.go(1);
  release();
  await settle();
  assert.equal(page.id("message").value, "");

  await page.say("For one."); // it waits for the sending
  await page.go(2);
  await page.tick(5000);
  assert.deepEqual(page.sent, []);
  assert.equal(page.id("message").value, "");
  await page.go(1);
  assert.equal(page.id("message").value, "For one.", "the words wait in their session");

  // While the other session loads, the old one is still in the page.
  const [loading, loaded] = gate();
  page.loading = loading;
  await page.go(2);
  await page.tap();
  assert.equal(page.live(), false);
  loaded();
  await settle();
  await page.tap();
  assert.equal(page.live(), true);
});
