// Runs the real page, index.html with app.mjs and publish.mjs, against a small document and a
// server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { issueAddress } from "./plan.mjs";
import { partsOf } from "./publish.mjs";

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
  tickets: [ticket("send", ["store"]), ticket("store")],
});
const keys = ["care", "store", "send"]; // in the order in which they are created
const empty = { labels: [], created: [], updated: [], edited: [], closed: [], missing: [], dropped: [], sub_issues: [], blocked_by: [], not_linked: [] };

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
const hashOf = (plan) => `hash of ${JSON.stringify(plan)}`;
const idOf = (n) => String(n).padStart(16, "0");
const until = () => {
  let release;
  const promise = new Promise((resolve) => { release = resolve; });
  return { promise, release };
};
let loads = 0;

// open loads the page with one session for each entry, approved unless it says otherwise.
async function open(...entries) {
  const sessions = entries.map((more, i) => ({
    id: idOf(i + 1), title: `Idea ${i + 1}`, stage: "approved", repo: "octo/shop", created: "2026-01-01T00:00:00Z", messages: [], questions: [],
    brief: {}, approvals: {}, issues: {}, plan: newPlan(), ...more,
  }));
  let hash = `#/s/${idOf(1)}`;
  let changed;
  // Publishing waits for the promise in gate, and creates only the first stopAt issues.
  const page = { sessions, sent: [], public: false, gate: null, stopAt: Infinity, refuse: null };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.blocked = () => page.id("publish-send").getAttribute("aria-disabled") === "true";
  page.links = (id) => page.id(id).all().filter((e) => e.tag === "a" && !e.parent.hidden).map((e) => e.getAttribute("href"));
  page.press = async (id) => {
    page.id(id).click();
    await settle();
  };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    changed();
    await settle();
  };
  page.create = (session, key) => {
    const taken = Object.keys(session.issues).length;
    session.issues = { [key]: { repo: session.repo, number: 11 + taken, id: 1 }, ...session.issues };
  };
  const publish = async (session, body) => {
    if (page.refuse) return page.refuse;
    if (body.plan_sha256 !== hashOf(session.plan) || body.repo !== session.repo) return [409, { error: "Look again." }];
    const missing = keys.filter((key) => !session.issues[key]);
    const title = (key) => [...session.plan.epics, ...session.plan.tickets].find((one) => one.key === key).title;
    const report = {
      ...empty, dry_run: body.dry_run, repo: session.repo, public: page.public,
      sub_issues: missing.filter((key) => key !== "care").map((to) => ({ from: "care", to })), blocked_by: missing.includes("send") ? [{ from: "send", to: "store" }] : [],
      created: missing.map((key) => ({ key, title: title(key), number: 0, url: "" })),
    };
    if (body.dry_run) return [200, report];
    if (page.gate) await page.gate;
    for (const key of keys) {
      if (Object.keys(session.issues).length >= page.stopAt) return [502, { error: "Try again: GitHub has a problem." }];
      if (!session.issues[key]) page.create(session, key);
    }
    session.stage = "published";
    return [200, report];
  };
  const answer = async (method, url, body) => {
    if (url === "api/sessions") return [200, sessions];
    const [, id, , what] = /^api\/sessions\/([0-9]+)(\/([a-z]+))?/.exec(url);
    const session = sessions.find((s) => s.id === id);
    if (what === "publish") {
      page.sent.push(body);
      return publish(session, body);
    }
    if (what === "readiness") {
      return [200, { plan: session.plan, plan_sha256: hashOf(session.plan), approved: session.stage !== "planned", problems: [], waves: [], scores: session.plan.tickets.map(({ key }) => ({ key, score: 100, result: "ready", problems: [] })) }];
    }
    return [200, session];
  };
  const fetch = async (url, { method, body }) => {
    const [status, value] = await answer(method, url, body && JSON.parse(body));
    const text = JSON.stringify(value);
    return { ok: status < 400, status, json: async () => JSON.parse(text) };
  };
  const document = { title: "", activeElement: null, getElementById: page.id, createElement: (tag) => new Element(page, tag) };
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; } };
  Object.assign(globalThis, { document, window, fetch, location: { pathname: "/", get hash() { return hash; } } });
  await import(`./app.mjs?publish=${++loads}`);
  await settle();
  page.writes = () => page.sent.filter((body) => !body.dry_run);
  return page;
}

test("without a plan, an approval or a repo there is nothing to press", async () => {
  const page = await open({ plan: undefined, stage: "interview" }, { stage: "planned" }, { repo: undefined });
  assert.equal(page.id("publish").visible, false);
  for (const [n, words] of [[2, /Approve the plan first/], [3, /Pick the repo first/]]) {
    await page.go(n);
    assert.match(page.text("publish-state"), words);
    assert.equal(page.id("publish-look").visible, false);
    assert.equal(page.id("publish-send").visible, false);
  }
  assert.equal(page.sent.length, 0);
});

test("the dry run lists epics, tickets and links", async () => {
  const page = await open({});
  await page.press("publish-look");
  assert.deepEqual(page.sent, [{ dry_run: true, plan_sha256: hashOf(newPlan()), repo: "octo/shop" }]);
  const text = page.text("publish-view");
  for (const part of ["Epics to create", "Care (care)", "Tickets to create", "Title send (send)", "Title store (store)", "Links to create",
    "Title send (send) belongs to the epic Care (care)", "Title send (send) waits for Title store (store)"]) assert.ok(text.includes(part), `${part} is missing in ${text}`);
  assert.match(page.text("publish-state"), /will be created in octo\/shop/);
  assert.equal(page.blocked(), false);
});

test("a public repo is named as readable by everybody before the button works", async () => {
  const page = await open({});
  page.public = true;
  assert.equal(page.blocked(), true);
  assert.equal(page.text("publish-public"), "");
  await page.press("publish-send");
  assert.match(page.text("publish-problem"), /Look first/);
  assert.equal(page.sent.length, 0, "the button had an effect");
  await page.press("publish-look");
  assert.match(page.text("publish-public"), /octo\/shop is public: everybody can read the text/);
  assert.equal(page.id("publish-public").visible, true);
  assert.equal(page.blocked(), false);
  assert.match(page.id("publish-send").getAttribute("aria-describedby"), /publish-public/);

  const other = await open({});
  await other.press("publish-look");
  assert.match(other.text("publish-public"), /is not public/);
});

test("another plan or repo needs another look", async () => {
  for (const change of [(s) => { s.repo = "octo/other"; }, (s) => { s.plan = { ...newPlan(), summary: "New" }; }, (s) => { s.stage = "planned"; }]) {
    const page = await open({}, {});
    await page.press("publish-look");
    assert.equal(page.blocked(), false);
    change(page.sessions[0]);
    await page.go(2);
    assert.equal(page.blocked(), true, "the look at another session counts");
    await page.go(1);
    assert.equal(page.blocked(), true);
    assert.equal(page.text("publish-view"), "");
    assert.equal(page.text("publish-public"), "");
  }

  // The plan changed elsewhere, and this page does not know it yet.
  const page = await open({});
  page.sessions[0].plan = { ...newPlan(), summary: "New" };
  await page.press("publish-look");
  assert.match(page.text("publish-problem"), /changed meanwhile/);
  assert.equal(page.blocked(), true);
  await page.press("publish-look");
  assert.equal(page.blocked(), false);
});

test("a double click publishes once", async () => {
  const page = await open({});
  await page.press("publish-look");
  const { promise, release } = until();
  page.gate = promise;
  page.id("publish-send").click();
  page.id("publish-send").click();
  await settle();
  page.id("publish-send").click();
  page.id("publish-look").click();
  await settle();
  assert.equal(page.sent.length, 2, "the look and one publishing");
  assert.equal(page.blocked(), true);
  release();
  await settle();
  await page.press("publish-send"); // a late click
  assert.equal(page.writes().length, 1);
  assert.equal(page.text("publish-working"), "The plan is published.");
});

test("progress shows while it works", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const page = await open({}, {});
  await page.press("publish-look");
  const { promise, release } = until();
  page.gate = promise;
  await page.press("publish-send");
  assert.match(page.text("publish-working"), /0 of 3 issues are there/);
  assert.equal(page.id("publish-working").getAttribute("role"), "status");
  page.create(page.sessions[0], "care");
  page.create(page.sessions[0], "store");
  page.id("rename-name").value = "Typing";
  t.mock.timers.tick(2000);
  await settle();
  assert.match(page.text("publish-working"), /2 of 3 issues are there/);
  assert.deepEqual(page.links("publish-view"), ["https://github.com/octo/shop/issues/11", "https://github.com/octo/shop/issues/12"]);
  assert.equal(page.id("rename-name").value, "Typing");

  await page.go(2); // the other session shows nothing of it
  t.mock.timers.tick(2000);
  await settle();
  assert.equal(page.text("session-title"), "Idea 2");
  assert.equal(page.text("publish-working"), "");
  await page.go(1);
  assert.match(page.text("publish-working"), /2 of 3/);
  release();
  await settle();
  assert.match(page.text("publish-state"), /is published in octo\/shop/);
});

test("Go on continues after a break", async () => {
  const page = await open({});
  await page.press("publish-look");
  page.stopAt = 1;
  await page.press("publish-send");
  assert.match(page.text("publish-problem"), /GitHub has a problem/);
  assert.match(page.text("publish-state"), /1 of 3 issues are in octo\/shop/);
  assert.equal(page.text("publish-send"), "Go on");
  assert.equal(page.blocked(), false);
  page.stopAt = 2;
  await page.press("publish-send");
  assert.equal(page.writes().length, 2);

  // After a reload nothing was looked at yet, so the first press only looks.
  const again = await open(page.sessions[0]);
  assert.equal(again.text("publish-send"), "Go on");
  await again.press("publish-send");
  assert.deepEqual(again.sent.map((body) => body.dry_run), [true]);
  assert.match(again.text("publish-view"), /Title send/);
  assert.doesNotMatch(again.text("publish-view"), /Epics to create/);
  await again.press("publish-send");
  assert.equal(again.writes().length, 1);
  assert.equal(again.sessions[0].stage, "published");
  assert.equal(again.text("publish-problem"), "");
});

test("each published ticket links to its issue", async () => {
  const page = await open({});
  assert.deepEqual(page.links("plan-view"), []);
  await page.press("publish-look");
  await page.press("publish-send");
  const { issues } = page.sessions[0];
  assert.deepEqual(page.links("plan-view"), ["send", "store"].map((key) => `https://github.com/octo/shop/issues/${issues[key].number}`));
  assert.equal(page.links("publish-view").length, 3);
  assert.deepEqual((await open(page.sessions[0])).links("plan-view").length, 2, "after a reload");

  for (const bad of [undefined, { repo: "octo/shop", number: 0 }, { repo: "octo/..", number: 1 }, { repo: "a/b/../c", number: 1 }, { repo: "javascript:x", number: 1 }, { repo: "octo/shop", number: "1" }]) assert.equal(issueAddress(bad), "");
});

test("the page names the missing variable", async () => {
  const page = await open({});
  page.refuse = [503, { error: "Set IDEAMILL_GITHUB_TOKEN to a token." }];
  await page.press("publish-look");
  assert.match(page.text("publish-problem"), /IDEAMILL_GITHUB_TOKEN/);
  assert.equal(page.blocked(), true);
  page.refuse = null;
  await page.press("publish-look");
  assert.equal(page.text("publish-problem"), "");
});

test("what was left alone is named with the reason", () => {
  const item = (key) => ({ key, title: `Old ${key}`, number: 5, url: "" });
  const parts = partsOf({ ...empty, dry_run: false, edited: [item("send")], closed: [item("store")], missing: [item("care")], dropped: [item("gone")], not_linked: [{ from: "send", to: "store", reason: "refused" }] }, newPlan());
  assert.deepEqual(parts.map(({ items }) => items[0].text), ["Title send (send) waits for Title store (store): refused", "Title send (send)", "Title store (store)", "Care (care)", "Old gone (gone)"]);
});
