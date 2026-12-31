// Tests the parts without sound, and then the real page, index.html with app.mjs and voice.mjs,
// against a small document, voice, microphone and server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { inPieces, languageOf, meaningOf, startConversation, textToRead, watchSilence, withoutMarkdown } from "./conversation.mjs";

const questions = [
  { id: "q1", title: "Who", text: "Is it for your team?", recommended: "Only for your team." },
  { id: "q2", title: "Where", text: "Should it live in the chat?", recommended: "In the chat you use." },
];

test("the text to read has no Markdown signs", () => {
  const cases = [
    ["# Title\n\nSome **bold**, *slanted* and ~~old~~ words.", "Title\nSome bold, slanted and old words."],
    ["- one\n* two\n- [x] three\n1. four", "one\ntwo\nthree\n1. four"],
    ["See [the page](https://a.b/c) and ![a cat](cat.png).", "See the page and a cat."],
    ["> Said `go test` here.", "Said go test here."],
    ["```go\nx := 1\n```\n---\nEnd", "x := 1\nEnd"],
    ["| Name | Age |\n|---|:-:|\n| Bo | 3 |", "Name, Age\nBo, 3"],
    ["__Strong__ and _soft_, but snake_case_name and 2 * 3 * 4 stay.", "Strong and soft, but snake_case_name and 2 * 3 * 4 stay."],
    ["\\*as it is\\*", "*as it is*"],
  ];
  for (const [text, want] of cases) assert.equal(withoutMarkdown(text), want);

  assert.equal(textToRead({ text: "**Good.** Two things are open.", questions }).text, [
    "Good. Two things are open.",
    "Question 1: Who. Is it for your team? Recommended: Only for your team.",
    "Question 2: Where. Should it live in the chat? Recommended: In the chat you use.",
  ].join("\n"));
  assert.match(textToRead({ text: "", questions: questions.slice(0, 1) }).text, /^Question: Who\./);
  assert.deepEqual(inPieces("One. Two?\nThree 1.5\n..."), ["One.", "Two?", "Three 1.5"]);
});

test("the text to read has the language of the text", () => {
  const cases = {
    en: "What should the shop do for your customers?",
    de: "Was soll der Laden für deine Kunden tun?",
    fr: "Que doit faire la boutique pour vos clients et avec qui ?",
    es: "¿Qué hace la tienda para los clientes y con quién?",
    it: "Che cosa è il negozio per gli utenti e con chi?",
    pt: "O que você não quer para os clientes?",
    nl: "Wat moet het voor je klanten zijn en welke niet?",
    ja: "このお店は GitHub で何をしますか？",
    zh: "这个商店做什么？",
    ru: "Что должен делать магазин?",
  };
  for (const [language, text] of Object.entries(cases)) assert.equal(languageOf(text), language, text);
  assert.equal(languageOf("Okay."), "en");
  const german = textToRead({ text: "Das ist gut.", questions: [{ title: "Wer", text: "Ist es für dein Team?", recommended: "Nur für dein Team." }] });
  assert.equal(german.lang, "de");
  assert.match(german.text, /Frage: Wer\. .* Empfohlen: Nur/);
});

// endOf feeds levels, one every 20 ms, and returns the time at which the recording ends.
function endOf(levels) {
  const silence = watchSilence();
  const at = levels.findIndex((level, i) => silence.ended(level, i * 20));
  return { at: at < 0 ? null : at * 20, heard: silence.heard() };
}
const lasting = (ms, level) => Array(ms / 20).fill(level);

test("a list of levels ends after 1.5 seconds of silence", () => {
  const speech = [...lasting(200, 0.1), ...lasting(1000, 0.6)]; // the last loud one is at 1180
  assert.deepEqual(endOf([...speech, ...lasting(3000, 0.1)]), { at: 2680, heard: true });
  assert.equal(endOf([...speech, ...lasting(1400, 0.1)]).at, null, "too short");
  assert.equal(endOf([...speech, ...lasting(1400, 0.1), ...lasting(200, 0.6), ...lasting(1400, 0.1)]).at, null, "a pause to think");
  assert.deepEqual(endOf(lasting(20000, 0.05)), { at: null, heard: false }, "silence before the first word");
  assert.deepEqual(endOf([...lasting(200, 0.1), ...lasting(40, 0.9), ...lasting(5000, 0.1)]), { at: null, heard: false }, "a click");
  assert.equal(endOf([...lasting(200, 0.4), ...lasting(1000, 0.7), ...lasting(3000, 0.4)]).at, 2680, "noise around is silence");
});

test("steady noise is no speech, however loud it is", () => {
  const never = { at: null, heard: false };
  for (const noise of [0.3, 0.4, 0.41, 0.5, 0.7, 0.95]) {
    assert.deepEqual(endOf(lasting(20000, noise)), never, `${noise} from the start`);
    assert.deepEqual(endOf([...lasting(1000, 0.1), ...lasting(20000, noise)]), never, `${noise} begins later`);
    assert.deepEqual(endOf([...lasting(5000, noise), ...lasting(5000, 0.1)]), never, `${noise} stops`);
  }
  const swelling = Array.from({ length: 150 }, (_, i) => 0.1 + (0.4 * i) / 150); // 3 seconds
  assert.deepEqual(endOf([...lasting(1000, 0.1), ...swelling, ...lasting(20000, 0.5)]), never, "it swells");
  const uneven = Array.from({ length: 1000 }, (_, i) => 0.5 + 0.06 * Math.sin(i));
  assert.deepEqual(endOf(uneven), never, "it is a little uneven");
});

test("speech is heard in noise and from the first moment", () => {
  assert.deepEqual(endOf([...lasting(6000, 0.5), ...lasting(400, 0.75), ...lasting(3000, 0.5)]), { at: 7880, heard: true }, "in noise");
  assert.deepEqual(endOf([...lasting(400, 0.6), ...lasting(3000, 0.1)]), { at: 1880, heard: true }, "from the first moment");
  // Words of 300 ms with gaps of 60 ms, for 20 seconds.
  const words = Array.from({ length: 56 }, () => [...lasting(300, 0.65), ...lasting(60, 0.4)]).flat();
  assert.deepEqual(endOf([...words, ...lasting(3000, 0.1)]), { at: 56 * 360 - 80 + 1500, heard: true }, "long");
  // A noise that begins right after the words does not keep the recording open.
  const { at } = endOf([...lasting(200, 0.1), ...lasting(400, 0.7), ...lasting(200, 0.1), ...lasting(9000, 0.5)]);
  assert.ok(at !== null && at <= 4000, `ended at ${at}`);
});

// conversation returns one with a list of what it did.
function conversation() {
  const did = [];
  const note = (what) => () => { did.push(what); };
  return { did, ...startConversation({ read: (answer) => did.push(`read ${answer}`), hush: note("hush"), open: note("open"), close: note("close") }) };
}

test("the states of the conversation follow each other", () => {
  const { tell, state, did } = conversation();
  assert.equal(state(), "off");
  assert.equal(tell("answer", "A"), false, "nothing is read while it is off");
  for (const [event, next] of [
    ["on", "ready"], ["answer", "speaking"], ["spoken", "listening"], ["heard", "writing"], ["done", "ready"],
    ["answer", "speaking"], ["spoken", "listening"], ["heard", "writing"], ["nothing", "listening"], ["leave", "ready"],
  ]) {
    assert.equal(tell(event, "A"), true, event);
    assert.equal(state(), next, event);
  }
  assert.deepEqual(did, ["read A", "hush", "open", "read A", "hush", "open", "open"]);
});

test("an interruption stops the voice at once", () => {
  for (const [event, next, then] of [["talk", "listening", ["hush", "open"]], ["key", "ready", ["hush"]]]) {
    const { tell, state, did } = conversation();
    tell("on");
    tell("answer", "A");
    tell(event);
    assert.equal(state(), next);
    assert.deepEqual(did, ["read A", ...then]);
    assert.equal(tell("spoken"), false, "a late end of the voice changes nothing");
  }
});

test("Stop ends the conversation", async (t) => {
  for (const [events, last] of [[[], []], [["answer"], ["hush"]], [["talk"], ["close"]], [["talk", "heard"], ["close"]]]) {
    const { tell, state, did } = conversation();
    for (const event of ["on", ...events]) tell(event);
    const before = did.length;
    tell("off");
    assert.equal(state(), "off");
    assert.deepEqual(did.slice(before), last);
  }

  const page = await open(t);
  const stop = page.id("conversation-stop");
  assert.equal(stop.hidden, true);
  page.turn(true);
  await page.send("A shop.");
  assert.equal(page.speaking(), true);
  stop.fire("click");
  assert.equal(page.speaking(), false);
  assert.equal(page.id("conversation-on").checked, false);
  assert.equal(stop.hidden, true);

  page.turn(true); // reads the answer again
  await page.finish();
  assert.equal(page.live(), true);
  stop.fire("click");
  await settle();
  assert.equal(page.live(), false);
  assert.equal(page.uploads, 0);
});

test("yes accepts the recommendation of the open question", () => {
  const [one] = questions;
  for (const said of ["yes", "Yes.", " Yes, please! ", "Okay."]) assert.equal(meaningOf(said, [one]), "Who: Only for your team.", said);
  assert.equal(meaningOf("No, for everybody.", [one]), "Who: No, for everybody.");
  assert.equal(meaningOf("Yes, but later.", [one]), "Who: Yes, but later.");
  assert.equal(meaningOf("Yes.", questions), "Yes.", "nobody knows which one is meant");
  assert.equal(meaningOf("Yes.", []), "Yes.");
  assert.equal(meaningOf("Yesterday I had an idea.", [one]), "Yesterday I had an idea.");
});

test("yes to all accepts every recommendation", () => {
  const all = "Yes to all:\n- Who: Only for your team.\n- Where: In the chat you use.";
  for (const said of ["yes to all", "Yes, to all.", "Yes to all of them, please."]) assert.equal(meaningOf(said, questions), all, said);
  assert.equal(meaningOf("Yes to all but the second.", questions), "Yes to all but the second.");
});

test("number two with a no and a reason answers the second question", () => {
  const cases = [
    ["number two: no, because we use mail", "Where: no, because we use mail"],
    ["Number 2, no, because we use mail.", "Where: no, because we use mail."],
    ["Number two no because we use mail.", "Where: no because we use mail."],
    ["Question number two. Yes.", "Where: In the chat you use."],
    ["Number one: yes. Number two: no, because we use mail.", "Who: Only for your team.\nWhere: no, because we use mail."],
  ];
  for (const [said, want] of cases) assert.equal(meaningOf(said, questions), want, said);
  for (const said of ["Number three: yes.", "Number zero: yes.", "Number two.", "Number one priority is speed.", "Number one, two and three: yes.", "I like number two: no."]) {
    assert.equal(meaningOf(said, questions), said);
  }
});

// The page.

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "", watchers: [] });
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
    this.childNodes = [];
    this.append(...nodes);
    this.changed("childList");
  }
  contains(other) {
    for (let e = other; e; e = e.parent) if (e === this) return true;
    return false;
  }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  focus() { this.page.focused = this; }
  scrollIntoView() {}
  setPointerCapture() {}
  requestSubmit() { this.fire("submit"); }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) {
    const event = { type, target: this, preventDefault() {}, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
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
let loads = 0;

// open loads the page with two empty sessions. Each round answers with both questions.
async function open(t, { storage = new Map(), voice = true } = {}) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] });
  const id = (n) => String(n).padStart(16, "0");
  let hash = `#/s/${id(1)}`;
  const listeners = {};
  const page = { focused: null, storage, sent: [], uploads: 0, tracks: [], text: "", queue: [], spoken: [] };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.live = () => page.tracks.some((track) => track.live);
  page.speaking = () => page.queue.length > 0;
  page.turn = (on) => {
    page.id("conversation-on").checked = on;
    page.id("conversation-on").fire("change");
  };
  page.send = async (text) => {
    page.id("message").value = text;
    page.id("message-form").fire("submit");
    await settle();
  };
  page.key = async (key) => {
    page.root.fire("keydown", { key });
    page.root.fire("keyup", { key });
    await settle();
  };
  // finish lets the voice come to its end.
  page.finish = async () => {
    while (page.queue.length) page.queue.shift().onend?.();
    await settle();
  };
  // hear lets a level last for some time.
  page.hear = async (ms, value) => {
    for (let past = 0; past < ms && page.live(); past += 20) {
      t.mock.timers.tick(20);
      page.node.port.onmessage({ data: new Float32Array(480).fill(value) });
    }
    await settle();
  };
  page.answer = async (text) => {
    page.text = text;
    await page.hear(200, 0.001);
    await page.hear(400, 0.1);
    await page.hear(1600, 0.001);
  };
  page.go = async (n) => {
    hash = `#/s/${id(n)}`;
    listeners.hashchange.forEach((listener) => listener());
    await settle();
  };

  const sessions = [1, 2].map((n) => ({ id: id(n), title: `Idea ${n}`, created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: {} }));
  const fetch = async (url, { body }) => {
    const reply = (answer) => ({ ok: true, status: 200, json: async () => structuredClone(answer) });
    if (url === "api/transcribe") {
      page.uploads++;
      return reply({ text: page.text });
    }
    if (url === "api/sessions") return reply(sessions);
    const session = sessions.find((s) => url.includes(s.id));
    if (url.endsWith("/messages")) {
      page.sent.push(JSON.parse(body).text);
      session.messages.push({ role: "ideamill", text: `**Answer ${page.sent.length}.**` });
      session.questions = questions;
    }
    return reply(session);
  };
  const getUserMedia = async () => {
    assert.equal(page.speaking(), false, "the microphone opens while Ideamill speaks");
    const track = { live: true, stop() { this.live = false; }, addEventListener() {} };
    page.tracks.push(track);
    return { getTracks: () => [track] };
  };
  const speechSynthesis = {
    getVoices: () => [],
    speak(utterance) {
      assert.equal(page.live(), false, "Ideamill speaks while the microphone is open");
      page.queue.push(utterance);
      page.spoken.push(utterance.text);
    },
    cancel() {
      const old = page.queue.splice(0);
      for (const utterance of old) utterance.onerror?.({ error: "canceled" }); // as browsers do
    },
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
  class SpeechSynthesisUtterance {
    constructor(text) { this.text = text; }
  }
  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    addEventListener: (type, listener) => page.root.addEventListener(type, listener),
    get activeElement() { return page.focused; },
  };
  const window = { addEventListener: (type, listener) => (listeners[type] ??= []).push(listener), ...(voice && { speechSynthesis }) };
  const localStorage = { getItem: (key) => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) };
  Object.assign(globalThis, { document, window, fetch, AudioContext, AudioWorkletNode, MutationObserver, SpeechSynthesisUtterance, location: { pathname: "/", get hash() { return hash; } } });
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: localStorage });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices: { getUserMedia } } });
  loads++;
  await import(`./app.mjs?conversation=${loads}`);
  await import(`./voice.mjs?conversation=${loads}`);
  await settle();
  return page;
}

test("the microphone is closed while Ideamill speaks", async (t) => {
  const { tell, did } = conversation();
  for (const event of ["on", "talk"]) tell(event);
  assert.equal(tell("answer", "A"), false, "no voice while the microphone is open");
  tell("heard");
  assert.equal(tell("answer", "A"), false);
  assert.deepEqual(did, ["open"]);

  // The microphone and the voice of the page fail the test if both are on.
  const page = await open(t);
  page.turn(true);
  await page.send("A shop.");
  assert.equal(page.speaking(), true);
  assert.equal(page.tracks.length, 0);
  assert.equal(page.spoken[0], "Answer 1.");
  await page.finish();
  assert.equal(page.live(), true);
  page.id("accept-all").fire("click"); // a button instead of speaking
  await settle();
  assert.equal(page.live(), false);
  assert.equal(page.speaking(), true);
});

test("the microphone opens by itself after the voice ends", async (t) => {
  const page = await open(t);
  page.turn(true);
  await page.send("A shop.");
  await page.finish();
  assert.equal(page.live(), true);
  await page.answer("Yes to all.");
  assert.equal(page.live(), false, "silence ends the recording");
  assert.match(page.sent[1], /^Yes to all:\n- Who: Only for your team\./);
  assert.equal(page.id("message").value, "");
  assert.equal(page.speaking(), true, "the next answer is read");

  await page.finish();
  await page.answer("");
  assert.equal(page.sent.length, 2);
  assert.equal(page.live(), true, "a noise does not end the conversation");
  await page.hear(5 * 60 * 1000, 0.001);
  assert.equal(page.live(), false);
  assert.equal(page.uploads, 2, "silence alone is not written down");
});

test("noise around does not end the recording of the page", async (t) => {
  const page = await open(t);
  page.turn(true);
  await page.send("A shop.");
  await page.finish();
  await page.hear(20000, 0.0316); // a level of 0.5
  assert.equal(page.live(), true, "nobody spoke yet");
  assert.equal(page.uploads, 0);
  page.text = "Yes to all.";
  await page.hear(400, 0.3);
  await page.hear(1600, 0.0316);
  assert.equal(page.live(), false);
  assert.equal(page.uploads, 1);
  assert.equal(page.sent.length, 2);
});

test("the button, the space bar and other keys stop the voice of the page", async (t) => {
  const page = await open(t);
  page.turn(true);
  await page.send("A shop.");
  page.root.fire("keydown", { key: "a" });
  assert.equal(page.speaking(), false);
  await settle();
  assert.equal(page.live(), false);
  assert.equal(page.id("speak-problem").textContent, "");

  await page.send("More.");
  assert.equal(page.speaking(), true);
  await page.key(" ");
  assert.equal(page.speaking(), false);
  assert.equal(page.live(), true);
  await page.key("Escape");
  assert.equal(page.live(), false);

  await page.send("More.");
  page.id("speak").fire("pointerdown", { button: 0, pointerId: 1 });
  assert.equal(page.speaking(), false);
  await settle();
  assert.equal(page.live(), true);
  await page.hear(400, 0.1);
  await page.hear(3000, 0.001);
  assert.equal(page.live(), true, "a hold ends by letting go");
  page.id("speak").fire("pointerup", { button: 0, pointerId: 1 });
  await settle();
  assert.equal(page.live(), false);
});

test("another session silences the voice", async (t) => {
  const page = await open(t);
  page.turn(true);
  await page.send("A shop.");
  await page.go(2);
  assert.equal(page.speaking(), false);
  assert.equal(page.live(), false);
});

test("a voice that the browser refuses is a problem in words", async (t) => {
  const page = await open(t);
  page.turn(true);
  await page.send("A shop.");
  page.queue.shift().onerror({ error: "not-allowed" });
  await settle();
  assert.match(page.id("speak-problem").textContent, /did not read aloud/);
  assert.equal(page.speaking(), false);
  assert.equal(page.live(), false);
});

test("the conversation is off by default", async (t) => {
  const page = await open(t);
  assert.equal(page.id("conversation").hidden, false);
  assert.equal(page.id("conversation-on").checked, false);
  await page.send("A shop.");
  assert.deepEqual(page.spoken, []);
  assert.equal(page.tracks.length, 0);

  const silent = await open(t, { voice: false });
  assert.equal(silent.id("conversation").hidden, true, "a browser without a voice does not offer it");
});

test("the choice of the conversation is kept in the browser", async (t) => {
  const page = await open(t);
  page.turn(true);
  const again = await open(t, { storage: page.storage });
  assert.equal(again.id("conversation-on").checked, true);
  assert.equal(again.live(), false, "nothing starts before the first answer");
  await again.send("A shop.");
  assert.equal(again.speaking(), true);
  again.id("conversation-stop").fire("click");
  const last = await open(t, { storage: page.storage });
  assert.equal(last.id("conversation-on").checked, false);
});
