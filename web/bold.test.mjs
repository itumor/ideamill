// Words between stars in an answer: bold in the page, and without stars for the voice and the live region.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { boldParts, withoutStars } from "./bold.mjs";
import { textToRead } from "./conversation.mjs";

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
  await import(`./app.mjs?bold=${++loads}`);
  await settle();
  return page;
}

const said = "**My assumptions:** the team is small.\nA <b>name</b> has *50* letters.";
const shown = "My assumptions: the team is small.\nA <b>name</b> has *50* letters.";

// start opens a session with one answer and sends a message that gets another one.
async function start(more) {
  const session = {
    id: idOf(1), title: "Idea", stage: "interview", created: "2027-01-01T10:00:00Z", questions: [], brief: {}, approvals: {}, issues: {},
    messages: [{ role: "person", text: "Use **two** stars" }, { role: "ideamill", text: said }], ...more,
  };
  const page = await open(`#/s/${idOf(1)}`, (method, url, body) => {
    if (url === "api/sessions") return [session];
    if (url.endsWith("/messages")) return { ...session, messages: [...session.messages, { role: "person", text: body.text }, { role: "ideamill", text: said }] };
    return session;
  });
  page.strong = (id) => page.id(id).all().filter((e) => e.tag === "strong").map((e) => e.textContent);
  return page;
}

test("bold words of an answer are bold without stars, and <b> stays these letters", async () => {
  const page = await start();
  const [person, answer] = page.id("messages").children;
  assert.equal(answer.children[1].textContent, shown);
  assert.deepEqual(page.strong("messages"), ["My assumptions:"]);
  assert.equal(page.id("messages").all().filter((e) => e.tag === "b").length, 0);
  assert.ok(person.textContent.includes("Use **two** stars"), "the words of the person stay as they are");
});

test("the live region and the voice get no stars", async () => {
  const page = await start();
  page.id("message").value = "Hello";
  page.id("message-form").requestSubmit();
  await settle();
  assert.equal(page.text("news"), `Ideamill: ${shown}`);
  const { text } = textToRead({ text: said });
  assert.ok(text.startsWith("My assumptions: the team is small."));
  assert.ok(!text.includes("**"));
});

test("questions, the brief and their buttons have no stars", async () => {
  const text = "The **office** pays";
  const page = await start({ questions: [{ id: "q", title: "**Who**", text, recommended: text }], brief: { assumptions: [text] } });
  assert.deepEqual(page.strong("questions"), ["Who", "office", "office"]);
  assert.deepEqual(page.strong("brief"), ["office"]);
  const names = page.id("brief").all().filter((e) => e.tag === "button").map((e) => e.getAttribute("aria-label"));
  assert.deepEqual(names, ["Confirm: The office pays", "Correct: The office pays"]);
});

test("only words between two pairs of stars on one line are bold", () => {
  const marked = (text) => boldParts(text).map(({ text: part, bold }) => (bold ? `[${part}]` : part)).join("");
  for (const [text, want] of [
    ["**a** and **b c**", "[a] and [b c]"],
    ["a **b*c** d", "a [b*c] d"],
    ["", ""],
    ...["2 ** 3 ** 4", "**open", "**one\ntwo**", "****", "*a*", "__a__", "# a", "[a](b)", "`a`"].map((same) => [same, same]),
  ]) assert.equal(marked(text), want, text);
  assert.equal(withoutStars("**a** <i>b</i>"), "a <i>b</i>");
});
