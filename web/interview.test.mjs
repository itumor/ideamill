// Runs the real page, index.html with app.mjs and interview.mjs, against a small document
// and a server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tagName: tag.toUpperCase(), tag, attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "" });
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
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return true;
  }
  focus() { if (this.visible) this.page.focused = this; }
  scrollIntoView() { this.page.scrolled = this; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
  // click does what a person can do: only visible buttons.
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click");
    if (this.getAttribute("type") !== "submit") return;
    let form = this;
    while (form.tag !== "form") form = form.parent;
    assert.equal(form.fire("submit"), false, "the form would leave the page");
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

const emptyBrief = { problem: "", users: "", outcome: "", in_scope: [], out_of_scope: [], constraints: [], decisions: [], assumptions: [], risks: [], terms: [] };
const questions = [
  { id: "r1q1", title: "Who", text: "Is it for your team?", recommended: "Only for your team." },
  { id: "r1q2", title: "Where", text: "Should it live in the chat?", recommended: "In the chat you use." },
];
const idOf = (n) => String(n).padStart(16, "0");

let loads = 0;

// open loads the page with one session for each entry and shows the first.
async function open(...entries) {
  const sessions = entries.map((more, i) => ({ id: idOf(i + 1), title: `Idea ${i + 1}`, created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: emptyBrief, ...more }));
  let hash = `#/s/${idOf(1)}`;
  let changed;
  const page = { focused: null, sessions, sent: [], error: null, gate: null, next: { say: "Go on.", questions: [], brief: emptyBrief } };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.button = (name, area = page.root) => {
    const found = area.all().find((e) => e.tag === "button" && e.textContent === name && e.visible);
    assert.ok(found, `there is no button ${name}`);
    return found;
  };
  page.cards = () => page.id("questions").children;
  page.input = (card) => card.all().find((e) => e.tag === "input");
  page.write = (text) => {
    page.id("message").value = text;
    page.button("Send").click();
  };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    changed();
    await settle();
  };
  const fetch = async (url, { method, body }) => {
    const reply = (status, answer) => {
      const text = JSON.stringify(answer);
      return { ok: status < 400, status, json: async () => JSON.parse(text) };
    };
    if (url === "api/sessions") return reply(200, sessions);
    const [, id, messages] = /^api\/sessions\/([0-9]+)(\/messages)?$/.exec(url);
    const session = sessions.find((s) => s.id === id);
    if (method === "PATCH") Object.assign(session, JSON.parse(body));
    if (!messages) return reply(200, session);
    assert.equal(method, "POST");
    const { text } = JSON.parse(body);
    page.sent.push(text);
    if (page.gate) await page.gate;
    if (page.error) return reply(502, { error: page.error });
    const { say, ...rest } = page.next;
    session.messages = [...session.messages, { role: "person", text }, { role: "ideamill", text: say }];
    return reply(200, Object.assign(session, rest));
  };
  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.active = () => document.activeElement;
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  const location = { pathname: "/", get hash() { return hash; }, set hash(value) { hash = value; } };
  Object.assign(globalThis, { document, window, location, fetch });
  await import(`./app.mjs?interview=${++loads}`);
  await settle();
  return page;
}

// hold lets the next rounds wait until the returned function is called.
function hold(page) {
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  return async () => {
    page.gate = null;
    release();
    await settle();
  };
}

async function settle() {
  for (let i = 0; i < 10; i++) await new Promise(setImmediate);
}

test("titles and answers with script tags show as text", async () => {
  const bad = "<script>alert(1)</script>";
  const page = await open({ title: bad });
  page.next = {
    say: bad,
    questions: [{ id: "r1q1", title: bad, text: bad, recommended: bad }],
    brief: { ...emptyBrief, problem: bad, in_scope: [bad], decisions: [{ what: bad, why: bad }], assumptions: [bad], risks: [bad] },
  };
  const scripts = () => page.root.all().filter((e) => e.tag === "script").length;
  const before = scripts();
  page.write(bad);
  await settle();
  assert.equal(page.id("session-title").textContent, bad);
  assert.deepEqual(page.id("messages").children.map((li) => li.children[1].textContent), [bad, bad]);
  assert.equal(page.cards()[0].all().find((e) => e.tag === "legend").textContent, bad);
  assert.equal(page.id("brief").textContent.split(bad).length - 1, 6);
  assert.equal(scripts(), before);
});

test("the new answer is announced to screen readers", async () => {
  const page = await open({ messages: [{ role: "ideamill", text: "An old answer." }] });
  const news = page.id("news");
  assert.equal(news.getAttribute("role"), "status");
  assert.equal(news.textContent, "", "opening a session announces nothing");
  page.next = { say: "A new answer.", questions, brief: emptyBrief };
  const release = hold(page);
  page.write("An idea");
  await settle();
  assert.match(page.id("working").textContent, /is working/);
  assert.equal(page.id("working").getAttribute("role"), "status");
  await release();
  assert.ok(news.visible);
  assert.equal(news.textContent, "Ideamill: A new answer.\n2 questions are open.");
  assert.equal(page.id("working").textContent, "");
  assert.equal(page.id("message").value, "");
  assert.equal(page.scrolled, page.id("messages").lastElementChild);
});

test("a question card sends the recommendation or an own answer", async () => {
  const page = await open({ questions });
  page.next = { say: "Next.", questions, brief: emptyBrief };
  page.button("Take the recommendation", page.cards()[0]).click();
  await settle();
  const card = page.cards()[1];
  page.button("Send my answer", card).click(); // empty
  await settle();
  assert.equal(page.active(), page.input(card));
  page.input(card).value = " On paper ";
  page.next.questions = [];
  page.button("Send my answer", card).click();
  await settle();
  assert.deepEqual(page.sent, ["Who: Only for your team.", "Where: On paper"]);
  assert.equal(page.id("message").value, "", "a sent answer is not kept");
  assert.equal(page.active(), page.id("chat-title"), "the focus does not get lost with the card");
});

test("an answer typed into another card is kept", async () => {
  const page = await open({ questions });
  page.input(page.cards()[1]).value = "On paper";
  page.id("rename-name").value = "New name";
  page.button("Rename").click();
  await settle();
  assert.equal(page.input(page.cards()[1]).value, "On paper", "a rename leaves the cards alone");
  page.button("Take the recommendation", page.cards()[0]).click();
  await settle();
  assert.equal(page.cards().length, 0);
  assert.equal(page.id("message").value, "Where: On paper");
});

test("one button accepts all recommendations", async () => {
  const page = await open({ questions });
  page.button("Accept all recommendations").click();
  await settle();
  assert.deepEqual(page.sent, ["Yes to all:\n- Who: Only for your team.\n- Where: In the chat you use."]);
  assert.equal(page.id("accept-all").visible, false, "nothing is left to accept");
});

test("an assumption is confirmed or corrected with a normal message", async () => {
  const brief = { ...emptyBrief, assumptions: ["The team has a chat."] };
  const page = await open({ brief });
  page.next.brief = brief;
  page.button("Confirm", page.id("brief")).click();
  await settle();
  page.id("message").value = "By the way";
  page.button("Correct", page.id("brief")).click();
  page.button("Correct", page.id("brief")).click();
  const field = page.id("message");
  assert.equal(page.active(), field);
  assert.equal(field.value, "By the way\nThis assumption is not right: The team has a chat.\nInstead: ");
  page.write(`${field.value}we use mail.`);
  await settle();
  assert.deepEqual(page.sent, [
    "Yes, this assumption is right: The team has a chat.",
    "By the way\nThis assumption is not right: The team has a chat.\nInstead: we use mail.",
  ]);
});

test("the brief shows every part", async () => {
  const page = await open({});
  const parts = () => page.id("brief").children.map((part) => [part.children[0].textContent, part.children[1].textContent]);
  const titles = ["Problem", "Users", "Outcome", "Scope", "Not in scope", "Decisions", "Assumptions", "Risks"];
  assert.deepEqual(parts(), titles.map((title) => [title, "Nothing yet."]));
  page.next.brief = {
    ...emptyBrief, problem: "P", users: "U", outcome: "O", in_scope: ["in 1", "in 2"], out_of_scope: ["out"],
    decisions: [{ what: "D", why: "W" }, { what: "E", why: "" }], assumptions: ["A"], risks: ["R"],
  };
  page.write("An idea");
  await settle();
  assert.deepEqual(parts().map(([, text]) => text), ["P", "U", "O", "in 1in 2", "out", "D\nWhy: WE", "AConfirmCorrect", "R"]);
});

test("a failed call keeps the text and offers to try again", async () => {
  const page = await open({ questions });
  assert.equal(page.id("try-again").visible, false);
  page.error = "Try again: the model failed.";
  page.write("My long idea");
  await settle();
  assert.equal(page.id("failure").textContent, page.error);
  assert.equal(page.id("failure").getAttribute("role"), "alert");
  assert.equal(page.id("message").value, "My long idea");
  assert.equal(page.id("messages").children.length, 0);

  page.id("message").value = "My longer idea"; // the field is what counts
  page.button("Try again").click();
  await settle();
  page.input(page.cards()[0]).value = "Everybody";
  page.button("Send my answer", page.cards()[0]).click();
  await settle();
  assert.equal(page.input(page.cards()[0]).value, "Everybody");
  assert.match(page.id("unsent").textContent, /Who: Everybody/);

  page.error = null;
  page.button("Try again").click();
  await settle();
  assert.deepEqual(page.sent, ["My long idea", "My longer idea", "Who: Everybody", "Who: Everybody"]);
  assert.equal(page.id("failure").textContent, "");
  assert.equal(page.id("try-again").visible, false);
  assert.equal(page.id("unsent").visible, false);
  assert.equal(page.id("message").value, "My longer idea", "what was not sent stays");
});

test("one round at a time, and typing goes on meanwhile", async () => {
  const page = await open({ questions });
  const release = hold(page);
  page.write("first");
  page.button("Send").click();
  page.button("Accept all recommendations").click();
  await settle();
  assert.deepEqual(page.sent, ["first"]);
  assert.equal(page.button("Send").getAttribute("aria-disabled"), "true");
  page.id("message").value = "first\nand second";
  await release();
  assert.equal(page.id("message").value, "and second");
  assert.equal(page.button("Send").getAttribute("aria-disabled"), null);
});

test("another session opened during a round shows its own state", async () => {
  const page = await open({}, {});
  const release = hold(page);
  page.write("for one");
  await settle();
  await page.go(2);
  assert.equal(page.id("message").value, "");
  assert.equal(page.id("working").textContent, "");
  page.id("message").value = "for two";
  page.error = "It failed.";
  await release();
  assert.equal(page.id("session-title").textContent, "Idea 2");
  assert.equal(page.id("failure").textContent, "");

  await page.go(1);
  assert.equal(page.id("failure").textContent, "It failed.");
  assert.equal(page.id("message").value, "for one");
  await page.go(2);
  assert.equal(page.id("message").value, "for two");
});
