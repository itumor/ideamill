// Runs plan.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startPlan } from "./plan.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const plan = {
  summary: "Plants", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }],
  tickets: [{ key: "send", epic: "care", title: "Send", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: [], covers: [] }],
};

class Element {
  constructor(tag, page) { Object.assign(this, { tag, page, attributes: new Map(), children: [], listeners: {}, hidden: false, textContent: "" }); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  contains() { return false; }
  focus() {}
  addEventListener(type, listener) { this.listeners[type] = listener; }
  all() { return [this, ...this.children.flatMap((child) => child.all())]; }
  click() {
    if (this.tag === "a") this.page.saved.push({ name: this.getAttribute("download"), blob: this.page.blobs.get(this.getAttribute("href")) });
    else this.listeners.click();
  }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open shows a session with the plan. answer is what the server says to the download.
async function open(t, answer) {
  const page = { asked: [], saved: [], blobs: new Map(), ids: new Map(), timers: [] };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(plan-[a-z]+)"/g)) page.ids.set(name, new Element(tag, page));
  page.text = (name) => page.ids.get(name).textContent;
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch, setTimeout: globalThis.setTimeout, create: URL.createObjectURL, revoke: URL.revokeObjectURL };
  t.after(() => {
    const { create, revoke, ...globals } = old;
    Object.assign(globalThis, globals);
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke });
  });
  globalThis.document = { activeElement: null, getElementById: (name) => page.ids.get(name), createElement: (tag) => new Element(tag, page) };
  globalThis.location = { pathname: "/" };
  globalThis.setTimeout = (run) => page.timers.push(run);
  URL.createObjectURL = (blob) => {
    page.blobs.set("blob:1", blob);
    return "blob:1";
  };
  URL.revokeObjectURL = (address) => page.blobs.delete(address);
  globalThis.fetch = async (url, { method }) => {
    if (url.endsWith("/readiness")) return Response.json({ plan, plan_sha256: "h", approved: false, problems: [], scores: [{ key: "send", score: 90, result: "ready", problems: [] }], waves: [["send"]] });
    page.asked.push(`${method} ${url}`);
    return answer();
  };
  startPlan(() => {}).show({ id, plan, stage: "planned", approvals: {}, issues: {}, brief: {} });
  await settle();
  return page;
}

test("the button is in the plan section and has a name", () => {
  const section = html.slice(html.indexOf('<section id="plan"'), html.indexOf('<section id="publish"'));
  assert.match(section, /<button id="plan-openspec" type="button">[^<]*OpenSpec[^<]*<\/button>/);
});

test("a press saves the ZIP of the session", async (t) => {
  const page = await open(t, () => new Response("the bytes", { headers: { "Content-Type": "application/zip" } }));
  assert.equal(page.ids.get("plan-buttons").hidden, false);
  page.ids.get("plan-openspec").click();
  page.ids.get("plan-openspec").click(); // it runs already
  await settle();
  assert.deepEqual(page.asked, [`GET api/sessions/${id}/openspec.zip`]);
  assert.equal(page.saved.length, 1);
  assert.equal(page.saved[0].name, `ideamill-${id}.zip`);
  assert.equal(await page.saved[0].blob.text(), "the bytes");
  assert.match(page.text("plan-working"), /downloaded/);
  assert.equal(page.text("plan-problem"), "");
  for (const run of page.timers) run();
  assert.equal(page.blobs.size, 0); // the memory is free again
});

test("an error shows as a sentence and saves nothing", async (t) => {
  const page = await open(t, () => Response.json({ error: 'Word one criterion as "When X, Y".' }, { status: 422 }));
  page.ids.get("plan-openspec").click();
  await settle();
  assert.equal(page.text("plan-problem"), 'Word one criterion as "When X, Y".');
  assert.equal(page.text("plan-working"), "");
  assert.equal(page.saved.length, 0);
});

test("changes have to be saved first", async (t) => {
  const page = await open(t, () => assert.fail("the server was asked"));
  page.ids.get("plan-view").all().find((e) => e.getAttribute("aria-label") === "Add a ticket: Care").click();
  page.ids.get("plan-openspec").click();
  await settle();
  assert.match(page.text("plan-problem"), /Save your changes first/);
  assert.equal(page.saved.length, 0);
});
