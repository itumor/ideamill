// Shows when writespec.mjs offers "Improve the specification", with the controls of index.html, a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startWriteSpec } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const planOf = (summary) => ({ summary, tickets: [] });
const spec = { last: 1, requirements: [] };
const sessionOf = (summary, specs) => ({ id, plan: planOf(summary), specs, revisions: {} });

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), listeners: {}, hidden: false, textContent: "" }); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };

// open shows a session. The hash of a plan is "hash of" and its summary. page.readiness can be replaced.
async function open(t, session) {
  const page = { calls: [], ids: new Map(), session };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(writespec[a-z-]*)"/g)) page.ids.set(name, new Element(tag));
  page.button = page.ids.get("writespec-improve");
  page.problem = () => page.ids.get("writespec-problem").textContent;
  page.show = async (next) => {
    page.session = next;
    page.part.show(next);
    await settle();
  };
  page.readiness = async () => {
    const { plan } = page.session;
    return Response.json({ plan, plan_sha256: `hash of ${plan.summary}` });
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: (name) => page.ids.get(name) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url.slice(url.indexOf(id) + id.length)}`);
    return url.endsWith("/readiness") ? page.readiness() : Response.json(page.session);
  };
  page.part = startWriteSpec((next) => page.part.show(next));
  await page.show(session);
  return page;
}

test("the button is hidden when only an earlier plan has a specification", async (t) => {
  const page = await open(t, sessionOf("new", { "hash of old": spec }));
  assert.equal(page.button.hidden, true);
  await page.show(sessionOf("new", { "hash of old": spec, "hash of new": spec }));
  assert.equal(page.button.hidden, false, "the present plan has one now");
  assert.deepEqual(page.calls, ["GET /readiness"], "one question for one plan");
  await page.show(sessionOf("newer", { "hash of old": spec, "hash of new": spec }));
  assert.equal(page.button.hidden, true);
});

test("the button shows when the present plan has a specification", async (t) => {
  const page = await open(t, sessionOf("new", { "hash of new": spec }));
  assert.equal(page.button.hidden, false);
});

test("nothing is asked for a session without a plan, a specification or revisions", async (t) => {
  const page = await open(t, sessionOf("new", {}));
  assert.equal(page.button.hidden, true);
  await page.show({ ...sessionOf("new", { "hash of new": spec }), revisions: undefined });
  await page.show({ ...sessionOf("new", { "hash of new": spec }), plan: undefined });
  assert.deepEqual(page.calls, []);
});

test("a late answer about another plan does not count", async (t) => {
  const page = await open(t, sessionOf("first", { "hash of first": spec }));
  const late = [];
  page.readiness = () => new Promise((resolve) => { late.push(resolve); });
  const answer = (summary) => Response.json({ plan: planOf(summary), plan_sha256: `hash of ${summary}` });
  await page.show(sessionOf("second", { "hash of third": spec }));
  await page.show(sessionOf("third", { "hash of third": spec }));
  late[1](answer("third"));
  await settle();
  late[0](answer("second"));
  await settle();
  assert.equal(page.button.hidden, false);
});

test("without the hash the button stays, and a click says that the plan has no specification", async (t) => {
  const page = await open(t, sessionOf("old", { "hash of old": spec }));
  const works = page.readiness;
  page.readiness = async () => Response.json({ error: "Try again." }, { status: 500 });
  await page.show(sessionOf("new", { "hash of old": spec }));
  assert.equal(page.button.hidden, false);
  page.readiness = works;
  page.button.listeners.click();
  await settle();
  assert.match(page.problem(), /the present plan has none/);
  assert.equal(page.button.hidden, true);
  assert.ok(!page.calls.some((call) => call.startsWith("POST")));
});
