// Runs norequirement.mjs with the places of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { decisionsOf, startNoRequirement } from "./norequirement.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const planta = "The family builds its own page instead of using <b>Planta</b>";
const entry = { text: planta, reason: "It is about the choice of a tool.", needed: false };
const sessionWith = (entries) => ({
  id, plan: { tickets: [] }, specs: { h: { requirements: [] } }, no_requirement: entries,
  statements: { S2: { text: planta }, S4: { text: "One person opens the page" }, S10: { text: "Later" } },
});

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], hidden: false, attributes: {}, listeners: {} }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  setAttribute(name, value) { this.attributes[name] = value; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() { document.activeElement = this; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open gives the module a page. The server answers with what page.answer returns.
function open(t) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(norequirement[a-z-]*)"/g)) ids.set(name, new Element(tag));
  const page = { calls: [], changed: [], at: (name) => ids.get(name) };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag), activeElement: null };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    return page.answer();
  };
  const part = startNoRequirement((session) => {
    page.changed.push(session);
    part.show(session);
  });
  page.show = part.show;
  page.items = () => page.at("norequirement-list").nodes;
  page.button = () => page.items()[0].nodes.find(({ tag }) => tag === "button");
  return page;
}

test("the page shows the decision and the reason", (t) => {
  assert.ok(html.indexOf('id="norequirement"') > html.indexOf('id="requirements-view"'));
  const page = open(t);
  page.show(sessionWith({ S2: entry }));
  assert.equal(page.at("norequirement").hidden, false);
  assert.equal(page.items().length, 1);
  const shown = page.items()[0].textContent;
  for (const words of ["S2", planta, entry.reason]) assert.ok(shown.includes(words), words);
  assert.equal(page.button().textContent, "It needs a requirement");
  assert.match(page.button().attributes["aria-label"], /^It needs a requirement.*S2/);
});

test("the button takes the entry away", async (t) => {
  const page = open(t);
  page.show(sessionWith({ S2: entry }));
  page.answer = () => Response.json(sessionWith({ S2: { ...entry, needed: true } }));
  page.button().listeners.click();
  await settle();
  assert.deepEqual(page.calls, [`DELETE api/sessions/${id}/no_requirement/S2`]);
  assert.equal(page.changed.length, 1);
  assert.equal(page.items().length, 0);
  assert.match(page.at("norequirement-done").textContent, /S2 needs a requirement now/);
  assert.equal(page.at("norequirement").hidden, false);
  assert.equal(document.activeElement, page.at("norequirement-title"));
  page.show({ ...sessionWith({}), id: "fedcba9876543210" });
  assert.equal(page.at("norequirement").hidden, true);
});

test("an error is shown and the entry stays", async (t) => {
  const page = open(t);
  page.show(sessionWith({ S2: entry }));
  page.answer = () => Response.json({ error: "Load the page again." }, { status: 404 });
  page.button().listeners.click();
  await settle();
  assert.equal(page.at("norequirement-problem").textContent, "Load the page again.");
  assert.equal(page.items().length, 1);
});

test("a late answer does not touch another session", async (t) => {
  const page = open(t);
  page.show(sessionWith({ S2: entry }));
  page.answer = () => Response.json(sessionWith({}));
  page.button().listeners.click();
  page.show(null);
  await settle();
  assert.equal(page.changed.length, 0);
  assert.equal(page.at("norequirement").hidden, true);
});

test("only entries that count are shown, by number", () => {
  const of = (entries, more = {}) => decisionsOf({ ...sessionWith(entries), ...more }).map((one) => one.id);
  const later = { text: "Later", reason: "It is a plan.", needed: false };
  assert.deepEqual(of({ S10: later, S2: entry }), ["S2", "S10"]);
  assert.deepEqual(of({ S2: { ...entry, needed: true }, S4: entry, S9: entry }), []);
  assert.deepEqual(of({ S2: entry }, { statements: { S2: { text: planta, gone: true } } }), []);
  assert.deepEqual(of(undefined), []);
});
