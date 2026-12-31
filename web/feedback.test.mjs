// Runs feedback.mjs with the controls of index.html against a small document and a server written here, and voice.mjs
// with the same controls and a small microphone.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { entriesOf, openQuestion, startFeedback } from "./feedback.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const at = "2026-01-02T03:04:05Z";
const plan = { milestones: [], epics: [], tickets: [{ key: "send", title: "Send the mail" }, { key: "store", title: "Store the plants" }] };
const published = (n, more = {}) => ({ id: `s${n}`, stage: "published", plan, feedback: {}, ...more });
const late = { ticket: "send", said: " It is <b>late</b>\n", at, understood: "The mail comes too late." };
const asked = { ticket: "send", said: "Bad", at, understood: "Something is wrong.", question: "What is wrong?" };

class Element {
  constructor(page, tag) { Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), dataset: {}, nodes: [], listeners: {}, hidden: false, value: "" }); }
  get textContent() { return this.nodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.nodes = text === "" ? [] : [text]; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) { for (const listener of this.listeners[type] ?? []) listener({ preventDefault() {}, ...more }); }
  setPointerCapture() {}
  focus() { this.page.focused = this; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// put sets globals until the test ends; navigator of Node can only be replaced this way.
function put(t, name, value) {
  const old = Object.getOwnPropertyDescriptor(globalThis, name);
  Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  t.after(() => (old ? Object.defineProperty(globalThis, name, old) : delete globalThis[name]));
}

function open(t) {
  const page = { sent: [], focused: null, gate: null, ids: new Map() };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+)[^>]* id="([a-z-]+)"/g)) page.ids.set(name, new Element(page, tag));
  page.at = (name) => page.ids.get(name);
  page.text = (name) => page.at(name).textContent;
  page.answer = () => Response.json(published(1, { feedback: { F1: late } }));
  page.say = async (text) => {
    page.at("feedback-text").value = text;
    page.at("feedback-form").fire("submit");
    await settle();
  };
  page.choose = (key) => {
    page.at("feedback-ticket").value = key;
    page.at("feedback-ticket").fire("change");
  };
  page.listeners = {};
  put(t, "document", {
    getElementById: page.at, createElement: (tag) => new Element(page, tag), get activeElement() { return page.focused; },
    addEventListener: () => {},
  });
  put(t, "location", { pathname: "/", hash: "#/s/s1" });
  put(t, "fetch", async (url, { method, body }) => {
    if (url === "api/transcribe") return Response.json({ text: "Too late." });
    page.sent.push([`${method} ${url}`, JSON.parse(body)]);
    const { answer } = page;
    if (page.gate) await page.gate;
    return answer();
  });
  page.changed = [];
  page.part = startFeedback((session) => {
    page.changed.push(session);
    page.part.show(session);
  });
  return page;
}

test("only a published session asks how it is", (t) => {
  const page = open(t);
  for (const session of [null, { id: "s1", stage: "interview" }, published(1, { stage: "planned" }), published(1, { stage: "approved", feedback: undefined })]) {
    page.part.show(session);
    assert.equal(page.at("feedback").hidden, true);
  }
  page.part.show(published(1, { feedback: undefined }));
  assert.equal(page.at("feedback").hidden, false);
  assert.equal(page.at("feedback-form").hidden, false);
  // A plan that is changed again takes no new words, and the old ones stay visible.
  page.part.show(published(1, { stage: "planned", feedback: { F1: late } }));
  assert.equal(page.at("feedback").hidden, false);
  assert.equal(page.at("feedback-form").hidden, true);
  assert.match(page.text("feedback-list"), /The mail comes too late/);
});

test("words about one ticket or the whole go to the server as they are", async (t) => {
  const page = open(t);
  page.part.show(published(1));
  assert.deepEqual(page.at("feedback-ticket").nodes.map((o) => [o.getAttribute("value"), o.textContent]),
    [["", "The whole"], ["send", "Send the mail (send)"], ["store", "Store the plants (store)"]]);
  await page.say("Nice");
  page.choose("send");
  await page.say(late.said);
  assert.deepEqual(page.sent, [
    ["POST api/sessions/s1/feedback", { text: "Nice", ticket: "" }],
    ["POST api/sessions/s1/feedback", { text: late.said, ticket: "send" }],
  ]);
  assert.equal(page.at("feedback-text").value, "");
  assert.equal(page.changed.length, 2);
  const list = page.text("feedback-list");
  for (const part of [late.said, "Send the mail (send)", new Date(at).toLocaleString(), late.understood]) assert.ok(list.includes(part), part);

  await page.say("  ");
  assert.equal(page.sent.length, 2);
  assert.match(page.text("feedback-problem"), /empty/);
});

test("Ideamill asks back, and the next words are the answer", async (t) => {
  const page = open(t);
  page.part.show(published(1));
  page.answer = () => Response.json(published(1, { feedback: { F1: asked } }));
  await page.say("Bad");
  assert.match(page.text("feedback-question"), /Send the mail \(send\): What is wrong\?/);
  assert.equal(page.text("feedback-label"), "Your answer");
  assert.equal(page.at("feedback-about").hidden, true);

  page.answer = () => Response.json(published(1, { feedback: { F1: { ...asked, understood: "It is late.", answer: "Too late", answered: at } } }));
  await page.say("Too late");
  assert.deepEqual(page.sent[1][1], { text: "Too late", answers: "F1" });
  assert.equal(page.text("feedback-question"), "");
  assert.equal(page.at("feedback-about").hidden, false);
  for (const part of ["Bad", "What is wrong?", "Too late", "It is late."]) assert.ok(page.text("feedback-list").includes(part), part);
});

test("a question can wait, and it is asked again after a reload", async (t) => {
  const page = open(t);
  page.part.show(published(1, { feedback: { F1: asked } }));
  assert.equal(page.at("feedback-skip").hidden, false);
  page.at("feedback-skip").fire("click");
  assert.equal(page.text("feedback-question"), "");
  assert.equal(page.focused, page.at("feedback-text"));
  await page.say("Nice");
  assert.deepEqual(page.sent[0][1], { text: "Nice", ticket: "" });
  assert.equal(openQuestion(published(1, { feedback: { F1: asked } })).id, "F1");
});

test("an error keeps the words in the field", async (t) => {
  const page = open(t);
  page.part.show(published(1));
  page.answer = () => Response.json({ error: "Try again: the model gave no usable answer." }, { status: 502 });
  await page.say("It is late");
  assert.match(page.text("feedback-problem"), /no usable answer/);
  assert.equal(page.at("feedback-text").value, "It is late");
  assert.equal(page.at("feedback-send").getAttribute("aria-disabled"), null);
});

test("one call at a time, and a slow answer does not show in another session", async (t) => {
  const page = open(t);
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  page.part.show(published(1));
  await page.say("Late");
  await page.say("Late");
  assert.equal(page.sent.length, 1);
  page.part.show(published(2));
  assert.equal(page.at("feedback-text").value, "", "the words belong to the first session");
  page.at("feedback-text").value = "Other words";
  release();
  await settle();
  assert.equal(page.changed.length, 0);
  assert.equal(page.at("feedback-text").value, "Other words");
  page.part.show(published(1));
  assert.equal(page.at("feedback-text").value, "", "they were sent");
});

test("the newest feedback stands first, also after the ninth", () => {
  const session = published(1, { feedback: { F10: { ...late, ticket: "" }, F2: { ...late, ticket: "gone" }, F9: late } });
  assert.deepEqual(entriesOf(session).map(({ id, about }) => [id, about]), [["F10", "The whole"], ["F9", "Send the mail (send)"], ["F2", "gone"]]);
  assert.deepEqual(entriesOf({}), []);
});

test("the microphone writes into the field of the feedback and sends nothing", async (t) => {
  const page = open(t);
  page.part.show(published(1));
  let port;
  const track = { live: true, stop() { this.live = false; }, addEventListener() {} };
  put(t, "navigator", { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [track] }) } });
  put(t, "AudioContext", class {
    sampleRate = 48000;
    audioWorklet = { addModule: async () => {} };
    createMediaStreamSource() { return { connect() {} }; }
    async resume() {}
    async close() {}
  });
  put(t, "AudioWorkletNode", class {
    constructor() { port = this.port = {}; }
    connect() {}
  });
  put(t, "MutationObserver", class { observe() {} });
  put(t, "localStorage", { getItem: () => null, setItem() {} });
  put(t, "window", { addEventListener() {} });
  await import("./voice.mjs");

  const tap = async () => {
    page.at("feedback-speak").fire("pointerdown", { button: 0, pointerId: 1 });
    page.at("feedback-speak").fire("pointerup");
    await settle();
  };
  page.at("feedback-text").value = "The mail:";
  await tap();
  assert.match(page.text("feedback-speak-words"), /Listening/);
  port.onmessage({ data: new Float32Array(480).fill(0.5) });
  await tap();
  assert.equal(page.at("feedback-text").value, "The mail: Too late.");
  assert.equal(page.at("message").value, "");
  assert.equal(track.live, false);
  assert.match(page.text("feedback-speak-news"), /Press Send what I think/);
  assert.equal(page.sent.length, 0);
});
