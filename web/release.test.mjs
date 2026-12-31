// Runs the real page, index.html with app.mjs and release.mjs, against a small document and a
// server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "" });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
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
  focus() {}
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) { for (const listener of this.listeners[type] ?? []) listener({ type, target: this, preventDefault() {}, stopPropagation() {} }); }
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.fire("click");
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

const ticket = (key, after = []) => ({ key, epic: "care", title: `Title ${key}`, goal: "", build: [], acceptance: [], tests: [], not_in: [], after, risk: "low", open: [], covers: [] });
const newPlan = () => ({
  summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }],
  tickets: [ticket("send", ["store"]), ticket("store"), ticket("draft")],
});
const issues = Object.fromEntries(["care", "store", "send", "draft"].map((key, i) => [key, { repo: "octo/shop", number: 11 + i, id: i + 1 }]));

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
const hashOf = (plan) => `hash of ${JSON.stringify(plan)}`;
const idOf = (n) => String(n).padStart(16, "0");
const item = (key) => ({ key, title: `Title ${key}`, number: issues[key].number, url: "" });
let loads = 0;

// open loads the page with one session for each entry, published unless it says otherwise. The ticket draft is not ready.
async function open(...entries) {
  const sessions = entries.map((more, i) => ({
    id: idOf(i + 1), title: `Idea ${i + 1}`, stage: "published", repo: "octo/shop", created: "2026-01-01T00:00:00Z", messages: [], questions: [],
    brief: {}, approvals: {}, issues, plan: newPlan(), ...more,
  }));
  let hash = `#/s/${idOf(1)}`;
  let changed;
  const page = { sessions, sent: [], gate: null, broken: false, answer: [200, { released: [item("store"), item("send")], already: [], not_released: [] }] };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.boxes = () => page.id("release-view").all().filter((e) => e.tag === "input");
  page.press = async () => {
    page.id("release-send").click();
    await settle();
  };
  page.choose = (n, on) => {
    page.boxes()[n].checked = on;
    page.boxes()[n].fire("change");
  };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    changed();
    await settle();
  };
  const answer = async (url, body) => {
    if (url === "api/sessions") return [200, sessions];
    const [, id, , what] = /^api\/sessions\/([0-9]+)(\/([a-z]+))?/.exec(url);
    const session = sessions.find((s) => s.id === id);
    if (what === "release") {
      page.sent.push(body);
      if (page.gate) await page.gate;
      return page.answer;
    }
    if (what === "readiness") {
      if (page.broken) return [500, { error: "Look at the output." }];
      const scores = session.plan.tickets.map(({ key }) => (key === "draft"
        ? { key, score: 80, result: "refine", problems: [{ part: "tests", lost: 10, text: "the tests are missing" }, { part: "not_in", lost: 10, text: "the limits are missing" }] }
        : { key, score: 100, result: "ready", problems: [] }));
      return [200, { plan: session.plan, plan_sha256: hashOf(session.plan), approved: true, problems: [], waves: [], scores }];
    }
    return [200, session];
  };
  const fetch = async (url, { body }) => {
    const [status, value] = await answer(url, body && JSON.parse(body));
    const text = JSON.stringify(value);
    return { ok: status < 400, status, json: async () => JSON.parse(text) };
  };
  const document = { title: "", activeElement: null, getElementById: page.id, createElement: (tag) => new Element(page, tag) };
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  Object.assign(globalThis, { document, window, fetch, location: { pathname: "/", get hash() { return hash; } } });
  await import(`./app.mjs?release=${++loads}`);
  await settle();
  return page;
}

test("only a published plan offers tickets", async () => {
  const page = await open({ stage: "approved" }, { plan: undefined, stage: "interview" }, {});
  assert.equal(page.id("release").visible, false);
  await page.go(2);
  assert.equal(page.id("release").visible, false);
  await page.go(3);
  assert.equal(page.id("release-send").visible, true);
  assert.equal(page.sent.length, 0);
});

test("only ready tickets can be chosen and the others show what is missing", async () => {
  const page = await open({});
  assert.deepEqual(page.boxes().map((box) => box.parent.textContent), ["Title send (send)", "Title store (store)"]);
  const text = page.text("release-view");
  for (const part of ["Title draft (draft): refine", "the tests are missing", "the limits are missing"]) assert.ok(text.includes(part), `${part} is missing in ${text}`);
  assert.doesNotMatch(text, /Care/, "an epic is offered");

  page.choose(0, false);
  await page.press();
  assert.deepEqual(page.sent, [{ plan_sha256: hashOf(newPlan()), repo: "octo/shop", keys: ["store"] }]);
  page.choose(1, false);
  await page.press();
  assert.equal(page.sent.length, 1, "nothing was chosen");
  assert.match(page.text("release-problem"), /Choose at least one ticket/);
});

test("the page says once that Proofmill needs features.after_labels", async () => {
  const page = await open({});
  await page.press();
  const seen = page.root.all().filter((e) => e.visible && e.childNodes.some((n) => typeof n === "string" && n.includes("features.after_labels")));
  assert.equal(seen.length, 1);
  assert.equal(page.text("session").split("features.after_labels").length, 2);
});

test("the page names the blocker that was not released", async () => {
  const page = await open({});
  page.answer = [200, { released: [], already: [], not_released: [{ ...item("send"), blockers: ["store"] }, { ...item("store"), blockers: [], reason: "it needs a label with 51 characters" }] }];
  await page.press();
  const text = page.text("release-result");
  assert.match(text, /Title send \(send\): it waits for Title store \(store\), not released yet/);
  assert.match(text, /Title store \(store\): it needs a label with 51 characters/);
  assert.match(page.text("release-working"), /0 tickets were given to Proofmill\. 2 were not released/);
});

test("a double click releases once, and the result links to the issues", async () => {
  const page = await open({}, {});
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  page.id("release-send").click();
  page.id("release-send").click();
  await settle();
  assert.equal(page.id("release-send").getAttribute("aria-disabled"), "true");
  assert.match(page.text("release-working"), /setting the labels/);
  await page.go(2); // the other session shows nothing of it
  assert.equal(page.text("release-working"), "");
  release();
  await settle();
  assert.equal(page.text("release-result"), "");
  await page.go(1);
  assert.equal(page.sent.length, 1);
  assert.match(page.text("release-working"), /2 tickets were given to Proofmill/);
  const links = page.id("release-result").all().filter((e) => e.tag === "a").map((e) => e.getAttribute("href"));
  assert.deepEqual(links, ["https://github.com/octo/shop/issues/12", "https://github.com/octo/shop/issues/13"]);
});

test("after an error the page says what to do and the next press goes on", async () => {
  const page = await open({});
  page.answer = [502, { error: "Try again: GitHub has a problem." }];
  await page.press();
  assert.equal(page.text("release-problem"), "Try again: GitHub has a problem.");
  page.answer = [200, { released: [item("send")], already: [item("store")], not_released: [] }];
  await page.press();
  assert.equal(page.text("release-problem"), "");
  assert.match(page.text("release-result"), /Left alone.*Title store/);

  // The plan was changed elsewhere: the new one is offered, and the reason stays.
  page.sessions[0].plan = { ...newPlan(), tickets: [ticket("store")] };
  page.answer = [409, { error: "Look at the plan again." }];
  await page.press();
  assert.equal(page.text("release-problem"), "Look at the plan again.");
  assert.equal(page.text("release-result"), "");
  assert.equal(page.boxes().length, 1);
});

test("a failed look at the tickets can be repeated with the button", async () => {
  const page = await open({ stage: "approved" }, {});
  page.broken = true;
  await page.go(2);
  assert.match(page.text("release-problem"), /Look at the output/);
  page.broken = false;
  await page.press();
  assert.equal(page.sent.length, 0);
  assert.equal(page.text("release-problem"), "");
  assert.equal(page.boxes().length, 2);
});
