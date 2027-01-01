// What the page says about a repo that Ideamill has just created: the server does not count it, and the reason is not
// that there is none.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { categoryText, startQuality } from "./quality.mjs";

const repository = { name: "repository", points: 0, of: 0, counted: false };

test("the reason names the new repo", () => {
  const text = categoryText(repository, "octo/shop");
  assert.match(text, /^Repository: not counted, because Ideamill has just created the repo octo\/shop$/);
  assert.match(categoryText(repository), /because the idea has no repo$/);
  assert.match(categoryText(repository, ""), /because the idea has no repo$/);
  assert.equal(categoryText({ ...repository, points: 6, of: 10, counted: true }, "octo/shop"), "Repository: 6 of 10");
});

test("the page gives the reason for the open session", async (t) => {
  const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
  const element = () => ({
    nodes: [], hidden: false, textContent: "", append(...nodes) { this.nodes.push(...nodes); }, replaceChildren(...nodes) { this.nodes = nodes; },
    setAttribute() {}, removeAttribute() {},
  });
  const ids = new Map([...html.matchAll(/ id="(quality[a-z-]*)"/g)].map(([, name]) => [name, element()]));
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: (id) => ids.get(id), createElement: element };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async () => Response.json({ score: 93, threshold: 90, failed: [], findings: [], checks: [], categories: [repository] });
  const part = startQuality();
  const session = { id: "0123456789abcdef", stage: "approved", plan: { tickets: [] }, specs: { h: {} } };
  const shown = async (value) => {
    part.show(value);
    for (let i = 0; i < 20; i++) await new Promise(setImmediate);
    return ids.get("quality-categories").nodes.map((node) => node.textContent).join();
  };
  assert.match(await shown(session), /the idea has no repo/);
  assert.match(await shown({ ...session, repo: "octo/shop" }), /just created the repo octo\/shop/);
});
