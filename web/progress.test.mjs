// Runs progress.mjs with the places of index.html against a small document, a clock and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { newerOf, overviewOf, startProgress } from "./progress.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const five = 5 * 60 * 1000;
const first = "2026-01-02T03:04:05Z";
const later = "2026-01-02T03:09:05.5Z";

class Element {
  constructor(page, tag) { Object.assign(this, { page, tag, attributes: new Map(), nodes: [], hidden: false }); }
  get textContent() { return this.nodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.nodes = [text]; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  all() { return [this, ...this.nodes.filter((n) => n instanceof Element).flatMap((n) => n.all())]; }
  focus() { this.page.document.activeElement = this; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
const ticket = (key, epic) => ({ key, epic, title: `Title ${key}` });
const newPlan = () => ({
  milestones: [{ key: "m1", title: "First" }, { key: "m2", title: "Second" }],
  epics: [{ key: "care", title: "Care", milestone: "m1" }, { key: "shop", title: "Shop", milestone: "m1" }, { key: "later", title: "Later", milestone: "m2" }],
  tickets: [ticket("store", "care"), ticket("send", "care"), ticket("pay", "shop"), ticket("constructor", "later")],
});
const numbered = (...keys) => Object.fromEntries(keys.map((key, i) => [key, { repo: "octo/shop", number: 11 + i }]));
const newSession = (n, more = {}) => ({ id: `s${n}`, stage: "published", repo: "octo/shop", plan: newPlan(), issues: numbered("store", "send", "pay"), progress: {}, ...more });

// open starts the page part. page.answer is what the server says next.
function open(t) {
  t.mock.timers.enable({ apis: ["setInterval"] });
  const page = { calls: [], gate: null, ids: new Map() };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(progress[a-z-]*)"/g)) page.ids.set(name, new Element(page, tag));
  page.at = (name) => page.ids.get(name);
  page.text = (name) => page.at(name).textContent;
  page.links = () => page.at("progress-view").all().filter((e) => e.tag === "a");
  page.answer = () => Response.json({ progress: { store: { state: "merged", pull: 21, read: first } } });
  page.tick = async (ms) => {
    t.mock.timers.tick(ms);
    await settle();
  };
  page.document = { activeElement: null, getElementById: page.at, createElement: (tag) => new Element(page, tag) };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = page.document;
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    const { answer } = page;
    if (page.gate) await page.gate;
    return answer();
  };
  const part = startProgress();
  page.show = async (session) => {
    part.show(session);
    await settle();
  };
  return page;
}

const callOf = (n) => `POST api/sessions/s${n}/progress`;

test("the page asks when a session is opened and every 5 minutes while it is open", async (t) => {
  const page = open(t);
  await page.show(newSession(1));
  assert.deepEqual(page.calls, [callOf(1)]);
  await page.show(newSession(1, { title: "renamed" }));
  assert.equal(page.calls.length, 1, "drawing the same session again asks nobody");
  await page.tick(five - 1);
  assert.equal(page.calls.length, 1);
  await page.tick(1);
  await page.tick(five);
  assert.deepEqual(page.calls, [callOf(1), callOf(1), callOf(1)]);

  await page.show(newSession(2));
  await page.tick(five);
  assert.deepEqual(page.calls.slice(3), [callOf(2), callOf(2)], "the timer runs on for the old session");
  await page.show(null);
  await page.tick(3 * five);
  assert.equal(page.calls.length, 5, "no session is open");
});

test("a session without issues makes no call until it is published", async (t) => {
  const page = open(t);
  for (const more of [{ plan: undefined }, { issues: undefined }, { issues: {} }, { issues: { store: { repo: "octo/shop", number: 0 } } }]) {
    await page.show(newSession(1, more));
    assert.equal(page.at("progress").hidden, true);
  }
  await page.show(newSession(1, { stage: "approved", issues: numbered("store") })); // publishing runs
  assert.equal(page.calls.length, 0);
  await page.show(newSession(1));
  assert.deepEqual(page.calls, [callOf(1)]);
  assert.equal(page.at("progress").hidden, false);
});

test("a project on GitLab makes no call and shows no progress", async (t) => {
  const page = open(t);
  const repo = "gitlab.com/octo/shop";
  await page.show(newSession(1, { repo, issues: { store: { repo, number: 11 } } }));
  await page.tick(five);
  assert.equal(page.calls.length, 0);
  assert.equal(page.at("progress").hidden, true);
});

test("the last known state stays with its time when GitHub does not answer", async (t) => {
  const page = open(t);
  await page.show(newSession(1));
  const time = page.text("progress-read");
  assert.equal(time, new Date(first).toLocaleString());
  assert.equal(page.at("progress-time").hidden, false);
  assert.equal(page.text("progress-problem"), "");

  page.answer = () => Response.json({ error: "Try again: GitHub took too long." }, { status: 504 });
  await page.tick(five);
  assert.match(page.text("progress-problem"), /last known.*GitHub took too long/);
  assert.match(page.text("progress-view"), /Title store \(store\): merged/);
  assert.equal(page.text("progress-read"), time);
  assert.equal(page.at("progress-read").getAttribute("datetime"), first);

  page.answer = () => Response.json({ progress: { store: { state: "stuck", cause: "gone", read: later } } });
  await page.tick(five);
  assert.equal(page.text("progress-problem"), "");
  assert.match(page.text("progress-view"), /Title store \(store\): stuck: its issue is no longer in the repo/);
  assert.equal(page.text("progress-read"), new Date(later).toLocaleString());

  // What the server stored is there before GitHub answers, and also when it does not.
  page.answer = () => { throw new TypeError("Failed to fetch"); };
  await page.show(newSession(2, { progress: { send: { state: "review", pull: 22, read: first } } }));
  assert.match(page.text("progress-view"), /Title send \(send\): in review/);
  assert.equal(page.text("progress-read"), time);
});

test("an answer without progress changes nothing", async (t) => {
  const page = open(t);
  for (const answer of [{}, null, newSession(1, { progress: undefined })]) {
    page.answer = () => Response.json(answer);
    await page.show(null);
    await page.show(newSession(1, { progress: { store: { state: "building", read: first } } }));
    assert.match(page.text("progress-view"), /Title store \(store\): is being built/);
    assert.match(page.text("progress-view"), /Title send \(send\): not looked at yet/);
    assert.equal(page.text("progress-problem"), "");
  }
});

test("a slow answer does not show in another session", async (t) => {
  const page = open(t);
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  await page.show(newSession(1));
  await page.tick(five);
  assert.equal(page.calls.length, 1, "one call at a time");
  page.answer = () => Response.json({});
  await page.show(newSession(2));
  release();
  await settle();
  assert.doesNotMatch(page.text("progress-view"), /: merged/);
});

test("each epic and milestone shows its progress", async (t) => {
  const page = open(t);
  page.answer = () => Response.json({ progress: {
    store: { state: "merged", pull: 21, read: first }, send: { state: "waiting", read: first }, pay: { state: "merged", read: first }, care: { state: "stuck", cause: "closed", read: first },
  } });
  await page.show(newSession(1));
  const titles = page.at("progress-view").all().filter((e) => /^h[45]$/.test(e.tag)).map((e) => e.textContent);
  assert.deepEqual(titles, [
    "First (m1): 2 of 3 tickets merged", "Care (care): 1 of 2 tickets merged", "Shop (shop): 1 of 1 ticket merged",
    "Second (m2): 0 of 1 ticket merged", "Later (later): 0 of 1 ticket merged",
  ]);
  assert.match(page.text("progress-view"), /Title constructor \(constructor\): has no issue yet/);
});

test("nothing of a plan with errors is missing, and a ticket left for an old issue does not count", () => {
  const plan = { milestones: [], epics: [{ key: "care", title: "Care", milestone: "gone" }], tickets: [ticket("store", "care"), ticket("send", "gone"), ticket("old", "care")] };
  const [part, ...more] = overviewOf(newSession(1, { plan, doubles: { old: { choice: "leave" } } }), {});
  assert.equal(more.length, 0);
  assert.deepEqual(part.epics.map(({ title, total }) => [title, total]), [["Care (care)", 1], ["Without an epic", 1]]);
  assert.equal(part.total, 2);
});

test("a ticket links to its issue and shows the reason as text", async (t) => {
  const page = open(t);
  page.answer = () => Response.json({ progress: { store: { state: "stuck", cause: "refused", pull: 21, reason: "<img src=x> The tests fail", author: "mill[bot]", read: first } } });
  await page.show(newSession(1));
  assert.match(page.text("progress-view"), /stuck: its pull request was closed without a merge.*mill\[bot\]: <img src=x> The tests fail/);
  assert.deepEqual(page.links().slice(0, 2).map((e) => e.getAttribute("href")), ["https://github.com/octo/shop/issues/11", "https://github.com/octo/shop/pull/21"]);

  // Drawing again keeps the focus on the same link.
  page.links()[0].focus();
  page.answer = () => Response.json({ progress: { store: { state: "merged", pull: 21, read: later } } });
  await page.tick(five);
  assert.equal(page.document.activeElement, page.links()[0]);
});

test("an older look does not replace a newer one", () => {
  const [old, fresh] = [{ state: "waiting", read: first }, { state: "merged", read: later }];
  assert.equal(newerOf({ store: fresh }, { store: old }).store, fresh);
  assert.equal(newerOf({ store: old }, { store: fresh }).store, fresh);
  assert.deepEqual(newerOf({ store: old }, undefined), { store: old });
});
