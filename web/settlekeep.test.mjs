// Runs the real page, index.html with app.mjs, and loads it again: the recommended answers come from the session, and what was
// typed comes from the storage of the tab. Document, storage and server are written here.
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
    this.focus();
    if (this.fire("click") && this.tag === "a") this.page.go(this.href);
    if (this.getAttribute("type") === "submit") this.closest("form").requestSubmit();
  }
  closest(tag) { return this.tag === tag ? this : this.parent.closest(tag); }
  // type writes into a field.
  type(text) {
    this.value = text;
    this.fire("input");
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
const id = "0123456789abcdef";
const questions = [
  { id: "q1", text: "What for intervals.csv < 1?", question: "What does the page show for a wrong number?", answer: "It shows: Too many.", reason: "It says what is wrong.", for: "small" },
  { id: "q2", text: "Sorting?", question: "How is the list sorted?", answer: "The list is sorted by name.", reason: "People look for a name.", for: "person" },
];
const [number, sort] = questions;
const colour = { id: "q3", text: "Colour?", question: "Which colour has the button?", answer: "It is green.", reason: "Plants are green.", for: "small" };

const planOf = (...open) => ({
  summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }],
  tickets: [{ key: "send", epic: "care", title: "Send", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: open.map(({ text }) => text), covers: [] }],
});
const stored = (...list) => Object.fromEntries(list.map(({ id: key, ...one }) => [key, one]));

// newTab is what outlives a load of the page: the storage of the tab and the session of the server.
function newTab(session) {
  const kept = new Map();
  return {
    kept, settles: [], asked: 0, refuse: null,
    storage: { getItem: (key) => kept.get(key) ?? null, setItem: (key, value) => kept.set(key, String(value)), removeItem: (key) => kept.delete(key) },
    session: { id, title: "Plants", stage: "planned", repo: "", created: "2027-01-01T10:00:00Z", messages: [], questions: [], brief: {}, approvals: {}, issues: {}, settled: {}, ...session },
  };
}

// settleOn does what POST /settle does, as far as the page sees it. asked counts the calls of the model.
function settleOn(tab, body) {
  tab.settles.push(body);
  if (tab.refuse) return tab.refuse;
  const { answers = [], again = false } = body;
  const open = [...questions, colour].filter(({ text }) => tab.session.plan.tickets[0].open.includes(text));
  const left = open.filter((one) => !answers.some((given) => given.id === one.id));
  const recommendations = { ...tab.session.recommendations };
  for (const one of open) if (!left.includes(one)) delete recommendations[one.id];
  const missing = answers.length ? [] : left.filter((one) => again || !recommendations[one.id]);
  if (missing.length) tab.asked++;
  Object.assign(recommendations, stored(...missing.map((one) => (again ? { ...one, answer: `Now: ${one.answer}` } : one))));
  tab.session = { ...tab.session, recommendations, plan: planOf(...left) };
  return {
    session: tab.session, settled: answers.length,
    questions: left.map(({ id: key, text }) => ({ id: key, question: text, answer: "", reason: "", for: "person", ...recommendations[key], tickets: ["send"] })),
  };
}

let loads = 0;

// open loads the page in the tab; calling it again is a reload.
async function open(tab, storage = () => tab.storage) {
  const page = { focused: null };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.text = (name) => page.id(name).textContent;
  page.cards = () => page.id("settle-questions").children;
  page.fields = (area = "settle-questions") => page.id(area).all().filter((e) => e.tag === "input");
  page.button = (area, text) => page.id(area).all().find((e) => e.tag === "button" && e.visible && e.textContent === text);
  page.press = async (button) => {
    assert.ok(button, "there is no such button");
    button.click();
    await settle();
  };
  const answer = (method, url, body) => {
    const what = url.split("/")[3] ?? "";
    if (url === "api/sessions") return [tab.session];
    if (what === "settle") return settleOn(tab, body);
    if (what === "readiness") return { plan: tab.session.plan, plan_sha256: "h", approved: false, problems: [], waves: [], scores: [] };
    if (what === "step") return { running: false, name: "" };
    return what === "" ? tab.session : { status: 404, error: "There is none." };
  };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  const fetch = async (url, { method, body }) => {
    const value = answer(method, url, body && JSON.parse(body));
    return value.error ? Response.json({ error: value.error }, { status: value.status }) : Response.json(value);
  };
  const window = { confirm: () => true, addEventListener() {}, get sessionStorage() { return storage(); } };
  Object.assign(globalThis, { document, window, location: { pathname: "/", hash: `#/s/${id}` }, fetch });
  await import(`./app.mjs?settlekeep=${++loads}`);
  await settle();
  return page;
}

function wantCards(page, ...list) {
  assert.equal(page.cards().length, list.length);
  list.forEach(({ question, answer, reason }, i) => {
    for (const part of [question, answer, reason]) assert.ok(page.cards()[i].textContent.includes(part), part);
  });
}

test("the same recommendations are shown after loading again and no model was asked", async () => {
  const tab = newTab({ plan: planOf(...questions), recommendations: {} });
  let page = await open(tab);
  await page.press(page.id("settle-ask"));
  wantCards(page, ...questions);
  assert.equal(tab.asked, 1);

  page = await open(tab);
  wantCards(page, ...questions);
  assert.equal(page.id("settle-all").visible, true);
  assert.equal(page.id("settle-again").visible, true);
  assert.equal(page.id("settle-ask").visible, false);
  assert.equal(tab.settles.length, 1, "opening the page sends nothing");

  await page.press(page.id("settle-all"));
  assert.deepEqual(tab.settles[1].answers.map(({ id: key, answer }) => [key, answer]), questions.map(({ id: key, answer }) => [key, answer]));
});

test("only the question that was not answered is left after loading again", async () => {
  const tab = newTab({ plan: planOf(...questions), recommendations: stored(...questions) });
  let page = await open(tab);
  await page.press(page.button("settle-questions", "Take this answer"));
  assert.deepEqual(tab.settles[0].answers.map(({ id: key }) => key), ["q1"]);
  wantCards(page, sort);
  page = await open(tab);
  wantCards(page, sort);
  assert.equal(tab.asked, 0);
});

test("a new question stands beside the recommendations with a button that asks", async () => {
  const tab = newTab({ plan: planOf(...questions, colour), recommendations: stored(...questions) });
  const page = await open(tab);
  assert.ok(page.cards()[2].textContent.includes(colour.text));
  assert.equal(page.fields().length, 2);
  await page.press(page.id("settle-ask"));
  assert.deepEqual(tab.settles, [{}]);
  wantCards(page, ...questions, colour);
  assert.equal(page.id("settle-ask").visible, false);
});

test("a typed answer stands in the field after loading again", async () => {
  const tab = newTab({ plan: planOf(...questions), recommendations: stored(...questions) });
  let page = await open(tab);
  page.fields()[0].type("It shows nothing.");
  page.fields()[1].type("By age.");
  page = await open(tab);
  assert.deepEqual(page.fields().map(({ value }) => value), ["It shows nothing.", "By age."]);

  // After an error the words stay, and once they were sent they are gone.
  tab.refuse = { status: 422, error: "Answer in fewer words." };
  await page.press(page.button("settle-questions", "Take this answer"));
  page = await open(tab);
  assert.equal(page.fields()[0].value, "It shows nothing.");
  tab.refuse = null;
  await page.press(page.button("settle-questions", "Take this answer"));
  assert.equal(tab.settles.at(-1).answers[0].answer, "It shows nothing.");
  page = await open(tab);
  assert.deepEqual(page.fields().map(({ value }) => value), ["By age."]);
  await page.press(page.id("settle-all"));
  assert.equal(tab.kept.size, 0, "nothing is kept of what was sent");
});

test("a correction that was cancelled is not kept", async () => {
  const { question, answer, reason } = number;
  const tab = newTab({ plan: planOf(), settled: { q1: { question, answer, reason, by: "ideamill" } } });
  const page = await open(tab);
  await page.press(page.button("settle-alone", "Correct"));
  page.fields("settle-alone")[0].type("It shows nothing.");
  assert.equal(tab.kept.size, 1);
  await page.press(page.button("settle-alone", "Cancel"));
  assert.equal(tab.kept.size, 0);
});

test("a storage that is refused or broken does no harm", async () => {
  const refuse = () => { throw new Error("refused"); };
  const broken = { getItem: () => "{no json", setItem: refuse, removeItem: refuse };
  for (const storage of [refuse, () => undefined, () => broken]) {
    const tab = newTab({ plan: planOf(...questions), recommendations: stored(...questions) });
    const page = await open(tab, storage);
    page.fields()[0].type("It shows nothing.");
    await page.press(page.button("settle-questions", "Take this answer"));
    assert.equal(tab.settles[0].answers[0].answer, "It shows nothing.");
    wantCards(page, sort);
  }
});

test("Recommend again asks for all questions", async () => {
  const tab = newTab({ plan: planOf(...questions), recommendations: stored(...questions) });
  let page = await open(tab);
  assert.equal(page.text("settle-again"), "Recommend again");
  await page.press(page.id("settle-again"));
  assert.deepEqual(tab.settles, [{ again: true }]);
  const renewed = questions.map((one) => ({ ...one, answer: `Now: ${one.answer}` }));
  wantCards(page, ...renewed);
  page = await open(tab);
  wantCards(page, ...renewed);
});

test("an idea of an older version shows the questions and the button as before", async () => {
  const tab = newTab({ plan: planOf(...questions) });
  const page = await open(tab);
  assert.equal(page.cards().length, 2);
  questions.forEach(({ text }, i) => assert.equal(page.cards()[i].textContent, text));
  assert.equal(page.fields().length, 0);
  assert.equal(page.id("settle-ask").visible, true);
  assert.equal(page.id("settle-all").visible, false);
  assert.equal(page.id("settle-again").visible, false);
  assert.deepEqual(tab.settles, []);
});
