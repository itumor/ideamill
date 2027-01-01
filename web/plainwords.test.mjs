// The names of the parts of the proposal: a person sees and hears plain words, and what is sent keeps the names.
import { test } from "node:test";
import assert from "node:assert/strict";
import { textToRead } from "./conversation.mjs";
import { confirmed, corrected, plainWords, startInterview } from "./interview.mjs";
import { startQuality } from "./quality.mjs";
import { statementsOf } from "./requirements.mjs";

const stored = "needs: Family members: mark plants watered";
const plain = "What it needs: Family members: mark plants watered";

// A stand-in for each element. It knows only what these tests use.
class Element {
  constructor(tag) { Object.assign(this, { tagName: tag.toUpperCase(), nodes: [], listeners: {}, attributes: {}, dataset: {}, value: "", hidden: false }); }
  get children() { return this.nodes.filter((node) => node instanceof Element); }
  get lastElementChild() { return this.children.at(-1); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  contains() { return false; }
  setAttribute(name, value) { this.attributes[name] = value; }
  removeAttribute(name) { delete this.attributes[name]; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() {}
  scrollIntoView() {}
  all() { return [this, ...this.children.flatMap((child) => child.all())]; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open gives the modules a page. answer is called with the address and the body of each request.
function open(t, answer) {
  const elements = new Map();
  const at = (id) => {
    if (!elements.has(id)) elements.set(id, new Element("div"));
    return elements.get(id);
  };
  const names = ["document", "window", "location", "fetch"];
  const old = names.map((name) => [name, Object.getOwnPropertyDescriptor(globalThis, name)]);
  t.after(() => {
    for (const [name, before] of old) {
      if (before) Object.defineProperty(globalThis, name, before);
      else delete globalThis[name];
    }
  });
  globalThis.document = { getElementById: at, createElement: (tag) => new Element(tag), activeElement: null };
  globalThis.window = new Element("window");
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { body }) => answer(url, body && JSON.parse(body));
  const button = (area, name) => at(area).all().find((e) => e.tagName === "BUTTON" && e.textContent === name);
  return { at, button };
}

const sessionWith = (...assumptions) => ({ id: "0123456789abcdef", messages: [], questions: [], brief: { assumptions } });

test("an assumption about a part is shown in plain words and confirmed as it is stored", async (t) => {
  const sent = [];
  const session = sessionWith(stored);
  const page = open(t, (_, { text }) => {
    sent.push(text);
    return Response.json({ ...session, messages: [{ role: "person", text }, { role: "ideamill", text: stored }] });
  });
  const interview = startInterview((next) => interview.show(next));
  interview.show(session);
  const confirm = page.button("brief", "Confirm");
  const correct = page.button("brief", "Correct");
  assert.ok(page.at("brief").textContent.includes(plain));
  assert.ok(!page.at("brief").all().some((e) => e.textContent.startsWith("needs: ")));
  assert.equal(confirm.attributes["aria-label"], `Confirm: ${plain}`);
  assert.equal(correct.attributes["aria-label"], `Correct: ${plain}`);

  correct.listeners.click();
  assert.equal(page.at("message").value, `This assumption is not right: ${stored}\nInstead: `);
  confirm.listeners.click();
  assert.equal(page.at("unsent").textContent, `Your message: Yes, this assumption is right: ${plain}`);
  await settle();
  assert.deepEqual(sent, [`Yes, this assumption is right: ${stored}`]);
  const chat = page.at("messages").textContent;
  assert.ok(chat.includes(`Yes, this assumption is right: ${plain}`));
  assert.ok(chat.endsWith(plain));
  assert.ok(page.at("news").textContent.startsWith(`Ideamill: ${plain}`));
});

test("an assumption that begins with no part is shown as it is", (t) => {
  const page = open(t);
  const others = ["Note: call Ann", "constructor: x", "Needs more light", "It needs: water", "needs:water"];
  startInterview(() => {}).show(sessionWith(...others));
  const shown = page.at("brief").all().filter((e) => e.tagName === "P").map((e) => e.textContent);
  for (const text of others) {
    assert.equal(plainWords(text), text);
    assert.ok(shown.includes(text), text);
  }
});

test("a part is found at the start of a line, in quotation marks and in the messages of the buttons", () => {
  assert.equal(plainWords("Two things.\nsuccess: No plant dies\nimpact: No paper"), "Two things.\nHow success is measured: No plant dies\nImpact on what exists: No paper");
  for (const mark of ["\"", "“", "„", "«", "'"]) assert.equal(plainWords(`Ideamill assumed: ${mark}depends: The chat`), `Ideamill assumed: ${mark}What it depends on: The chat`);
  assert.equal(plainWords(confirmed(stored)), confirmed(plain));
  assert.equal(plainWords(corrected(stored)), corrected(plain));
  assert.equal(plainWords("The team's needs: water"), "The team's needs: water");
});

test("question cards and open points have plain words", (t) => {
  const page = open(t);
  const text = `Ideamill assumed: "${stored}" What should count?`;
  startInterview(() => {}).show({ ...sessionWith(), questions: [{ id: "q", title: "Who", text, recommended: stored }], brief: { risks: [`Open point: ${text}`] } });
  for (const area of ["questions", "brief"]) assert.ok(page.at(area).textContent.includes(`Ideamill assumed: "${plain}" What should count?`), area);
  assert.ok(page.at("questions").textContent.includes(`Recommended: ${plain}`));
});

test("reading aloud uses the plain words", () => {
  const { text } = textToRead({ text: `**Good.**\n- ${stored}`, questions: [{ title: "Who", text: `Ideamill assumed: "${stored}" Right?`, recommended: stored }] });
  assert.equal(text.split(plain).length, 4);
  assert.ok(!/^needs: /m.test(text));
  assert.ok(textToRead({ text: "Note: call Ann" }).text.startsWith("Note: call Ann"));
});

test("statements of a requirement and findings of the quality have plain words", async (t) => {
  assert.deepEqual(statementsOf({ from: [1] }, { S1: { text: stored } }), [`S1: ${plain}`]);
  const page = open(t, () => Response.json({
    score: 80, threshold: 90, failed: ["x"], categories: [],
    checks: [{ name: "assumptions", text: "No critical assumption", ok: false, reasons: [{ place: "S1", text: `Confirm S1: "${stored}".` }] }],
    findings: [{ category: "intent", severity: "minor", place: "S1", evidence: stored, wrong: `The code refutes the assumption "${stored}".`, write: "Confirm it.", lost: 1 }],
  }));
  startQuality().show({ ...sessionWith(stored), plan: {}, specs: { h: {} } });
  await settle();
  assert.ok(page.at("quality-checks").textContent.includes(`Confirm S1: "${plain}".`));
  assert.ok(page.at("quality-findings").textContent.includes(`Evidence: ${plain}`));
  assert.ok(page.at("quality-findings").textContent.includes(`refutes the assumption "${plain}".`));
});
