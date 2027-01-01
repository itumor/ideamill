// Runs the microphone buttons of the real page, index.html with app.mjs and voice.mjs, without a speech server and after a
// failed writing down. Document, microphone and server are written here and know only what these tests use.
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
const command = "whisper-server -m ggml-base.bin -l auto --port 9000";
const model = "https://models.example/ggml-base.bin";
const buttons = { speak: "message", "instruct-speak": "instruct", "feedback-speak": "feedback-text" };

let loads = 0;

// open loads the page with two published sessions and shows the first. page.health is the answer of Ideamill, or a
// function that gives it.
async function open(t, health) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] });
  let hash = `#/s/${idOf(1)}`;
  const listeners = {};
  const page = { health, focused: null, asked: 0, uploads: [], tracks: [], stored: [], sent: 0, text: "Hello there.", failure: null, gate: null };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.live = () => page.tracks.some((track) => track.live);
  page.hear = (value) => page.node.port.onmessage({ data: new Float32Array(480).fill(value) });
  page.tap = async (id = "speak") => {
    page.id(id).fire("pointerdown", { button: 0, pointerId: 1 });
    page.id(id).fire("pointerup", { button: 0, pointerId: 1 });
    page.id(id).fire("click", { detail: 1 });
    await settle();
  };
  page.click = async (id) => {
    assert.equal(page.id(id).visible, true, `${id} is hidden`);
    page.id(id).fire("click", { detail: 1 });
    await settle();
  };
  page.say = async (id = "speak", level = 0.5) => {
    await page.tap(id);
    page.hear(level);
    await page.tap(id);
  };
  page.tick = async (ms) => { t.mock.timers.tick(ms); await settle(); };
  page.escape = async () => { page.root.fire("keydown", { key: "Escape" }); await settle(); };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    listeners.hashchange.forEach((listener) => listener());
    await settle();
  };

  const plan = { summary: "", milestones: [], epics: [], tickets: [] };
  const sessions = [1, 2].map((n) => ({ id: idOf(n), title: `Idea ${n}`, created: "2026-01-01T00:00:00Z", stage: "published", messages: [], questions: [], brief: {}, plan, feedback: {} }));
  const fetch = async (url, { body, signal }) => {
    const reply = (status, answer) => ({ ok: status < 400, status, json: async () => structuredClone(answer) });
    if (url === "api/health") return reply(200, await (typeof page.health === "function" ? page.health() : page.health));
    if (url === "api/speech") return reply(200, { command, model, hint: "Ideamill expects it <b>there</b>." });
    if (url === "api/transcribe") {
      page.uploads.push({ bytes: Buffer.from(await body.get("file").arrayBuffer()), signal });
      if (page.gate) await page.gate;
      return page.failure ? reply(503, { error: page.failure }) : reply(200, { text: page.text });
    }
    if (url === "api/sessions") return reply(200, sessions);
    if (url.endsWith("/readiness")) return reply(200, { plan, plan_sha256: "abc", approved: false, problems: [], scores: [], waves: [] });
    if (url.endsWith("/messages")) page.sent++;
    const session = sessions.find((s) => url === `api/sessions/${s.id}` || url === `api/sessions/${s.id}/messages`);
    return session ? reply(200, session) : reply(404, { error: "Not here." });
  };
  const getUserMedia = async () => {
    page.asked++;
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
  const localStorage = { getItem: () => null, setItem: (...what) => page.stored.push(what) };
  Object.assign(globalThis, { document, window, fetch, AudioContext, AudioWorkletNode, MutationObserver, location: { pathname: "/", get hash() { return hash; } } });
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: localStorage });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices: { getUserMedia } } });
  loads++;
  await import(`./app.mjs?speech=${loads}`);
  await import(`./voice.mjs?speech=${loads}`);
  await settle();
  return page;
}

// show makes the place of a button visible, whatever the parts around it decided.
function show(page, id) {
  for (let e = page.id(id).parent; e; e = e.parent) e.hidden = false;
}

const hint = (page, id = "speak") => page.id(`${id}-hint`).textContent;
const down = { ok: true, speech: false };
const up = { ok: true, speech: true };

test("without speech a press asks for no microphone and shows the command", async (t) => {
  const page = await open(t, down);
  await page.tap();
  assert.equal(page.asked, 0);
  const all = hint(page);
  for (const part of ["No speech server runs", "You can still type", command, model, "<b>there</b>"]) assert.ok(all.includes(part), part);
  assert.equal(page.id("speak-hint").visible, true);
  assert.equal(page.id("speak-hint").getAttribute("role"), "alert");
  assert.match(page.id("speak-words").textContent, /to speak/);
});

test("when health cannot be read the button records", async (t) => {
  for (const [name, health] of Object.entries({
    "an error": () => { throw new Error("gone"); },
    "no field": { ok: true },
    "no content": undefined,
  })) {
    const page = await open(t, health);
    await page.say();
    assert.equal(page.asked, 1, name);
    assert.equal(page.id("message").value, "Hello there.", name);
    assert.equal(hint(page), "", name);
  }
  const slow = await open(t, () => new Promise(() => {}));
  await slow.tap();
  assert.equal(slow.asked, 0);
  await slow.tick(2000);
  assert.equal(slow.live(), true, "no answer in time");
});

test("after the speech server started the next press records", async (t) => {
  const page = await open(t, down);
  await page.tap();
  assert.notEqual(hint(page), "");
  page.health = up;
  await page.tap();
  assert.equal(page.live(), true);
  assert.equal(hint(page), "");
  page.hear(0.5);
  await page.tap();
  assert.equal(page.id("message").value, "Hello there.");
});

test("Escape while the page asks for the speech server starts nothing", async (t) => {
  let answer;
  const page = await open(t, up);
  page.health = () => new Promise((resolve) => { answer = resolve; });
  await page.tap();
  await page.escape();
  answer(up);
  await settle();
  assert.equal(page.asked, 0);
  assert.match(page.id("speak-words").textContent, /to speak/);
});

test("every microphone button checks for speech first", async (t) => {
  const places = [...html.matchAll(/<button id="([a-z-]*speak)"/g)].map(([, id]) => id);
  assert.deepEqual(places.toSorted(), Object.keys(buttons).toSorted(), "a new button belongs into this test");
  const page = await open(t, down);
  for (const id of places) {
    show(page, id);
    await page.tap(id);
    assert.equal(page.asked, 0, id);
    for (const other of places) assert.equal(hint(page, other).includes(command), other === id, `${id}: ${other}`);
  }
  page.health = up;
  for (const id of places) {
    await page.say(id);
    assert.equal(page.id(buttons[id]).value, "Hello there.", id);
  }
});

test("try again sends the same recording and its words stand in the field", async (t) => {
  const page = await open(t, up);
  for (const [i, [id, field]] of Object.entries(buttons).entries()) {
    show(page, id);
    page.uploads = [];
    page.failure = "Start the speech server.";
    await page.say(id, 0.1 * (i + 1));
    assert.match(page.id(`${id}-problem`).textContent, /not written down.*Start the speech server/);
    assert.equal(page.id(field).value, "");
    await page.click(`${id}-again`);
    assert.equal(page.id(`${id}-kept`).visible, true, "it stays after a second failure");

    page.failure = null;
    const asked = page.asked;
    await page.click(`${id}-again`);
    assert.equal(page.asked, asked, "nobody has to speak again");
    assert.equal(page.uploads.length, 3);
    assert.ok(page.uploads[0].bytes.length > 44);
    for (const { bytes } of page.uploads) assert.ok(bytes.equals(page.uploads[0].bytes));
    assert.equal(page.id(field).value, "Hello there.");
    assert.equal(page.id(`${id}-kept`).visible, false);
    assert.equal(page.id(`${id}-problem`).textContent, "");
  }
  assert.deepEqual(page.stored, []);
});

test("a kept recording is dropped by a new one or by discarding and not by the hint", async (t) => {
  const page = await open(t, up);
  const kept = () => page.id("speak-kept").visible;
  page.failure = "Start the speech server.";
  await page.say();
  page.health = down;
  await page.tap();
  assert.notEqual(hint(page), "");
  assert.equal(kept(), true, "the hint drops nothing");

  page.health = up;
  await page.tap();
  assert.equal(page.live(), true);
  await page.escape();
  assert.equal(kept(), false, "a new one started");

  await page.say();
  assert.equal(kept(), true);
  await page.click("speak-discard");
  assert.equal(kept(), false);
  assert.equal(page.focused, page.id("speak"));
  const sent = page.uploads.length;
  page.id("speak-again").fire("click");
  await settle();
  assert.equal(page.uploads.length, sent);
});

test("Escape stops trying again and keeps the recording", async (t) => {
  const page = await open(t, up);
  page.failure = "Start the speech server.";
  await page.say();
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  page.failure = null;
  await page.click("speak-again");
  assert.equal(page.id("speak-kept").visible, false, "one call at a time");
  await page.escape();
  assert.equal(page.uploads[1].signal.aborted, true);
  release();
  await settle();
  assert.equal(page.id("message").value, "");
  assert.equal(page.id("speak-kept").visible, true);
});

test("a kept recording waits in its session", async (t) => {
  const page = await open(t, up);
  page.failure = "Start the speech server.";
  await page.say();
  page.failure = null;
  await page.go(2);
  assert.equal(page.id("speak-kept").visible, false);
  await page.go(1);
  await page.click("speak-again");
  assert.equal(page.id("message").value, "Hello there.");
});

test("words that were tried again are not sent beside typed ones by themselves", async (t) => {
  const page = await open(t, up);
  page.failure = "Start the speech server.";
  await page.say();
  page.id("message").value = "Half a";
  page.id("message").fire("input");
  page.failure = null;
  await page.click("speak-again");
  assert.equal(page.id("message").value, "Half a Hello there.");
  await page.tick(5000);
  assert.equal(page.sent, 0);
});
