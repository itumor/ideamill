// Runs the part of the page that publishes against a small document and a server written here.
// They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { doublesOf, leftOutOf } from "./doubles.mjs";
import { partsOf, progressOf, startPublish } from "./publish.mjs";

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), childNodes: [], parent: null, listeners: [], dataset: {}, hidden: false }); }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(String(text)); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) {
    for (const node of nodes) if (node instanceof Element) node.parent = this;
    this.childNodes.push(...nodes);
  }
  replaceChildren(...nodes) {
    if (this.contains(document.activeElement)) document.activeElement = null; // as in a browser
    this.childNodes = [];
    this.append(...nodes);
  }
  contains(other) {
    for (let e = other; e; e = e.parent) if (e === this) return true;
    return false;
  }
  all() { return [this, ...this.childNodes.filter((n) => n instanceof Element).flatMap((n) => n.all())]; }
  focus() { document.activeElement = this; }
  addEventListener(type, listener) { if (type === "click") this.listeners.push(listener); }
  click() { for (const listener of this.listeners) listener({ target: this }); }
}

const ticket = (key, after = []) => ({ key, epic: "care", title: `Title ${key}`, goal: "", after });
const newPlan = () => ({ summary: "", milestones: [], epics: [{ key: "care", title: "Care" }], tickets: [ticket("send", ["store"]), ticket("store")] });
const empty = { labels: [], created: [], updated: [], edited: [], closed: [], missing: [], dropped: [], sub_issues: [], blocked_by: [], not_linked: [], doubles: [] };
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open shows a session whose ticket store looks like #12. A session of before stands for a reload.
async function open(before = {}) {
  const session = { id: "0000000000000001", stage: "approved", repo: "octo/shop", plan: newPlan(), issues: {}, ...before };
  const ids = new Map();
  const page = { session, sent: [], puts: [], refuse: null, stopAt: Infinity };
  globalThis.document = {
    activeElement: null,
    createElement: (tag) => new Element(tag),
    getElementById: (id) => ids.get(id) ?? ids.set(id, new Element("div")).get(id),
  };
  globalThis.location = { pathname: "/" };
  const report = (dry) => {
    const choice = session.doubles?.store?.choice ?? "create";
    const created = ["care", "store", "send"].filter((key) => !session.issues[key] && !(key === "store" && choice === "leave"));
    return {
      ...empty, dry_run: dry, repo: session.repo, public: false, created: created.map((key) => ({ key, title: key, number: 0, url: "" })),
      blocked_by: created.includes("send") ? [{ from: "send", to: choice === "leave" ? "#12" : "store" }] : [],
      doubles: session.issues.store ? [] : [{ key: "store", number: 12, title: "Keep <b>them</b>", url: "javascript:x", choice }],
    };
  };
  const answer = (method, url, body) => {
    if (url.endsWith("/readiness")) return [200, { plan: session.plan, plan_sha256: "hash" }];
    if (method === "GET") return [200, session];
    if (page.refuse) return page.refuse;
    if (url.endsWith("/doubles")) {
      page.puts.push(body);
      session.doubles = { [body.key]: { repo: body.repo, number: body.number, ticket_sha256: "x", choice: body.choice } };
      return [200, session];
    }
    page.sent.push(body.dry_run);
    const result = report(body.dry_run);
    if (body.dry_run) return [200, result];
    for (const { key } of result.created) {
      if (Object.keys(session.issues).length >= page.stopAt) return [502, { error: "GitHub has a problem." }];
      session.issues[key] = { repo: session.repo, number: 20 + Object.keys(session.issues).length };
    }
    session.stage = "published";
    return [200, result];
  };
  globalThis.fetch = async (url, { method, body }) => {
    const [status, value] = answer(method, url, body && JSON.parse(body));
    const text = JSON.stringify(value);
    return { ok: status < 400, status, json: async () => JSON.parse(text) };
  };
  const publish = startPublish((next) => publish.show(next));
  publish.show(JSON.parse(JSON.stringify(session)));
  page.id = document.getElementById;
  page.text = (id) => page.id(id).textContent;
  page.button = (choice) => page.id("publish-view").all().find((e) => e.dataset.double === `store ${choice}`);
  page.pressed = () => ["create", "leave", "link"].filter((choice) => page.button(choice)?.getAttribute("aria-pressed") === "true").join();
  page.press = async (id) => { page.id(id).click(); await settle(); };
  page.choose = async (choice) => {
    page.button(choice).focus();
    page.button(choice).click();
    await settle();
  };
  await settle();
  return page;
}

test("the preview says what a ticket looks like, and creates it without a click", async () => {
  const page = await open();
  await page.press("publish-look");
  const view = page.text("publish-view");
  assert.ok(view.includes("Title store (store) looks like #12: Keep <b>them</b>"), view);
  const link = page.id("publish-view").all().find((e) => e.tag === "a");
  assert.equal(link.getAttribute("href"), "https://github.com/octo/shop/issues/12", "not the address of the answer");
  assert.equal(page.pressed(), "create");
  assert.match(view, /Tickets to create.*Title store \(store\)/);
  assert.deepEqual(page.puts, []);
  await page.press("publish-send");
  assert.deepEqual(page.puts, [], "a choice was stored without a click");
  assert.ok(page.session.issues.store, "the ticket was not created");
  assert.equal(page.button("leave"), undefined, "a choice after publishing");
});

test("a choice is stored, and the lists are read again", async () => {
  const page = await open();
  await page.press("publish-look");
  await page.choose("leave");
  assert.deepEqual(page.puts, [{ plan_sha256: "hash", repo: "octo/shop", key: "store", number: 12, choice: "leave" }]);
  assert.deepEqual(page.sent, [true, true]);
  assert.equal(page.pressed(), "leave");
  assert.equal(document.activeElement, page.button("leave"), "the focus is lost");
  let view = page.text("publish-view");
  assert.doesNotMatch(view.slice(view.indexOf("Tickets to create")), /Title store/);
  assert.match(view, /Title send \(send\) waits for #12/);
  await page.choose("leave"); // changes nothing
  assert.equal(page.puts.length, 1);
  await page.choose("link");
  assert.equal(page.pressed(), "link");
  view = page.text("publish-view");
  assert.match(view.slice(view.indexOf("Tickets to create")), /Title store/);
});

test("the choices have names and work as buttons", async () => {
  const page = await open();
  await page.press("publish-look");
  const all = page.id("publish-view").all();
  assert.equal(all.find((e) => e.getAttribute("role") === "group").getAttribute("aria-label"), "Title store (store) looks like #12");
  const buttons = all.filter((e) => e.tag === "button");
  assert.equal(buttons.length, 3);
  for (const button of buttons) {
    assert.ok(button.textContent);
    assert.equal(button.getAttribute("type"), "button");
  }
});

test("one choice at a time, and no publishing meanwhile", async () => {
  const page = await open();
  await page.press("publish-look");
  page.button("leave").click();
  assert.equal(page.button("link").getAttribute("aria-disabled"), "true");
  page.button("link").click();
  page.id("publish-send").click();
  await settle();
  assert.deepEqual(page.puts.map(({ choice }) => choice), ["leave"]);
  assert.deepEqual(page.sent, [true, true]);
  assert.equal(page.button("link").getAttribute("aria-disabled"), null);
});

test("after a choice that failed the person has to look again", async () => {
  const page = await open();
  await page.press("publish-look");
  page.refuse = [409, { error: "Look at the new plan first." }];
  await page.choose("leave");
  assert.match(page.text("publish-problem"), /Look at the new plan/);
  assert.equal(page.text("publish-view"), "");
  assert.equal(page.id("publish-send").getAttribute("aria-disabled"), "true");
  assert.equal(document.activeElement, page.id("publish-look"));
});

test("the progress does not wait for a ticket that was left out", async () => {
  const page = await open();
  await page.press("publish-look");
  await page.choose("leave");
  page.stopAt = 1;
  await page.press("publish-send");
  assert.match(page.text("publish-state"), /1 of 2 issues are in/);

  // After a reload the stored choice counts, also before the first look.
  const again = await open(page.session);
  assert.match(again.text("publish-state"), /1 of 2 issues are in/);
  await again.press("publish-send"); // Go on: looks
  assert.equal(again.pressed(), "leave");
  assert.match(again.text("publish-view"), /Title send \(send\) waits for #12/);
  await again.press("publish-send");
  assert.equal(again.session.stage, "published");
  assert.deepEqual(Object.keys(again.session.issues), ["care", "send"]);
  assert.match(again.text("publish-view"), /Left out, as you chose.*looks like #12/);
});

test("what is left out, in a report and in a session", () => {
  const stored = { doubles: { store: { choice: "leave" }, send: { choice: "link" } } };
  assert.deepEqual([...leftOutOf(stored)], ["store"]);
  assert.deepEqual([...leftOutOf(stored, { ...empty })], [], "the old issue is gone");
  assert.deepEqual([...leftOutOf({})], []);
  const issues = { care: { number: 1 }, store: { number: 2 } };
  assert.deepEqual(progressOf({ plan: newPlan(), issues: { care: { number: 1 } }, ...stored }), { done: 1, total: 2 });
  assert.deepEqual(progressOf({ plan: newPlan(), issues, ...stored }), { done: 2, total: 3 }, "it has an issue all the same");
  assert.deepEqual(doublesOf({ dry_run: true }, newPlan()), []);
  assert.deepEqual(partsOf({ ...empty, dry_run: true, doubles: [{ key: "store", number: 12, title: "Old", choice: "leave" }] }, newPlan()), []);
});
