// Runs revisions.mjs with the places of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { changeText, countText, partsText, startRevisions } from "./revisions.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}/revisions`;

const category = (name, points, counted = true) => ({ name, points, of: counted ? 20 : 0, counted });
const older = { hash: "aa", time: "2026-01-01T10:00:00Z", score: 84, categories: [category("intent", 12), category("repository", 0, false)] };
const newer = { hash: "bb", time: "2026-01-01T11:00:00Z", score: 96, categories: [category("intent", 20), category("repository", 0, false)] };
const finding = (wrong) => ({ category: "design", severity: "major", place: "R1", evidence: "e", wrong, write: "w", lost: 4 });
const requirement = (number, text) => ({ id: number, name: `Name of ${number}`, text });
const difference = {
  before: 84, after: 96, change: 12,
  categories: [{ name: "intent", before: older.categories[0], after: newer.categories[0], change: 8 }],
  findings: { gone: [finding("<b>Repaired.</b>")], new: [finding("Fresh.")], still: [finding("Stubborn.")] },
  requirements: { added: [], changed: [{ id: "R1", parts: ["text", "from"], before: requirement("R1", "Old words."), after: requirement("R1", "New words.") }], removed: [] },
};
const sessionWith = (...list) => ({ id, reports: Object.fromEntries(list.map(({ hash, time }) => [hash, { time }])) });
const two = sessionWith(older, newer);

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], attributes: new Map(), listeners: {}, hidden: false, className: "" }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  all(tag) { return this.nodes.filter((node) => node instanceof Element).flatMap((node) => [...(node.tag === tag ? [node] : []), ...node.all(tag)]); }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

function open(t) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(revisions[a-z-]*)"/g)) ids.set(name, new Element(tag));
  for (const name of ["revisions", "revisions-view"]) ids.get(name).hidden = true;
  const page = {
    calls: [],
    at: (name) => ids.get(name),
    answer: (url) => Response.json(url === api ? { revisions: [newer, older] } : difference),
    buttons: () => ids.get("revisions-table").all("button"),
    // under returns what stands below a title of the comparison.
    under(title) {
      const { nodes } = ids.get("revisions-view");
      const at = nodes.findIndex((node) => node.tag === "h5" && node.textContent.startsWith(title));
      assert.ok(at >= 0, `no title ${title}`);
      return nodes[at + 1].textContent;
    },
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    return page.answer(url);
  };
  const part = startRevisions();
  page.show = async (value) => {
    part.show(value);
    await settle();
  };
  page.press = async (button) => {
    button.listeners.click();
    await settle();
  };
  return page;
}

test("the page shows both scores and the findings that are gone", async (t) => {
  const page = open(t);
  await page.show(two);
  assert.equal(page.at("revisions").hidden, false);
  const [head, first, second, ...more] = page.at("revisions-table").all("tr");
  assert.equal(more.length, 0);
  assert.deepEqual(head.all("th").map((cell) => cell.textContent), ["Revision", "Score", "Intent", "Repository"]);
  assert.deepEqual(first.all("td").map((cell) => cell.textContent), ["96 of 100", "20 of 20", "not counted"]);
  assert.deepEqual(second.all("td").map((cell) => cell.textContent), ["84 of 100", "12 of 20", "not counted"]);

  const [button, ...others] = page.buttons();
  assert.equal(others.length, 0, "the oldest one has nothing before it");
  await page.press(button);
  assert.equal(page.calls.at(-1), `GET ${api}?a=aa&b=bb`);
  assert.equal(button.getAttribute("aria-expanded"), "true");
  assert.equal(page.at("revisions-view").hidden, false);
  assert.match(page.at("revisions-view").textContent, /From 84 to 96 of 100 points: 12 points gained/);
  assert.match(page.under("Points of each category"), /Intent: 12 of 20, then 20 of 20: 8 points gained/);
  assert.match(page.under("Findings that are gone"), /Major in Design, R1: <b>Repaired\.<\/b>/);
  assert.match(page.under("New findings"), /Fresh\./);
  assert.match(page.under("Findings that are still there"), /Stubborn\./);

  await page.press(button);
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(page.at("revisions-view").hidden, true);
});

test("a reworded requirement is listed as changed only", async (t) => {
  const page = open(t);
  await page.show(two);
  await page.press(page.buttons()[0]);
  assert.match(page.under("Requirements changed"), /R1.*different: text, statements.*Before: Old words\..*Now: New words\./);
  assert.equal(page.under("Requirements added"), "None.");
  assert.equal(page.under("Requirements removed"), "None.");
});

test("one revision says that there is nothing to compare", async (t) => {
  const page = open(t);
  page.answer = () => Response.json({ revisions: [older] });
  await page.show(sessionWith(older));
  assert.equal(page.at("revisions").hidden, false);
  assert.match(page.at("revisions-state").textContent, /only one revision.*nothing to compare/);
  assert.match(page.at("revisions-table").textContent, /84 of 100/);
  assert.equal(page.buttons().length, 0);
});

test("a session without reports looks as before and nothing is asked", async (t) => {
  const page = open(t);
  for (const other of [null, { id }, { id, reports: {}, revisions: { s: {} } }]) {
    await page.show(other);
    assert.equal(page.at("revisions").hidden, true);
  }
  assert.equal(page.calls.length, 0);
});

test("it asks again only after a new run, and closes what was open", async (t) => {
  const page = open(t);
  await page.show(two);
  await page.press(page.buttons()[0]);
  await page.show({ ...two, title: "Other" });
  assert.equal(page.calls.length, 2);
  assert.equal(page.at("revisions-view").hidden, false);
  await page.show(sessionWith(older, { ...newer, time: "2026-01-02T11:00:00Z" }));
  assert.equal(page.calls.length, 3);
  assert.equal(page.at("revisions-view").hidden, true);
});

test("a slow answer about another session is dropped", async (t) => {
  const page = open(t);
  await page.show(two);
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const good = page.answer;
  page.answer = async (url) => {
    await gate;
    return good(url);
  };
  await page.press(page.buttons()[0]);
  await page.show(null);
  release();
  await settle();
  assert.equal(page.at("revisions").hidden, true);
  assert.equal(page.at("revisions-view").hidden, true);
});

test("an error is shown, and the next try works", async (t) => {
  const page = open(t);
  const good = page.answer;
  const bad = () => Response.json({ error: "Try again." }, { status: 500 });
  page.answer = bad;
  await page.show(two);
  assert.equal(page.at("revisions").hidden, false);
  assert.equal(page.at("revisions-problem").textContent, "Try again.");
  page.answer = good;
  await page.show(two);
  assert.equal(page.at("revisions-problem").textContent, "");
  page.answer = bad;
  await page.press(page.buttons()[0]);
  assert.equal(page.at("revisions-problem").textContent, "Try again.");
  assert.equal(page.buttons()[0].getAttribute("aria-expanded"), "false");
  page.answer = good;
  await page.press(page.buttons()[0]);
  assert.equal(page.at("revisions-problem").textContent, "");
  assert.equal(page.at("revisions-view").hidden, false);
});

test("the sentences fit the numbers", () => {
  assert.equal(changeText(0), "no change");
  assert.equal(changeText(1), "1 point gained");
  assert.equal(changeText(-4), "4 points lost");
  assert.match(countText(3), /^3 revisions/);
  assert.equal(partsText(["name", "constructor"]), "name, constructor");
});
