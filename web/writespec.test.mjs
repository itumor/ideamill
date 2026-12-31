// Runs writespec.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startWriteSpec } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const plan = { summary: "Plants", milestones: [], epics: [], tickets: [] };
const scenario = (plain) => ({ plain });
const worded = { spec: { requirements: [{ scenarios: [scenario(false)] }, { scenarios: [scenario(false)] }] } };
const plain = { spec: { requirements: [{ scenarios: [scenario(true)] }, { scenarios: [scenario(true)] }] } };
const evidence = `POST api/sessions/${id}/evidence`;
const spec = `POST api/sessions/${id}/spec`;

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), listeners: {}, hidden: false, textContent: "" }); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
const refuse = (status, error) => Response.json({ error }, { status });

// open shows a session. page.answers has what the server says to a POST; list replaces the steps of the page.
async function open(t, { list, ...more } = {}) {
  const page = { sent: [], shown: [], ids: new Map(), session: { id, plan, repo: "octo/shop", repos: { "octo/shop": { names: ["a.go"] } }, code: {}, ...more } };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(writespec[a-z-]*)"/g)) page.ids.set(name, new Element(tag));
  page.at = (name) => page.ids.get(name);
  page.says = (name) => page.at(`writespec-${name}`).textContent;
  page.answers = { [evidence]: () => Response.json(page.session), [spec]: () => Response.json(worded) };
  page.press = async () => {
    page.at("writespec-send").listeners.click();
    await settle();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    if (url.endsWith("/readiness")) return Response.json({ plan: page.session.plan, plan_sha256: "h" });
    if (method === "GET") return Response.json(page.session);
    page.sent.push([`${method} ${url}`, JSON.parse(body)]);
    return page.answers[`${method} ${url}`]();
  };
  page.part = startWriteSpec((session) => {
    page.shown.push(session);
    page.part.show(session);
  }, list);
  page.part.show(page.session);
  return page;
}

test("the button stands below the plan and needs one", async (t) => {
  assert.match(html, /<button id="writespec-send" type="button"[^>]*>Write the specification<\/button>/);
  assert.ok(html.indexOf('id="plan"') < html.indexOf('id="writespec"'));
  const page = await open(t);
  assert.equal(page.at("writespec").hidden, false);
  page.part.show({ ...page.session, plan: undefined });
  assert.equal(page.at("writespec").hidden, true);
  page.part.show(null);
  assert.equal(page.sent.length, 0);
});

test("the button runs its steps one after the other and names the one that runs", async (t) => {
  const log = [];
  const gates = [];
  const step = (name, result) => ({
    name,
    async run(session, hash) {
      log.push(`${name} starts with ${session.id} and ${hash}`);
      await new Promise((resolve) => gates.push(resolve));
      log.push(`${name} ends`);
      return result;
    },
  });
  const page = await open(t, { list: [step("first", { problem: "It rains." }), step("second", { done: "All is dry." })] });
  await page.press();
  await page.press(); // it runs already
  assert.deepEqual(log, [`first starts with ${id} and h`]);
  assert.match(page.says("working"), /1 of 2.*first/);
  assert.equal(page.at("writespec-send").getAttribute("aria-disabled"), "true");
  gates[0]();
  await settle();
  assert.deepEqual(log.slice(1), ["first ends", `second starts with ${id} and h`]);
  assert.match(page.says("working"), /2 of 2.*second/);
  gates[1]();
  await settle();
  assert.equal(log.at(-1), "second ends");
  assert.equal(page.says("working"), "All is dry.");
  assert.equal(page.says("problem"), "It rains.");
  assert.equal(page.at("writespec-send").getAttribute("aria-disabled"), null);
  assert.equal(page.shown.length, 1);
});

test("an error ends the list and the button works again", async (t) => {
  let later = 0;
  const list = [{ name: "first", run: async () => { throw new Error("Look at the new plan first."); } }, { name: "second", run: async () => { later++; } }];
  const page = await open(t, { list });
  await page.press();
  assert.equal(page.says("problem"), "Look at the new plan first.");
  assert.equal(later, 0);
  assert.equal(page.at("writespec-send").getAttribute("aria-disabled"), null);
  list[0].run = async () => {};
  await page.press();
  assert.equal(page.says("problem"), "");
  assert.equal(later, 1);
});

test("the page reads the code first and then writes the requirements", async (t) => {
  const page = await open(t);
  await page.press();
  assert.deepEqual(page.sent, [[evidence, { repo: "octo/shop" }], [spec, { plan_sha256: "h" }]]);
  assert.match(page.says("working"), /specification: 2\./);
  assert.equal(page.says("problem"), "");
});

test("the requirements are written also when the code cannot be read", async (t) => {
  const page = await open(t);
  page.answers[evidence] = () => refuse(403, "Allow the model to have the code first.");
  await page.press();
  assert.equal(page.sent.at(-1)[0], spec);
  assert.match(page.says("problem"), /Allow the model.*without the code/);
  assert.match(page.says("working"), /specification: 2\./);
});

test("the code is not asked for when there is nothing to read or it was read", async (t) => {
  for (const more of [{ repo: "" }, { repo: "gitlab.com/octo/shop" }, { repos: {} }, { code: { "octo/shop": { commit: "c0ffee" } } }]) {
    const page = await open(t, more);
    await page.press();
    assert.deepEqual(page.sent.map(([call]) => call), [spec], JSON.stringify(more));
    assert.equal(page.says("problem"), "");
  }
});

test("the page says that a failed step left plain requirements", async (t) => {
  const page = await open(t);
  page.answers[spec] = () => Response.json({ ...plain, failed: "Write the specification again: the model failed. Plain requirements were stored." });
  await page.press();
  assert.match(page.says("problem"), /the model failed\. Plain requirements were stored/);
  assert.match(page.says("working"), /without the model: 2\./);
  assert.equal(page.shown.length, 1, "the session with the new requirements is shown");
});

test("a plan that was changed meanwhile is not sent", async (t) => {
  const page = await open(t);
  page.session = { ...page.session, plan: { ...plan, summary: "Other" } };
  await page.press();
  assert.equal(page.sent.length, 0);
  assert.match(page.says("problem"), /changed meanwhile/);
});

test("what was said about one plan is gone with the next one", async (t) => {
  const page = await open(t);
  await page.press();
  page.part.show({ ...page.session, plan: { ...plan, summary: "Other" } });
  assert.equal(page.says("working"), "");
});
