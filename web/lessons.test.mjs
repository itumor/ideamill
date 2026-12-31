// Runs the real page, index.html with app.mjs and lessons.mjs, against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { countText, groupText, ordered, ticketText } from "./lessons.mjs";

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
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return true;
  }
  focus() { if (this.visible) this.page.focused = this; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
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
  // A list has the value of its chosen option, as in a browser.
  for (const list of root.all().filter((e) => e.tag === "select")) {
    const options = list.children;
    list.value = (options.find((e) => e.attributes.has("selected")) ?? options[0])?.getAttribute("value") ?? "";
  }
  return root;
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

const group = (tickets) => ({ tickets, score: 80, build: 6.5, acceptance: 3, missing: { goal: 1, tests: 2 }, causes: { refused: 2 } });
const rule = (id, more = {}) => ({
  id, text: `Rule <b>${id}</b>.`, state: "proposed", before: { at_once: 1, stuck: 3 }, after: { at_once: 0, stuck: 0 },
  tickets: [1, 2, 3].map((n) => ({ id: `ann/shop#${n}`, title: `Ticket ${n}`, outcome: n === 3 ? "at_once" : "stuck", ...(n === 3 ? {} : { cause: "refused" }) })),
  ...more,
});

let loads = 0;

// open loads the page at hash with these rules on the server.
async function open(rules, hash = "#/rules") {
  const page = { focused: null, calls: [], changed: [], error: null, found: [] };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.titles = () => page.id("lessons-list").children.map((item) => item.children[0].textContent);
  page.button = (name) => page.id("lessons-list").all().find((e) => e.tag === "button" && e.getAttribute("aria-label") === name) ?? null;
  page.location = {
    pathname: "/",
    get hash() { return hash; },
    set hash(value) {
      hash = value;
      setImmediate(() => page.changed.forEach((listener) => listener()));
    },
  };
  function answer(method, url) {
    if (url === "api/sessions") return [];
    const [, id, decision] = /^api\/lessons\/(.+)\/(.+)$/.exec(url) ?? [];
    if (id) rules.find((one) => one.id === id).state = { accept: "accepted", reject: "rejected", off: "off" }[decision];
    else if (method === "POST") rules.push(...page.found.splice(0));
    return { rules, comparison: { at_once: group(1), stuck: group(3) } };
  }
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.document = document;
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") page.changed.push(listener); } };
  const fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    if (page.error && method === "POST") return Response.json({ error: page.error }, { status: 409 });
    return Response.json(answer(method, url));
  };
  Object.assign(globalThis, { document, window, location: page.location, fetch });
  await import(`./app.mjs?lessons=${++loads}`);
  await settle();
  page.posts = () => page.calls.filter((call) => call.startsWith("POST"));
  return page;
}

test("the texts say how tickets did", () => {
  assert.equal(countText({ at_once: 2, stuck: 1 }), "2 of 3 tickets merged at once, 1 got stuck");
  assert.equal(countText({ at_once: 1, stuck: 0 }), "1 of 1 ticket merged at once, 0 got stuck");
  assert.match(countText({ at_once: 0, stuck: 0 }), /no ticket/);
  assert.match(groupText(group(3)), /^3 tickets, on average score 80, 6\.5 things to build and 3 criteria\. Weak or missing: tests \(2\), goal \(1\)\. Why: .*refused \(2\)$/);
  assert.equal(ticketText({ id: "a/b#1", title: "One", outcome: "stuck", cause: "given_up" }), "One (a/b#1), got stuck: the factory stopped");
  assert.equal(ticketText({ id: "a/b#1", title: "One", outcome: "at_once" }), "One (a/b#1), merged at once");
});

test("rules that wait for a decision come first", () => {
  const list = [rule("a", { state: "rejected" }), rule("b", { state: "accepted" }), rule("c"), rule("d"), rule("e", { state: "off" })];
  assert.equal(ordered(list).map(({ id }) => id).join(""), "dcbea");
  assert.equal(list.map(({ id }) => id).join(""), "abcde", "the given list is changed");
});

test("the link opens the rules, and nothing asks for them before", async () => {
  const page = await open([rule("a")], "");
  assert.deepEqual(page.calls, ["GET api/sessions"]);
  assert.equal(page.id("lessons").visible, false);

  page.location.hash = page.id("lessons-link").href;
  await settle();
  assert.equal(page.id("lessons").visible, true);
  assert.equal(page.id("welcome").visible, false);
  assert.equal(page.id("lessons-link").getAttribute("aria-current"), "page");
  assert.equal(page.focused, page.id("lessons-title"));
  assert.match(page.document.title, /Rules/);
  assert.deepEqual(page.titles(), ["Rule <b>a</b>."], "the text is no HTML");
  assert.match(page.text("lessons-list"), /Ticket 1.*Ticket 2.*Ticket 3.*Before.*1 of 4 tickets.*After.*no ticket has a result yet/);
  assert.match(page.text("lessons-stuck"), /3 tickets/);

  page.location.hash = "#/backlog";
  await settle();
  assert.equal(page.id("lessons").visible, false);
  assert.equal(page.id("backlog").visible, true);
  assert.equal(page.id("lessons-link").getAttribute("aria-current"), null);
});

test("a rule is accepted, turned off and turned on", async () => {
  const page = await open([rule("a")]);
  const accept = page.button("Accept: Rule <b>a</b>.");
  accept.click();
  assert.equal(accept.getAttribute("aria-disabled"), "true");
  accept.click(); // a double click sends one call
  await settle();
  assert.deepEqual(page.posts(), ["POST api/lessons/a/accept"]);
  assert.match(page.text("lessons-working"), /accepted/);
  const off = page.button("Turn off: Rule <b>a</b>.");
  assert.equal(page.focused, off, "the focus stays at the rule");
  assert.equal(page.button("Reject: Rule <b>a</b>."), null);

  off.click();
  await settle();
  assert.equal(page.posts().at(-1), "POST api/lessons/a/off");
  assert.match(page.text("lessons-list"), /Turned off/, "it stays visible");
  page.button("Turn on: Rule <b>a</b>.").click();
  await settle();
  assert.equal(page.posts().at(-1), "POST api/lessons/a/accept");
});

test("a rejected rule stays in the list", async () => {
  const page = await open([rule("a")]);
  page.button("Reject: Rule <b>a</b>.").click();
  await settle();
  assert.deepEqual(page.posts(), ["POST api/lessons/a/reject"]);
  assert.match(page.text("lessons-list"), /Rejected/);
});

test("a look shows what is new, once", async () => {
  const page = await open([]);
  assert.equal(page.id("lessons-none").visible, true);
  page.found = [rule("a"), rule("b")];
  page.id("lessons-look").click();
  assert.match(page.text("lessons-working"), /is looking/);
  page.id("lessons-look").click();
  await settle();
  assert.equal(page.posts().length, 1);
  assert.deepEqual(page.titles(), ["Rule <b>b</b>.", "Rule <b>a</b>."]);
  assert.match(page.text("lessons-working"), /^2 new rules/);
  page.id("lessons-look").click();
  await settle();
  assert.match(page.text("lessons-working"), /no new rule/);
});

test("an error is told and changes nothing", async () => {
  const page = await open([rule("a")]);
  page.error = "Turn off a rule first: 20 are accepted, and more are not possible.";
  page.button("Accept: Rule <b>a</b>.").click();
  await settle();
  assert.match(page.text("lessons-problem"), /Turn off a rule first/);
  assert.equal(page.button("Accept: Rule <b>a</b>.").getAttribute("aria-disabled"), null);
  page.id("lessons-look").click();
  await settle();
  assert.match(page.text("lessons-problem"), /Turn off a rule first/);
  assert.equal(page.id("lessons-look").getAttribute("aria-disabled"), null);
});
