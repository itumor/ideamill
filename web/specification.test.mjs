// Runs specification.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { requestOf, startSpecification } from "./specification.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const plan = { summary: "Plants", milestones: [], epics: [], tickets: [] };

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), children: [], listeners: {}, hidden: false, textContent: "" }); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  replaceChildren(...nodes) { this.children = nodes; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open shows a session. page.answer is what the server says to the button; page.session is what it has stored.
async function open(t, more = {}) {
  const page = { sent: [], gate: null, ids: new Map(), session: { id, plan, stage: "published", repo: "octo/shop", specifications: {}, ...more } };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(specification[a-z-]*)"/g)) page.ids.set(name, new Element(tag));
  page.at = (name) => page.ids.get(name);
  page.answer = () => {
    page.session = { ...page.session, specifications: { "octo/shop": { number: 9, commit: "c" } } };
    return Response.json({ number: 9, branch: `ideamill/${id}`, commit: "c", created: true, edited: false });
  };
  page.press = async () => {
    page.at("specification-send").listeners.click();
    await settle();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    if (url.endsWith("/readiness")) return Response.json({ plan: page.session.plan, plan_sha256: "h", problems: [], scores: [], waves: [] });
    if (method === "GET") return Response.json(page.session);
    page.sent.push([`${method} ${url}`, JSON.parse(body)]);
    if (page.gate) await page.gate;
    return page.answer();
  };
  page.part = startSpecification((session) => page.part.show(session));
  page.part.show(page.session);
  await settle();
  return page;
}

test("only a published plan shows the button", async (t) => {
  assert.match(html, /<button id="specification-send" type="button"[^>]*>[^<]*specification[^<]*<\/button>/);
  const page = await open(t, { stage: "approved" });
  assert.equal(page.at("specification").hidden, true);
  page.part.show({ ...page.session, stage: "published" });
  assert.equal(page.at("specification").hidden, false);
  assert.equal(page.at("specification-link").hidden, true);
  page.part.show(null);
  assert.equal(page.sent.length, 0);
});

test("a press sends the plan and the repo once and links the pull request", async (t) => {
  const page = await open(t);
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  await page.press();
  await page.press(); // it runs already
  assert.equal(page.at("specification-send").getAttribute("aria-disabled"), "true");
  assert.match(page.at("specification-working").textContent, /writing the files/);
  release();
  await settle();
  assert.deepEqual(page.sent, [[`POST api/sessions/${id}/specification`, { plan_sha256: "h", repo: "octo/shop" }]]);
  assert.equal(page.at("specification-send").getAttribute("aria-disabled"), null);
  assert.match(page.at("specification-working").textContent, /#9 was opened/);
  const [link] = page.at("specification-link").children;
  assert.equal(page.at("specification-link").hidden, false);
  assert.equal(link.getAttribute("href"), "https://github.com/octo/shop/pull/9");

  page.answer = () => Response.json({ number: 9, created: false, edited: true });
  await page.press();
  assert.match(page.at("specification-working").textContent, /#9 was updated.*stay as a person changed them/);
  assert.equal(page.at("specification-link").children[0], link, "the link keeps the focus");
});

test("an error is shown and the next press goes on", async (t) => {
  const page = await open(t);
  const good = page.answer;
  page.answer = () => Response.json({ error: "Try again: GitHub has a problem." }, { status: 502 });
  await page.press();
  assert.equal(page.at("specification-problem").textContent, "Try again: GitHub has a problem.");
  page.answer = good;
  await page.press();
  assert.equal(page.at("specification-problem").textContent, "");
  assert.equal(page.at("specification-link").hidden, false);
});

test("a plan that was changed meanwhile is not sent", async (t) => {
  const page = await open(t);
  page.session = { ...page.session, plan: { ...plan, summary: "Other" } };
  await page.press();
  assert.equal(page.sent.length, 0);
  assert.match(page.at("specification-problem").textContent, /changed meanwhile/);
});

test("only a stored number of the present repo becomes a link", () => {
  const specifications = { "octo/shop": { number: 9 } };
  assert.equal(requestOf({ repo: "Octo/Shop", specifications }).address, "https://github.com/Octo/Shop/pull/9");
  for (const session of [null, {}, { repo: "octo/other", specifications }, { repo: "octo/shop" }, { repo: "octo/shop", specifications: { "octo/shop": { number: 0 } } }]) {
    assert.equal(requestOf(session), null);
  }
});
