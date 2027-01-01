// Runs revisions.mjs with the places of index.html against a small document and a server written here: what the comparison
// says of the technical design.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startRevisions } from "./revisions.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const revision = (hash, hour) => ({ hash, time: `2026-01-01T${hour}:00:00Z`, score: 90, categories: [] });
const session = { id: "0123456789abcdef", reports: { aa: { time: "2026-01-01T10:00:00Z" }, bb: { time: "2026-01-01T11:00:00Z" } } };
const entry = (kind, more) => ({ kind, topic: "", text: "", why: "", alternatives: [], evidence: [], ...more });

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], attributes: new Map(), listeners: {}, hidden: false }); }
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

// compare opens the newer of two revisions and returns {under, titles}: what stands below a title, and all titles.
async function compare(t, design) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(revisions[a-z-]*)"/g)) ids.set(name, new Element(tag));
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: (id) => ids.get(id), createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  const difference = {
    before: 90, after: 90, change: 0, categories: [], findings: { gone: [], new: [], still: [] }, requirements: { added: [], changed: [], removed: [] }, design,
  };
  globalThis.fetch = async (url) => Response.json(url.includes("?") ? difference : { revisions: [revision("bb", 11), revision("aa", 10)] });
  startRevisions().show(session);
  await settle();
  ids.get("revisions-table").all("button")[0].listeners.click();
  await settle();
  const { nodes } = ids.get("revisions-view");
  assert.equal(ids.get("revisions-problem").textContent, "");
  return {
    titles: nodes.filter(({ tag }) => tag === "h5").map((node) => node.textContent),
    under(title) {
      const at = nodes.findIndex((node) => node.tag === "h5" && node.textContent.startsWith(title));
      assert.ok(at >= 0, `no title ${title}`);
      return nodes[at + 1];
    },
  };
}

test("a changed decision shows its old and its new text", async (t) => {
  const before = entry("decision", { text: "Store plants in a file", why: "It is small", alternatives: ["A database"] });
  const after = { ...before, text: "Store <b>plants</b> in SQLite", alternatives: ["A file", "A server"] };
  const page = await compare(t, { added: [], changed: [{ kind: "decision", parts: ["text", "alternatives"], before, after }], removed: [] });
  assert.deepEqual(page.under("Technical design: changed").all("p").map((line) => line.textContent), [
    "Decided before: Store plants in a file", "Decided now: Store <b>plants</b> in SQLite", "Not taken before: A database", "Not taken now: A file, A server",
  ]);
  assert.equal(page.under("Technical design: added").textContent, "None.");
  assert.equal(page.under("Technical design: removed").textContent, "None.");
});

test("parts that were added or taken out are named", async (t) => {
  const page = await compare(t, {
    added: [entry("part", { topic: "data_and_states", text: "Each plant has a state.", evidence: ["E1"] })],
    changed: [], removed: [entry("not_needed", { topic: "migration", why: "Nothing is stored yet." }), entry("decision", { text: "No cache", why: "It is fast." })],
  });
  assert.match(page.under("Technical design: added").textContent, /^Data and states.*Each plant has a state\..*E1/);
  assert.match(page.under("Technical design: removed").textContent, /Migration, which does not apply.*Nothing is stored yet\..*Decision: No cache.*It is fast\./);
});

test("two equal designs say no change", async (t) => {
  const page = await compare(t, { added: [], changed: [], removed: [] });
  assert.match(page.under("Technical design").textContent, /no change/);
});

test("an answer without the design is shown as before", async (t) => {
  const page = await compare(t, undefined);
  assert.ok(page.titles.some((title) => title.startsWith("Requirements removed")));
  assert.ok(!page.titles.some((title) => title.startsWith("Technical design")));
});
