// Runs the chat "Quick start" of the real page, index.html with app.mjs, and speaks to it. Document, server, clock,
// microphone and voice are written here and know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, style: {}, value: "", className: "", scrollTop: 0, scrollHeight: 0, clientHeight: 0 });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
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
  setPointerCapture() {}
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  // fire returns false if a listener prevented what the browser does.
  fire(type, more = {}) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
  click() {
    assert.ok(this.visible, `${this.getAttribute("id")} cannot be clicked`);
    this.focus();
    this.fire("click", { detail: 1 });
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

const settle = async () => { for (let i = 0; i < 15; i++) await new Promise(setImmediate); };
const began = "2027-01-01T00:00:00Z";
const step = { name: "interview", began, says: "" };
const working = { state: "running", began, steps: [step] };
const ready = { state: "ready", began, steps: [{ ...step, ended: began, says: "The brief is ready." }] };
const plan = { epics: [{ key: "E1" }], tickets: [{ key: "T1" }, { key: "T2" }] };
const command = "whisper-server --port 9000";

// newServer knows one chat, whose run is given, and takes new ones.
function newServer(run = ready) {
  const server = { calls: [], sessions: new Map(), speech: true, failure: null, gate: null, text: "A shop for plants." };
  const add = (title, latest) => {
    const session = { id: String(server.sessions.size + 1).padStart(16, "0"), title, created: began, messages: [], plan, quick: { latest }, quick_text: { latest: title } };
    server.sessions.set(session.id, session);
    return session;
  };
  server.chat = add("Old idea", run);
  server.posts = () => server.calls.filter((call) => !call.startsWith("GET ") && call !== "POST api/transcribe");
  server.fetch = async (url, { method, body } = {}) => {
    server.calls.push(`${method} ${url}`);
    const reply = (status, answer) => ({ ok: status < 400, status, json: async () => structuredClone(answer) });
    if (url === "api/health") return reply(200, { ok: true, speech: server.speech });
    if (url === "api/speech") return reply(200, { command, model: "https://models.example/a.bin", hint: "Start it there." });
    if (url === "api/transcribe") {
      await server.gate;
      return server.failure ? reply(503, { error: server.failure }) : reply(200, { text: server.text });
    }
    if (url === "api/sessions") {
      if (method === "POST") return reply(201, add(JSON.parse(body).title));
      return reply(200, [...server.sessions.values()].map(({ id, title, created, quick }) => ({ id, title, created, quick_state: quick.latest?.state })));
    }
    const [, id, rest] = /^api\/sessions\/(\d+)(.*)$/.exec(url);
    const session = server.sessions.get(id);
    if (rest === "/quick" && method === "POST") {
      session.quick_text.latest = JSON.parse(body).text;
      session.quick.latest = working;
      return reply(202, working);
    }
    return reply(200, rest === "/quick" ? session.quick.latest : session);
  };
  return server;
}

let loads = 0;

// open loads the page; with the same server and storage it is a reload.
async function open(t, server, { hash = "#/quick", storage = new Map() } = {}) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] });
  const changed = [];
  const page = { focused: null, tracks: [], asked: 0, refuse: null, spoken: [], silenced: 0 };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.button = page.id("quick-mic");
  page.name = () => page.button.textContent;
  page.isOff = () => page.button.getAttribute("aria-disabled") === "true";
  page.field = () => page.id("quick-text").value;
  page.live = () => page.tracks.some((track) => track.live);
  page.down = async () => { page.button.fire("pointerdown", { button: 0, pointerId: 1 }); await settle(); };
  page.up = async () => {
    page.button.fire("pointerup", { button: 0, pointerId: 1 });
    page.button.fire("click", { detail: 1 });
    await settle();
  };
  page.tap = async () => { await page.down(); await page.up(); };
  page.hear = () => page.node.port.onmessage({ data: new Float32Array(480).fill(0.5) });
  page.say = async () => { await page.tap(); page.hear(); await page.tap(); };
  page.key = async (key) => { (page.focused ?? page.root).fire("keydown", { key }); await settle(); };
  page.type = (text) => {
    page.id("quick-text").value = text;
    page.id("quick-text").fire("input");
  };
  page.turn = (id, on) => {
    page.id(id).checked = on;
    page.id(id).fire("change");
  };
  page.tick = async (ms) => { t.mock.timers.tick(ms); await settle(); };
  page.location = {
    pathname: "/",
    get hash() { return hash; },
    set hash(value) {
      hash = value;
      setImmediate(() => changed.forEach((listener) => listener()));
    },
  };
  page.go = async (to) => { page.location.hash = to; await settle(); };

  const getUserMedia = async () => {
    page.asked++;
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
  class SpeechSynthesisUtterance {
    constructor(text) { this.text = text; }
  }
  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    addEventListener: (type, listener) => page.root.addEventListener(type, listener),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  const window = {
    addEventListener: (type, listener) => { if (type === "hashchange") changed.push(listener); },
    matchMedia: () => ({ matches: false, addEventListener() {} }),
    speechSynthesis: { getVoices: () => [], speak: (utterance) => page.spoken.push(utterance), cancel: () => page.silenced++ },
  };
  Object.assign(globalThis, { document, window, location: page.location, fetch: server.fetch, AudioContext, AudioWorkletNode, SpeechSynthesisUtterance });
  const localStorage = { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) };
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: localStorage });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices: { getUserMedia } } });
  await import(`./app.mjs?quickvoice=${++loads}`);
  await settle();
  return page;
}

// openReading shows a run that ends while the person watches, with the reading on.
async function openReading(t) {
  const server = newServer(working);
  const page = await open(t, server, { hash: `#/quick/${server.chat.id}` });
  page.turn("quick-read", true);
  server.chat.quick.latest = ready;
  await page.tick(2000);
  assert.match(page.spoken.map(({ text }) => text).join(" "), /The plan is ready, with 1 epic and 2 tickets\./);
  assert.equal(page.silenced, 0);
  assert.equal(page.id("quick-hush").visible, true);
  return { server, page };
}

test("quickvoice: spoken words stand in the field", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  page.type("My idea:");
  await page.tap();
  assert.match(page.name(), /Listening/);
  assert.equal(page.id("quick-listen").visible, true);
  await page.tick(1000);
  await page.tick(1000);
  assert.match(page.id("quick-time").textContent, /0:02 of 5:00/);
  page.hear();
  assert.ok(page.id("quick-level").value > 0);
  await page.tap();
  assert.equal(page.field(), "My idea: A shop for plants.");
  assert.equal(page.id("quick-listen").visible, false);
  assert.equal(page.live(), false);
  assert.deepEqual(server.posts(), [], "nothing is sent before the person says so");
});

test("quickvoice: holding, the time limit and escape end a recording", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.down();
  page.hear();
  await page.tick(600);
  await page.up();
  assert.equal(page.field(), "A shop for plants.", "letting go ends it");

  page.type("");
  await page.tap();
  page.hear();
  await page.tick(5 * 60 * 1000);
  assert.equal(page.live(), false);
  assert.equal(page.field(), "A shop for plants.", "the time limit keeps the words");

  page.type("");
  await page.tap();
  page.hear();
  await page.key("Escape");
  assert.equal(page.live(), false);
  assert.equal(page.field(), "");

  page.button.focus();
  await page.key(" ");
  page.hear();
  await page.tick(600);
  page.button.fire("keyup", { key: " " });
  await settle();
  assert.equal(page.field(), "A shop for plants.", "the space bar holds the button too");
});

test("quickvoice: send at once starts the run", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  page.turn("quick-mic-send", true);
  await page.say();
  assert.equal(server.sessions.size, 2);
  const session = [...server.sessions.values()].at(-1);
  assert.deepEqual(server.posts(), ["POST api/sessions", `POST api/sessions/${session.id}/quick`]);
  assert.equal(session.quick_text.latest, "A shop for plants.");
  assert.equal(page.location.hash, `#/quick/${session.id}`);
  assert.equal(page.field(), "");

  const before = server.posts().length;
  await page.say();
  assert.equal(page.field(), "A shop for plants.", "while the run works the words stay in the field");
  assert.equal(server.posts().length, before);
});

test("quickvoice: who types while speaking sends by hand", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  page.turn("quick-mic-send", true);
  await page.tap();
  page.hear();
  page.type("Wait,");
  await page.tap();
  assert.equal(page.field(), "Wait, A shop for plants.");
  assert.deepEqual(server.posts(), []);
});

test("quickvoice: without a speech model the button is off and says what to do", async (t) => {
  const server = newServer();
  server.speech = false;
  const page = await open(t, server);
  assert.equal(page.isOff(), true);
  assert.match(page.name(), /Speaking is off.*Start the speech server/);
  assert.match(page.id("quick-mic-off").textContent, /Start the speech server/, "it can be seen too");
  await page.tap();
  assert.equal(page.asked, 0, "no microphone is asked for");
  assert.equal(page.isOff(), true);
  assert.ok(page.id("quick-mic-hint").textContent.includes(command));
  await page.go(`#/quick/${server.chat.id}`);
  assert.match(page.id("quick-mic-off").textContent, /Start the speech server/, "another chat says it again");
  await page.go("#/quick");
  page.type("A typed idea");
  await page.key("Enter");
  page.id("quick-text").fire("keydown", { key: "Enter" });
  await settle();
  assert.equal(server.sessions.size, 2, "typing works");

  server.speech = true;
  await page.say();
  assert.equal(page.isOff(), false, "a press looks again");
  assert.equal(page.id("quick-mic-hint").textContent, "");
  assert.equal(page.field(), "A shop for plants.");
});

test("quickvoice: a refused microphone turns the button off and typing works", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  page.refuse = "NotAllowedError";
  await page.tap();
  assert.equal(page.isOff(), true);
  assert.match(page.name(), /Allow the microphone/);
  assert.match(page.id("quick-mic-problem").textContent, /Allow the microphone/);
  page.type("A typed idea");
  page.id("quick-form").fire("submit");
  await settle();
  assert.equal([...server.sessions.values()].at(-1).quick_text.latest, "A typed idea");

  page.refuse = null;
  await page.say();
  assert.equal(page.isOff(), false);
  assert.equal(page.field(), "A shop for plants.");
});

test("quickvoice: the stop button and speaking end the reading", async (t) => {
  const first = await openReading(t);
  first.page.id("quick-hush").click();
  assert.equal(first.page.silenced, 1);
  assert.equal(first.page.id("quick-hush").visible, false);
  assert.equal(first.page.focused, first.page.id("quick-text"), "the focus is not lost with the button");

  const second = await openReading(t);
  await second.page.tap();
  assert.equal(second.page.silenced, 1);
  assert.equal(second.page.id("quick-hush").visible, false);
  assert.match(second.page.name(), /Listening/);

  const third = await openReading(t);
  await third.page.go("#/");
  assert.equal(third.page.silenced, 1, "leaving the chat ends it too");

  const fourth = await openReading(t);
  fourth.page.spoken.at(-1).onend();
  assert.equal(fourth.page.id("quick-hush").visible, false, "nothing is left to stop after the end");
});

test("quickvoice: only a new ending is read, and never into a recording", async (t) => {
  const storage = new Map();
  const server = newServer(working);
  const hash = `#/quick/${server.chat.id}`;
  const page = await open(t, server, { hash, storage });
  page.turn("quick-read", true);
  await page.tap();
  server.chat.quick.latest = ready;
  await page.tick(2000);
  assert.match(page.id("quick-lines").textContent, /The plan is ready/);
  assert.deepEqual(page.spoken, []);

  const again = await open(t, server, { hash, storage });
  assert.match(again.id("quick-lines").textContent, /The plan is ready/);
  assert.equal(again.id("quick-read").checked, true);
  assert.deepEqual(again.spoken, [], "a reload reads nothing");
});

test("quickvoice: speaking after a ready run creates no issue", async (t) => {
  const server = newServer(ready);
  server.text = "Yes, approve it and create the issues.";
  const page = await open(t, server, { hash: `#/quick/${server.chat.id}` });
  await page.say();
  assert.equal(page.field(), server.text);
  assert.deepEqual(server.posts(), []);

  page.type("");
  page.turn("quick-mic-send", true);
  await page.say();
  // The words are an idea like typed ones. Nothing else is called, so nothing is approved or published.
  assert.deepEqual(server.posts(), [`POST api/sessions/${server.chat.id}/quick`]);
});

test("quickvoice: both switches are off at first and are remembered", async (t) => {
  const storage = new Map();
  const server = newServer();
  const ids = ["quick-mic-send", "quick-read"];
  const first = await open(t, server, { storage });
  for (const id of ids) {
    assert.equal(first.id(id).visible, true);
    assert.equal(first.id(id).checked, false, id);
    first.turn(id, true);
  }
  const second = await open(t, server, { storage });
  for (const id of ids) {
    assert.equal(second.id(id).checked, true, id);
    second.turn(id, false);
  }
  const third = await open(t, server, { storage });
  for (const id of ids) assert.equal(third.id(id).checked, false, id);
});

test("quickvoice: a recording that was not written down stays with its chat", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  server.failure = "Start the speech server.";
  await page.say();
  assert.match(page.id("quick-mic-problem").textContent, /not written down.*Start the speech server/);
  assert.equal(page.id("quick-mic-kept").visible, true);
  await page.go(`#/quick/${server.chat.id}`);
  assert.equal(page.id("quick-mic-kept").visible, false);
  await page.go("#/quick");
  server.failure = null;
  page.id("quick-mic-again").click();
  await settle();
  assert.equal(page.asked, 1, "nobody has to speak again");
  assert.equal(page.field(), "A shop for plants.");
  assert.equal(page.id("quick-mic-kept").visible, false);
});

test("quickvoice: leaving the chat ends the recording, and its words go nowhere", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.tap();
  page.hear();
  await page.go("#/");
  assert.equal(page.live(), false);

  await page.go("#/quick");
  let release;
  server.gate = new Promise((resolve) => { release = resolve; });
  await page.say();
  assert.match(page.name(), /Writing down/);
  await page.go(`#/quick/${server.chat.id}`);
  release();
  await settle();
  assert.equal(page.field(), "");
  await page.go("#/quick");
  assert.equal(page.field(), "");
});

test("quickvoice: outside of the chat it asks nothing", async (t) => {
  const server = newServer();
  const page = await open(t, server, { hash: "" });
  await page.tick(2000);
  assert.deepEqual(server.calls, ["GET api/sessions"]);
  assert.equal(page.asked, 0);
});
