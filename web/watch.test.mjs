// Runs watch.mjs with the elements of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { foundText, settingsOf, startWatch, statusOf, summaryOf } from "./watch.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");

class Element {
  constructor(tag, attributes = "") {
    Object.assign(this, { tag, nodes: [], attributes: new Map(), listeners: {}, hidden: / hidden/.test(attributes), value: "", checked: false });
    for (const [, name, value] of attributes.matchAll(/([a-z-]+)="([^"]*)"/g)) this.attributes.set(name, value);
  }
  get children() { return this.nodes.filter((n) => n instanceof Element); }
  get textContent() { return this.nodes.map((n) => n.textContent ?? n).join(""); }
  set textContent(text) { this.nodes = text === "" ? [] : [String(text)]; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) { for (const listener of this.listeners[type] ?? []) listener({ type, preventDefault() {} }); }
}

const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(setImmediate); };

const later = "2999-01-01T00:00:00Z";
const repoOf = (repo, more = {}) => ({ repo, on: false, every: "day", calls: 10, open: 5, publish: false, used: 0, ...more });
const look = (more = {}) => ({ repo: "ann/plants", started: "2026-01-01T09:00:00Z", calls: 1, result: "done", found: [], ...more });

// open starts the part with this state on the server.
async function open(state) {
  const page = { state, calls: [], error: null, found: 0, hold: null };
  const elements = new Map();
  for (const [, tag, attributes] of html.matchAll(/<([a-z][a-z0-9]*)([^>]*)>/g)) {
    const id = / id="([^"]*)"/.exec(attributes)?.[1];
    if (id) elements.set(id, new Element(tag, attributes));
  }
  page.id = (id) => elements.get(id);
  page.id("backlog").hidden = false;
  globalThis.document = { getElementById: (id) => elements.get(id) ?? null, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    const sent = body && JSON.parse(body);
    page.calls.push([`${method} ${url}`, sent]);
    if (method === "PUT" && page.hold) await page.hold;
    if (page.error) return Response.json({ error: page.error }, { status: 500 });
    if (method === "PUT") Object.assign(page.state.repos.find(({ repo }) => repo === sent.repo), sent, { next: later });
    if (method === "POST") for (const repo of page.state.repos) Object.assign(repo, { on: false, publish: false });
    return Response.json(page.state);
  };
  page.watch = startWatch(() => { page.found++; });
  await page.watch.open();
  return page;
}

test("the lines say what happens, what it cost and what was found", () => {
  assert.equal(statusOf(repoOf("ann/plants")), "ann/plants: off");
  const on = statusOf(repoOf("ann/plants", { on: true, next: later, used: 3, publish: true }));
  assert.match(on, /every day · the next look is on .* · 3 of 10 calls to the model today · at most 5 open proposals · publishing by itself is on/);
  assert.match(statusOf(repoOf("a/b", { on: true, next: "2026-01-01T00:00:00Z" })), /is due now/);
  assert.match(summaryOf(look()), /ann\/plants · Done · 1 call to the model · nothing new/);
  assert.match(summaryOf(look({ calls: 4, result: "stopped", found: [{}, {}] })), /Stopped by you · 4 calls to the model · 2 proposals/);
  assert.equal(foundText({ title: "A" }), "A");
  assert.equal(foundText({ title: "A", outcome: "published" }), "A: published by itself");
  assert.equal(foundText({ title: "A", outcome: "left", why: "Its plan has errors." }), "A: left for you. Its plan has errors.");
});

test("settingsOf refuses what is no whole number within the limits", () => {
  const form = { repo: "a/b", on: true, every: "week", calls: "10", open: " 5 ", publish: false };
  assert.deepEqual(settingsOf(form), { ...form, calls: 10, open: 5 });
  for (const bad of ["", "0", "-1", "1.5", "1e3", "201"]) assert.match(settingsOf({ ...form, calls: bad }), /calls/);
  assert.match(settingsOf({ ...form, open: "51" }), /proposals/);
});

test("everything is off at first, and saving sends one repo", async () => {
  const page = await open({ working: false, repos: [repoOf("ann/plants"), repoOf("ann/shop", { calls: 7 })], log: [] });
  assert.equal(page.id("watch-form").hidden, false);
  assert.equal(page.id("watch-on").checked, false);
  assert.equal(page.id("watch-publish").checked, false);
  assert.equal(page.id("watch-log-none").hidden, false);

  page.id("watch-repo").value = "ann/shop";
  page.id("watch-repo").fire("change");
  assert.equal(page.id("watch-calls").value, "7");
  page.id("watch-on").checked = true;
  page.id("watch-on").fire("change");
  await page.watch.open(); // a new reading keeps what is typed
  assert.equal(page.id("watch-on").checked, true);
  page.id("watch-form").fire("submit");
  page.id("watch-form").fire("submit"); // a double click
  await settle();
  const saved = page.calls.filter(([call]) => call === "PUT api/watch");
  assert.deepEqual(saved.map(([, sent]) => sent), [{ repo: "ann/shop", on: true, every: "day", calls: 7, open: 5, publish: false }]);
  assert.match(page.id("watch-news").textContent, /saved/);
  assert.match(page.id("watch-repos").textContent, /ann\/shop: every day/);
});

test("one button stops everything, also a save that is on its way", async () => {
  const page = await open({ working: false, repos: [repoOf("ann/plants", { on: true, publish: true, next: later })], log: [] });
  assert.equal(page.id("watch-on").checked, true);
  let release;
  page.hold = new Promise((resolve) => { release = resolve; });
  page.id("watch-form").fire("submit");
  page.id("watch-stop").fire("click");
  await settle();
  assert.equal(page.calls.at(-1)[0], "POST api/watch/stop");
  release(); // the save arrives after the stop
  await settle();
  assert.equal(page.calls.at(-1)[0], "POST api/watch/stop");
  assert.equal(page.state.repos[0].on, false);
  assert.equal(page.id("watch-on").checked, false);
  assert.equal(page.id("watch-publish").checked, false);
  assert.match(page.id("watch-news").textContent, /Everything is stopped/);
});

test("the log shows each look as text and leads to the sessions", async () => {
  const found = [{ title: "<b>Send</b>", outcome: "published", session: "s-1" }, { title: "Later" }];
  const page = await open({ working: false, repos: [repoOf("ann/plants")], log: [look({ found }), look({ result: "failed", problem: "No model." })] });
  const items = page.id("watch-log").children;
  assert.equal(items.length, 2);
  assert.match(items[0].textContent, /2 proposals.*<b>Send<\/b>: published by itself.*Later/);
  assert.match(items[1].textContent, /Failed.*No model\./);
  const link = items[0].children[0].children[0].children[0];
  assert.equal(link.href, "#/s/s-1");
});

test("the end of a look brings the new proposals, and an error is told", async () => {
  const page = await open({ working: true, repos: [repoOf("ann/plants", { on: true, next: later })], log: [look({ result: "working" })] });
  assert.match(page.id("watch-log").textContent, /Looking now/);
  assert.equal(page.found, 0);
  page.state = { ...page.state, working: false, log: [look()] };
  await page.watch.open();
  assert.equal(page.found, 1);
  page.error = "Press the button again.";
  page.id("watch-stop").fire("click");
  await settle();
  assert.equal(page.id("watch-problem").textContent, "Press the button again.");
});

test("a look that began and ended between two readings brings the new proposals once", async () => {
  const before = look({ ended: "2026-01-01T09:01:00Z" });
  const page = await open({ working: false, repos: [repoOf("ann/plants", { on: true, next: later })], log: [before] });
  await page.watch.open();
  assert.equal(page.found, 0);
  page.state = { ...page.state, log: [look({ started: "2026-01-02T09:00:00Z", ended: "2026-01-02T09:00:01Z" }), before] };
  await page.watch.open();
  await page.watch.open();
  assert.equal(page.found, 1);
});
