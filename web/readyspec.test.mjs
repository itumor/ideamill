// Runs the real page, index.html with app.mjs, against a small document and a server written here: "Build with Proofmill" while
// the whole specification is not ready, and when it is.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { missingOf } from "./release.mjs";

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
  await import(`./app.mjs?readyspec=${++loads}`);
  await settle();
  return page;
}

const ticket = (key, questions = []) => ({ key, epic: "care", title: `Title ${key}`, goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: questions, covers: [] });
const planOf = (...tickets) => ({ summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }], tickets });
const check = (name, ...reasons) => ({ name, text: `The check ${name}`, ok: !reasons.length, reasons: reasons.map(([place, text]) => ({ place, text })) });
const quality = (...checks) => ({ plan_sha256: "h", score: 95, threshold: 90, categories: [], findings: [], failed: [], checks });
const good = quality(check("specification"), check("open"));

// start opens a published session in which every single ticket is ready. said is what the server says about the quality.
async function start(said, more = {}) {
  const plan = more.plan ?? planOf(ticket("store"), ticket("send"));
  const server = {
    said, sent: [], release: { released: [], already: [], not_released: [] },
    session: {
      id: idOf(1), title: "Idea", stage: "published", repo: "octo/shop", created: "2027-01-01T10:00:00Z", messages: [], questions: [], brief: {}, approvals: {},
      plan, specs: { h: { requirements: [] } }, issues: {}, ...more,
    },
  };
  const page = await open(`#/s/${idOf(1)}`, (method, url, body) => {
    if (url === "api/sessions") return [server.session];
    if (url.endsWith("/readiness")) return { plan, plan_sha256: "h", approved: true, problems: [], waves: [], scores: plan.tickets.map(({ key }) => ({ key, score: 100, result: "ready", problems: [] })) };
    if (url.endsWith("/quality")) return server.said;
    if (/\/(trace|spec|revisions)$/.test(url)) return { status: 404, error: "There is none." };
    if (url.endsWith("/release")) {
      server.sent.push(body.keys);
      return server.release;
    }
    return server.session;
  });
  page.server = server;
  page.boxes = () => page.id("release-view").all().filter((e) => e.tag === "input");
  page.links = () => page.id("release-view").all().filter((e) => e.tag === "a");
  page.off = () => page.id("release-send").getAttribute("aria-disabled") === "true";
  page.press = async () => {
    page.id("release-send").click();
    await settle();
  };
  return page;
}

test("no ticket is ready while the specification is not, and the page says what is missing first", async () => {
  const question = "Who pays?";
  const page = await start(
    quality(check("specification"), check("open", ["send", `Answer "${question}".`]), check("scenarios", ["R1.1", "It has no test."])),
    { plan: planOf(ticket("store"), ticket("send", [question])) },
  );
  assert.equal(page.id("release").visible, true);
  assert.doesNotMatch(page.text("release-view"), /Tickets that are ready/);
  assert.equal(page.boxes().length, 0);
  assert.match(page.text("release-view"), /Missing first: Still to decide: 1 question is open\..*1 more thing is missing/);
  assert.equal(page.off(), true);
  await page.press();
  assert.deepEqual(page.server.sent, []);
  page.links()[0].click();
  assert.equal(page.active(), page.id("settle-title"), "the link leads to the place");
});

test("a plan without a specification and an unreadable quality offer nothing", async () => {
  const page = await start({ status: 404, error: "There is none." });
  assert.match(page.text("release-view"), /Missing first: Requirements: Write the specification/);
  assert.equal(page.boxes().length, 0);
  page.links()[0].click();
  assert.equal(page.active(), page.id("writespec-title"));

  const broken = await start({ status: 500, error: "Look at the output." });
  assert.equal(broken.text("release-view"), "");
  assert.equal(broken.text("release-problem"), "Look at the output.");
  broken.server.said = good;
  await broken.press(); // tries again
  assert.equal(broken.text("release-problem"), "");
  assert.equal(broken.boxes().length, 2);
  assert.deepEqual(broken.server.sent, []);
});

test("a ready specification gets the offer of today", async () => {
  const page = await start(good);
  assert.match(page.text("release-view"), /Tickets that are ready/);
  assert.deepEqual(page.boxes().map((box) => [box.parent.textContent, box.checked]), [["Title store (store)", true], ["Title send (send)", true]]);
  assert.doesNotMatch(page.text("release-view"), /Missing first/);
  assert.equal(page.off(), false);
  await page.press();
  assert.deepEqual(page.server.sent, [["store", "send"]]);
});

test("a refusal of the server makes the page look again", async () => {
  const page = await start(good);
  page.server.release = { status: 409, error: "The specification is not ready." };
  page.server.said = quality(check("score", ["Specification", "The score is 80."]));
  await page.press();
  assert.equal(page.text("release-problem"), "The specification is not ready.");
  assert.equal(page.boxes().length, 0);
  assert.match(page.text("release-view"), /Missing first: Specification: The score is 80\./);
});

test("the first reason counts, and a check without a reason still closes", () => {
  const session = { plan: planOf(ticket("send")), questions: [], brief: {} };
  assert.equal(missingOf(session), null);
  assert.equal(missingOf(session, good.checks), null);
  const first = missingOf(session, [check("specification"), check("open", ["Interview", "Answer it."], ["Brief", "Decide it."]), check("plan", ["send", "Correct it."])]);
  assert.deepEqual([first.title, first.name, first.text, first.more], ["chat-title", "Interview", "Answer it.", 2]);
  assert.equal(missingOf(session, [{ name: "new", text: "All is well", ok: false, reasons: [] }]).title, "quality-title");
});
