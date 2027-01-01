// Listens to the chat "Quick start" of the real page, index.html with app.mjs, when its roadmap card appears. Document, server,
// clock, microphone and voice are written here and know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { summaryText } from "./roadmap.mjs";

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
const ready = { state: "ready", began, target: { repo: "octo/shop", public: false }, steps: [{ ...step, ended: began, says: "The brief is ready." }] };
const plan = {
  milestones: [{ key: "m1", title: "First use" }],
  epics: [{ key: "remind", title: "Remind", milestone: "m1" }, { key: "care", title: "Care", milestone: "m1" }],
  tickets: [
    { key: "store", epic: "remind", title: "Store the zebras", open: [] },
    { key: "send", epic: "remind", title: "Send the walrus", open: [] },
    { key: "list", epic: "care", title: "List the yaks", open: ["Who may see the list?"] },
  ],
};
const brief = { risks: ["Open point: Who pays for the mails?", "It can rain"] };
const scores = [{ key: "store", result: "ready" }, { key: "send", result: "ready" }, { key: "list", result: "review" }];
const ending = /The plan is ready, with 2 epics and 3 tickets\./;
const summary = /1 milestone, 2 epics and 3 tickets\. 2 of 3 tickets are ready to be built\. 2 open points are left that only you can decide\.$/;

// newServer knows one chat, whose run is given, and takes new ones.
function newServer(run = ready) {
  const server = { calls: [], sessions: new Map(), scores, unread: false, gate: null, text: "A shop for plants." };
  const add = (title, latest) => {
    const session = { id: String(server.sessions.size + 1).padStart(16, "0"), title, created: began, messages: [], stage: "planned", repo: "octo/shop", brief, plan, quick: { latest }, quick_text: { latest: title } };
    server.sessions.set(session.id, session);
    return session;
  };
  server.chat = add("Old idea", run);
  server.posts = () => server.calls.filter((call) => !call.startsWith("GET ") && call !== "POST api/transcribe");
  server.fetch = async (url, { method, body } = {}) => {
    server.calls.push(`${method} ${url}`);
    const reply = (status, answer) => ({ ok: status < 400, status, json: async () => structuredClone(answer) });
    if (url === "api/health") return reply(200, { ok: true, speech: true });
    if (url === "api/transcribe") return reply(200, { text: server.text });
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
    if (rest === "/readiness") {
      await server.gate;
      return server.unread ? reply(500, { error: "The card broke." }) : reply(200, { plan: session.plan, plan_sha256: "p1", spec_sha256: "s1", problems: [], scores: server.scores, waves: [] });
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
  const page = { focused: null, tracks: [], spoken: [], silenced: 0 };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.button = page.id("quick-mic");
  page.field = () => page.id("quick-text").value;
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
  page.said = () => page.spoken.map(({ text }) => text).join(" ");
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
  await import(`./app.mjs?quickaloud=${++loads}`);
  await settle();
  return page;
}

// watchEnd shows a run that becomes ready while the person watches, with the reading on or off.
async function watchEnd(t, { server = newServer(working), read = true, storage } = {}) {
  const page = await open(t, server, { hash: `#/quick/${server.chat.id}`, storage });
  page.turn("quick-read", read);
  server.chat.quick.latest = ready;
  await page.tick(2000);
  assert.equal(page.id("roadmap").visible, true);
  return { server, page };
}

// readSummary is watchEnd up to the moment in which the summary is being read.
async function readSummary(t) {
  const both = await watchEnd(t);
  assert.match(both.page.said(), summary);
  assert.equal(both.page.silenced, 0);
  assert.equal(both.page.id("quick-hush").visible, true);
  return both;
}

test("aloud: the summary of the card follows the sentence of the end", async (t) => {
  const { page } = await readSummary(t);
  const said = page.said();
  assert.match(said, ending);
  assert.ok(said.search(ending) < said.search(summary), said);
  assert.doesNotMatch(said, /zebras|walrus|yaks/, "no ticket is named");
  const before = page.spoken.length;
  await page.tick(2000);
  assert.equal(page.spoken.length, before, "it is read once");
});

test("aloud: the summary has at most three sentences and says only what is known", () => {
  const session = { brief };
  const text = summaryText({ session, report: { plan, scores } });
  assert.match(text, summary);
  assert.ok(text.match(/[.!?](\s|$)/g).length <= 3, text);
  assert.doesNotMatch(summaryText({ session, report: { plan } }), /ready/, "without scores");
  assert.match(summaryText({ session: {}, report: { plan: { ...plan, tickets: plan.tickets.slice(0, 1) }, scores: scores.slice(0, 1) } }), /1 ticket\. 1 of 1 ticket is ready.*No open point/);
  assert.equal(summaryText({}), "");
});

test("aloud: a card that cannot be read leaves the sentence of the end", async (t) => {
  const server = newServer(working);
  server.unread = true;
  const { page } = await watchEnd(t, { server });
  assert.match(page.said(), ending);
  assert.doesNotMatch(page.said(), /The roadmap has/);
});

test("aloud: a card that comes after the person left is not read", async (t) => {
  const server = newServer(working);
  let release;
  server.gate = new Promise((resolve) => { release = resolve; });
  const page = await open(t, server, { hash: `#/quick/${server.chat.id}` });
  page.turn("quick-read", true);
  server.chat.quick.latest = ready;
  await page.tick(2000);
  assert.ok(server.calls.some((call) => call.endsWith("/readiness")));
  await page.go("#/quick");
  release();
  await settle();
  assert.deepEqual(page.spoken, []);
});

test("aloud: with the switch off or after a reload nothing is read", async (t) => {
  const off = await watchEnd(t, { read: false });
  assert.deepEqual(off.page.spoken, []);

  const storage = new Map();
  const { server, page } = await watchEnd(t, { storage });
  assert.match(page.said(), summary);
  const again = await open(t, server, { hash: `#/quick/${server.chat.id}`, storage });
  await again.tick(2000);
  assert.equal(again.id("quick-read").checked, true);
  assert.equal(again.id("roadmap").visible, true);
  assert.deepEqual(again.spoken, []);
});

test("aloud: stop reading and speaking end the summary", async (t) => {
  const ends = {
    "Stop reading": (page) => page.id("quick-hush").click(),
    speaking: (page) => page.tap(),
    Escape: (page) => page.key("Escape"),
  };
  for (const [name, end] of Object.entries(ends)) {
    const { page } = await readSummary(t);
    const before = page.spoken.length;
    await end(page);
    assert.equal(page.silenced, 1, name);
    assert.equal(page.id("quick-hush").visible, false, name);
    await page.tick(2000);
    assert.equal(page.spoken.length, before, `${name}: it does not begin again`);
  }
});

test("aloud: speaking while the card is shown approves and creates nothing", async (t) => {
  const { server, page } = await readSummary(t);
  server.text = "Yes, approve it and create the issues.";
  assert.match(page.id("roadmap-create").textContent, /^Create 5 issues/, "the button could do it");
  await page.say();
  assert.equal(page.field(), server.text);
  assert.deepEqual(server.posts(), []);

  page.id("quick-text").value = "";
  page.turn("quick-mic-send", true);
  await page.say();
  // The words are the text of a new run, like typed ones. No other call is made.
  assert.deepEqual(server.posts(), [`POST api/sessions/${server.chat.id}/quick`]);
  assert.equal(server.chat.quick_text.latest, server.text);
});
