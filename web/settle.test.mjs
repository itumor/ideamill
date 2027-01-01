// Runs the real page, index.html with app.mjs, against a small document and a server written here: the open questions of a
// plan below it, and what Ideamill settled by itself.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { beforeWriting, openQuestions } from "./settle.mjs";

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
const idOf = (n) => String(n).padStart(16, "0");
let loads = 0;

// open loads the page at an address. answer gets the method, the address and the body of a call and returns what the server says.
async function open(hash, answer) {
  let changed;
  const page = { focused: null };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.go = (to) => {
    hash = to;
    setImmediate(() => changed());
  };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.active = () => document.activeElement;
  // An answer is what the server says, or {status, error}.
  const fetch = async (url, { method, body }) => {
    const value = await answer(method, url, body && JSON.parse(body));
    return value.error ? Response.json({ error: value.error }, { status: value.status }) : Response.json(value);
  };
  // button finds a button below the element with that id by its text, and by a part of its name.
  page.button = (area, text, name = "") => page.id(area).all()
    .find((e) => e.tag === "button" && e.visible && e.textContent === text && (e.getAttribute("aria-label") ?? "").includes(name));
  const window = { confirm: () => true, addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  const location = { pathname: "/", get hash() { return hash; }, set hash(to) { page.go(to); } };
  Object.assign(globalThis, { document, window, location, fetch });
  await import(`./app.mjs?settle=${++loads}`);
  await settle();
  return page;
}

const number = { id: "q1", raw: "What for a wrong number?", question: "What does the page show for a wrong number?", answer: "For a number above 99 it shows: Too many.", reason: "It says what is wrong.", for: "small" };
const sort = { id: "q2", raw: "Sorting?", question: "How is the list sorted?", answer: "The list is sorted by name.", reason: "People look for a name.", for: "person" };
const both = [number, sort];

const ticket = (key, questions) => ({ key, epic: "care", title: `Title ${key}`, goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: questions.map(({ raw }) => raw), covers: [] });
const planOf = (...questions) => ({
  summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }],
  tickets: [ticket("send", questions), ticket("store", [])],
});

// start opens a session with a server that follows the rules of POST /settle as far as the page sees them.
async function start(more = {}) {
  const server = {
    session: { id: idOf(1), title: "Idea", stage: "planned", repo: "", created: "2027-01-01T10:00:00Z", messages: [], questions: [], brief: {}, approvals: {}, issues: {}, settled: {}, ...more },
    settles: [], calls: [], made: planOf(...both), refuse: null,
  };
  const entry = ({ id, question, answer, reason, for: who }, known) => ({ id, question, answer: known ? answer : "", reason: known ? reason : "", for: who, tickets: ["send"] });
  const page = await open(`#/s/${idOf(1)}`, (method, url, body) => {
    const { session } = server;
    const what = url.split("/")[3] ?? "";
    server.calls.push(`${method} ${what}`);
    if (url === "api/sessions") return [session];
    if (method === "GET" && ["trace", "spec", "quality", "revisions"].includes(what)) return { status: 404, error: "There is none." };
    switch (`${method} ${what}`) {
      case "POST plan":
        server.session = { ...session, plan: server.made };
        break;
      case "GET readiness": return { plan: session.plan, plan_sha256: "h", approved: false, problems: [], waves: [], scores: [] };
      case "POST spec":
        server.session = { ...session, specs: { h: { requirements: [] } } };
        return { plan_sha256: "h", spec: { requirements: [] }, problems: [] };
      case "POST improve":
        server.session = { ...session, plan: planOf(number) };
        return { stop: "questions", rounds: 1, calls: 2, asked: 1, changed: true, score: 80, threshold: 90, failed: [] };
      case "POST settle": {
        const { answers = [] } = body;
        server.settles.push(answers);
        if (server.refuse) return server.refuse;
        const settled = { ...session.settled };
        for (const { id, question, answer, reason } of answers) settled[id] = { question, answer, reason, by: "person" };
        const left = both.filter(({ id, raw }) => !answers.some((one) => one.id === id) && session.plan.tickets[0].open.includes(raw));
        server.session = { ...session, settled, plan: planOf(...left) };
        return { session: server.session, questions: left.map((one) => entry(one, !answers.length)), settled: answers.length };
      }
    }
    return server.session;
  });
  page.server = server;
  page.press = async (button) => {
    assert.ok(button, "there is no such button");
    button.click();
    await settle();
  };
  page.fields = (area) => page.id(area).all().filter((e) => e.tag === "input");
  return page;
}

test("two open questions are shown with a recommendation, and taking all closes both", async () => {
  const page = await start();
  assert.equal(page.id("settle").visible, false);
  await page.press(page.id("plan-make"));
  assert.deepEqual(page.server.settles, [[]], "after the plan the page asks for the recommendations once");
  assert.equal(page.text("settle-title"), "Still to decide");
  const cards = page.id("settle-questions").children;
  assert.equal(cards.length, 2);
  both.forEach(({ question, answer, reason }, i) => {
    for (const part of [question, answer, reason]) assert.ok(cards[i].textContent.includes(part), part);
  });

  await page.press(page.button("settle", "Take all recommendations"));
  assert.deepEqual(page.server.settles[1].map(({ id, answer, reason }) => [id, answer, reason]), both.map(({ id, answer, reason }) => [id, answer, reason]));
  assert.equal(page.id("settle").visible, false, "nothing is open");
  assert.equal(page.server.settles.length, 2);
});

test("another answer that the person types is sent", async () => {
  const page = await start({ plan: planOf(...both) });
  await page.press(page.id("settle-ask"));
  page.fields("settle-questions")[0].type("  It shows nothing. ");
  page.fields("settle-questions")[1].type("By age.");
  await page.press(page.button("settle-questions", "Take this answer", number.question));
  assert.deepEqual(page.server.settles[1], [{ id: "q1", question: number.question, answer: "It shows nothing.", reason: "" }], "the reason belongs to the recommendation");

  // The other question keeps its recommendation and what was typed.
  const [card, ...rest] = page.id("settle-questions").children;
  assert.equal(rest.length, 0);
  assert.ok(card.textContent.includes(sort.answer));
  assert.equal(page.fields("settle-questions")[0].value, "By age.");
  assert.equal(page.active(), page.id("settle-title"), "the button is gone, and the focus is not lost");
  page.fields("settle-questions")[0].type("");
  await page.press(page.button("settle-questions", "Take this answer"));
  assert.equal(page.server.settles[2][0].answer, sort.answer, "an empty field takes the recommendation");
});

test("all recommendations leave what the person typed", async () => {
  const page = await start({ plan: planOf(...both) });
  await page.press(page.id("settle-ask"));
  page.fields("settle-questions")[1].type("By age.");
  await page.press(page.id("settle-all"));
  assert.deepEqual(page.server.settles[1].map(({ answer }) => answer), [number.answer, "By age."]);
});

test("opening a session asks no model, and the questions stand there with a button that asks", async () => {
  const page = await start({ plan: planOf(...both) });
  assert.deepEqual(page.server.settles, []);
  for (const { raw } of both) assert.ok(page.text("settle-questions").includes(raw));
  assert.equal(page.id("settle-all").visible, false);
  await page.press(page.id("settle-ask"));
  assert.deepEqual(page.server.settles, [[]]);
  assert.equal(page.id("settle-ask").visible, false);
  assert.equal(page.id("settle-all").visible, true);
});

test("a plan without open questions asks for nothing", async () => {
  const page = await start();
  page.server.made = planOf();
  await page.press(page.id("plan-make"));
  assert.deepEqual(page.server.settles, []);
  assert.equal(page.id("settle").visible, false);
});

test("the page says how many questions are open before the specification is written, and it starts all the same", async () => {
  const page = await start({ plan: planOf(...both) });
  assert.match(page.text("writespec-open"), /^2 questions are open\. Answer them first .*better specification/);
  await page.press(page.id("writespec-send"));
  assert.ok(page.server.calls.includes("POST spec"));
  assert.match(beforeWriting(1), /^1 question is open\. Answer it first/);
  assert.equal(beforeWriting(0), "");
});

test("after improving, the page asks for the new questions", async () => {
  const page = await start({ plan: planOf(), specs: { h: { requirements: [] } }, revisions: {} });
  assert.equal(page.text("writespec-open"), "");
  await page.press(page.id("writespec-improve"));
  assert.deepEqual(page.server.settles, [[]]);
  assert.ok(page.text("settle-questions").includes(number.answer));
});

test("what Ideamill settled stands there with its reason and can be corrected", async () => {
  const { question, answer, reason } = number;
  const page = await start({ plan: planOf(), settled: { q1: { question, answer, reason, by: "ideamill" }, q2: { question: sort.question, answer: "By age.", reason: "", by: "person" } } });
  const list = page.id("settle-alone");
  assert.equal(list.visible, true);
  assert.equal(list.children.length, 1, "an answer of the person is none of Ideamill");
  for (const part of [question, answer, reason]) assert.ok(list.textContent.includes(part), part);

  await page.press(page.button("settle-alone", "Correct", question));
  const [field] = page.fields("settle-alone");
  assert.equal(page.active(), field);
  assert.equal(field.value, answer);
  await page.press(page.button("settle-alone", "Send the correction"));
  assert.deepEqual(page.server.settles, [], "the same answer is no correction");
  field.type("It shows nothing.");
  await page.press(page.button("settle-alone", "Send the correction"));
  assert.deepEqual(page.server.settles, [[{ id: "q1", question, answer: "It shows nothing.", reason: "" }]]);
  assert.equal(page.id("settle").visible, false);
});

test("after an error the questions and the typed words stay", async () => {
  const page = await start({ plan: planOf(...both) });
  await page.press(page.id("settle-ask"));
  page.fields("settle-questions")[0].type("It shows nothing.");
  page.server.refuse = { status: 422, error: "Answer in fewer words." };
  await page.press(page.button("settle-questions", "Take this answer"));
  assert.equal(page.text("settle-problem"), "Answer in fewer words.");
  assert.equal(page.fields("settle-questions")[0].value, "It shows nothing.");
  assert.equal(page.id("settle-questions").children.length, 2);
  assert.equal(page.id("settle-all").getAttribute("aria-disabled"), null);
});

test("edits of the plan that nobody saved are saved first", async () => {
  const page = await start({ plan: planOf(...both) });
  await page.press(page.id("settle-ask"));
  await page.press(page.button("plan-view", "Add a ticket"));
  await page.press(page.id("settle-all"));
  assert.equal(page.server.settles.length, 1);
  assert.match(page.text("settle-problem"), /^Save your changes of the plan/);
});

test("the page counts the same questions as the server", () => {
  const plan = { tickets: [{ key: "a", open: ["Who pays?", " "] }, { key: "b", open: ["who pays"] }] };
  const asked = (...texts) => ({ x: { asked: texts.map((text) => ({ text, place: "a" })) } });
  const texts = (session) => openQuestions(session).map(({ text, tickets }) => [text, tickets]);
  const first = ["Who pays?", ["a", "b"]];
  assert.deepEqual(texts(null), []);
  assert.deepEqual(texts({ plan }), [first]);
  for (const [name, more, added] of [
    ["improving asked in the interview", { questions: [{ id: "improve-1", text: "Which server?" }], revisions: asked("Which server?") }, [["Which server?", []]]],
    ["the interview asked", { questions: [{ id: "r1q1", text: "Which server?" }], revisions: asked("Which server?") }, []],
    ["a point of improving", { brief: { risks: ["Open point: Which server?", "It rains"] }, revisions: asked("Which server?") }, [["Which server?", []]]],
    ["a point of nobody", { brief: { risks: ["Open point: Which server?"] } }, []],
    ["a point of the interview", {
      brief: { risks: ["Open point: Which server?"] }, revisions: asked("Which server?"), statements: { S1: { kind: "risk", text: "Open point: Which server?", message: 0, gone: false } },
    }, []],
    ["the same as in a ticket", { brief: { risks: ["Open point: Who pays"] }, revisions: asked("Who pays?") }, []],
  ]) assert.deepEqual(texts({ plan, ...more }), [first, ...added], name);
});
