// Runs the real page, index.html with app.mjs, against a small document and a server written here: what is offered to Proofmill.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { offerOf } from "./release.mjs";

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
    if (this.fire("click") && this.tag === "a") this.page.go(this.href);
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
  const fetch = async (url, { method, body }) => Response.json(await answer(method, url, body && JSON.parse(body)));
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  const location = { pathname: "/", get hash() { return hash; }, set hash(to) { page.go(to); } };
  Object.assign(globalThis, { document, window, location, fetch });
  await import(`./app.mjs?offer=${++loads}`);
  await settle();
  return page;
}

const ticket = (key) => ({ key, epic: "care", title: `Title ${key}`, goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: [], covers: [] });
const planOf = (...keys) => ({
  summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }], tickets: keys.map(ticket),
});
const ready = (key) => ({ key, score: 100, result: "ready", problems: [] });
const early = "2026-01-01T10:00:00Z";
const late = "2026-01-01T11:00:00Z";
const closed = { state: "stuck", cause: "closed", read: early };

// start opens a published session. stored is its progress, and page.looked what the server finds at the next look.
async function start(t, stored, ...keys) {
  t.mock.timers.enable({ apis: ["setInterval"] });
  const plan = planOf(...keys);
  const session = {
    id: idOf(1), title: "Idea", stage: "published", repo: "octo/shop", created: early, messages: [], questions: [], brief: {}, approvals: {}, plan, progress: stored,
    issues: Object.fromEntries(keys.map((key, i) => [key, { repo: "octo/shop", number: 11 + i, id: i + 1 }])),
  };
  const server = { looked: stored, calls: [] };
  const page = await open(`#/s/${session.id}`, (method, url, body) => {
    server.calls.push(url);
    if (url === "api/sessions") return [session];
    if (url.endsWith("/readiness")) return { plan, plan_sha256: "hash", approved: true, problems: [], waves: [], scores: keys.map(ready) };
    if (url.endsWith("/progress")) return { progress: server.looked };
    if (url.endsWith("/release")) {
      server.sent = body.keys;
      return { released: [], already: [], not_released: [] };
    }
    return session;
  });
  page.server = server;
  page.boxes = () => page.id("release-view").all().filter((e) => e.tag === "input");
  page.offered = () => page.boxes().map((box) => [box.parent.textContent, box.checked]);
  // given returns the list of what is over, or null without one.
  page.given = () => page.id("release-view").children.find((e) => e.children[0].textContent === "Given already or finished") ?? null;
  page.look = async (progress) => {
    server.looked = progress;
    t.mock.timers.tick(5 * 60 * 1000);
    await settle();
  };
  return page;
}

test("a closed ticket is not offered and the other one has a tick", async (t) => {
  const page = await start(t, { store: closed }, "store", "send");
  assert.deepEqual(page.offered(), [["Title send (send)", true]]);
  const given = page.given();
  assert.match(given.textContent, /Title store \(store\): .*closed/);
  assert.equal(given.all().filter((e) => e.tag === "input").length, 0);
  assert.equal(given.all().find((e) => e.tag === "a").href, "https://github.com/octo/shop/issues/11");
  page.id("release-send").click();
  await settle();
  assert.deepEqual(page.server.sent, ["send"]);
});

test("a later look at the progress takes a ticket out of the offer", async (t) => {
  const page = await start(t, {}, "store", "send", "pay");
  assert.equal(page.given(), null);
  assert.equal(page.boxes().length, 3);
  page.boxes()[1].checked = false;
  page.boxes()[1].fire("change");
  page.boxes()[2].focus();

  const readings = () => page.server.calls.filter((url) => url.endsWith("/readiness")).length;
  const before = readings();
  await page.look({ store: { state: "building", read: late } });
  assert.deepEqual(page.offered(), [["Title send (send)", false], ["Title pay (pay)", true]]);
  assert.match(page.given().textContent, /Title store \(store\): is being built/);
  assert.equal(page.active(), page.boxes()[1], "the focus stays on the same ticket");
  assert.equal(readings(), before, "the readiness is not read again");

  const box = page.boxes()[0];
  await page.look({ store: { state: "building", read: late }, send: { state: "waiting", read: late } });
  assert.equal(page.boxes()[0], box, "nothing is drawn again without a reason");
});

test("when all tickets are given, nothing can be sent", async (t) => {
  const page = await start(t, { store: { state: "merged", read: early } }, "store");
  assert.equal(page.boxes().length, 0);
  assert.match(page.text("release-view"), /No other ticket is ready\./);
  page.id("release-send").click();
  await settle();
  assert.equal(page.server.sent, undefined);
});

test("only what is known as given or finished leaves the offer", () => {
  const states = {
    building: true, review: true, merged: true, waiting: false,
    "stuck closed": true, "stuck refused": false, "stuck given_up": false, "stuck gone": false,
  };
  for (const [name, over] of Object.entries(states)) {
    const [state, cause] = name.split(" ");
    const { ready: offered, given } = offerOf(planOf("store"), [ready("store")], { store: { state, cause, read: early } });
    assert.deepEqual([offered.length, given.length], over ? [0, 1] : [1, 0], name);
  }
  // A ticket that is not ready is over all the same, and a key can be a word of JavaScript.
  const { others, given } = offerOf(planOf("store", "constructor"), [], { store: closed });
  assert.deepEqual([others.map((one) => one.ticket.key), given.map(({ key }) => key)], [["constructor"], ["store"]]);
});

test("without a progress the offer is as before", () => {
  const offer = offerOf(planOf("store", "send"), [ready("store")]);
  assert.deepEqual(offer.ready.map(({ key }) => key), ["store"]);
  assert.deepEqual(offer.others.map((one) => one.ticket.key), ["send"]);
  assert.equal("given" in offer, false);
});
