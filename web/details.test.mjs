// Runs details.mjs with the places of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { detailsOf, startDetails } from "./details.mjs";
import { partNames } from "./parts.mjs";
import { signatureOf } from "./quality.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const plain = "The page SHALL show a plant name with <b>signs</b> as plain text.";
const entry = { text: plain, statement: "S1", reason: "A name could break the page.", refused: false };
const requirement = (number, text, from = []) => ({ id: number, text, from, scenarios: [] });
const sessionWith = (details) => ({
  id, plan: { tickets: [] }, details, statements: { S1: { text: "A list of plants" }, S2: { text: "Old", gone: true } },
  specs: { h: { requirements: [requirement("R2", plain), requirement("R3", plain, [1]), requirement("R10", "Later")] } },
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
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(details(?:-[a-z]+)?)"/g)) ids.set(name, new Element(tag));
  const page = { calls: [], changed: [], at: (name) => ids.get(name) };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag), activeElement: null };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    return page.answer();
  };
  const part = startDetails((session) => {
    page.changed.push(session);
    part.show(session);
  });
  page.show = part.show;
  page.items = () => page.at("details-list").nodes;
  page.button = () => page.items()[0].nodes.find(({ tag }) => tag === "button");
  return page;
}

test("the page lists the requirement with the reason below the others", (t) => {
  assert.ok(html.indexOf('id="details"') > html.indexOf('id="requirements-view"'));
  assert.match(html, /<h3 id="details-title"[^>]*>Added by Ideamill</);
  assert.ok(partNames.includes("details"));
  const page = open(t);
  page.show(sessionWith({ R2: entry }));
  assert.equal(page.at("details").hidden, false);
  assert.equal(page.items().length, 1);
  const shown = page.items()[0].textContent;
  for (const words of ["R2", plain, entry.reason, "S1", "A list of plants"]) assert.ok(shown.includes(words), words);
  assert.equal(page.button().textContent, "Nobody needs this");
  assert.match(page.button().attributes["aria-label"], /^Nobody needs this.*R2/);
});

test("the button takes the entry away", async (t) => {
  const page = open(t);
  page.show(sessionWith({ R2: entry }));
  page.answer = () => Response.json(sessionWith({ R2: { ...entry, refused: true } }));
  page.button().listeners.click();
  await settle();
  assert.deepEqual(page.calls, [`DELETE api/sessions/${id}/details/R2`]);
  assert.equal(page.changed.length, 1);
  assert.equal(page.items().length, 0);
  assert.match(page.at("details-done").textContent, /R2 is a gap now/);
  assert.equal(page.at("details").hidden, false);
  assert.equal(document.activeElement, page.at("details-title"));
  page.show({ ...sessionWith({}), id: "fedcba9876543210" });
  assert.equal(page.at("details").hidden, true);
});

test("an error is shown and the entry stays", async (t) => {
  const page = open(t);
  page.show(sessionWith({ R2: entry }));
  page.answer = () => Response.json({ error: "Load the page again." }, { status: 404 });
  page.button().listeners.click();
  await settle();
  assert.equal(page.at("details-problem").textContent, "Load the page again.");
  assert.equal(page.items().length, 1);
});

test("a late answer does not touch another session", async (t) => {
  const page = open(t);
  page.show(sessionWith({ R2: entry }));
  page.answer = () => Response.json(sessionWith({}));
  page.button().listeners.click();
  page.show(null);
  await settle();
  assert.equal(page.changed.length, 0);
  assert.equal(page.at("details").hidden, true);
});

test("only entries that count are shown, by number", () => {
  const of = (details) => detailsOf(sessionWith(details)).map((one) => one.id);
  assert.deepEqual(of({ R10: { ...entry, text: "Later" }, R2: entry }), ["R2", "R10"]);
  assert.deepEqual(of({ R2: { ...entry, refused: true }, R3: entry, R10: entry, R11: entry }), []);
  assert.deepEqual(of({ R2: { ...entry, statement: "S2" } }), []);
  assert.deepEqual(of({ R2: { ...entry, statement: "S9" } }), []);
  assert.deepEqual(of({ R2: { ...entry, reason: " " } }), []);
  assert.deepEqual(of(undefined), []);
});

test("the score is asked for again when an entry goes away", () => {
  assert.notEqual(signatureOf(sessionWith({ R2: entry })), signatureOf(sessionWith({ R2: { ...entry, refused: true } })));
});
