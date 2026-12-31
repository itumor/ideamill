// One approval covers the plan and its requirements: the page sends the hashes of both.
import { test } from "node:test";
import assert from "node:assert/strict";
import { startPlan } from "./plan.mjs";
import { approvePlan } from "./sessions.mjs";

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// element knows only what plan.mjs does with an element of the page.
function element() {
  const listeners = {};
  return {
    value: "", textContent: "", hidden: false, children: [], listeners,
    setAttribute() {}, removeAttribute() {}, getAttribute: () => null, focus() {}, contains: () => false,
    append(...nodes) { this.children.push(...nodes); },
    replaceChildren(...nodes) { this.children = nodes; },
    addEventListener(type, listener) { listeners[type] = listener; },
  };
}

// open shows a session whose readiness has the hash spec, if there is one, and remembers each call.
async function open(spec) {
  const ids = new Map();
  const plan = { summary: "", milestones: [], epics: [], tickets: [] };
  const page = { calls: [], spec, session: { id: "0123456789abcdef", stage: "planned", plan, approvals: {}, issues: {}, brief: { in_scope: [] }, specs: {} } };
  globalThis.document = {
    activeElement: null,
    createElement: element,
    getElementById(id) {
      if (!ids.has(id)) ids.set(id, element());
      return ids.get(id);
    },
  };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    page.calls.push([method, url.split("/").at(-1), body && JSON.parse(body)]);
    const report = { plan, plan_sha256: "p1", approved: false, problems: [], scores: [], waves: [] };
    if (page.spec) report.spec_sha256 = page.spec;
    return { ok: true, status: 200, json: async () => (url.endsWith("/readiness") ? report : page.session) };
  };
  const view = startPlan((session) => view.show(session));
  page.show = async (more) => {
    page.session = { ...page.session, ...more };
    view.show(page.session);
    await settle();
  };
  page.approve = async () => {
    ids.get("plan-approve").listeners.click();
    await settle();
    return page.calls.filter(([, what]) => what === "approve").at(-1)[2];
  };
  page.asked = () => page.calls.filter(([, what]) => what === "readiness").length;
  await page.show({});
  return page;
}

test("without a specification the approval has only the hash of the plan", async () => {
  const page = await open();
  assert.deepEqual(await page.approve(), { plan_sha256: "p1" });
  await approvePlan("0123456789abcdef", "p2");
  assert.deepEqual(page.calls.at(-1)[2], { plan_sha256: "p2" });
});

test("with a specification the approval has its hash too", async () => {
  const page = await open("s1");
  assert.deepEqual(await page.approve(), { plan_sha256: "p1", spec_sha256: "s1" });
});

test("a changed specification makes the page ask again", async () => {
  const page = await open("s1");
  const before = page.asked();
  await page.show({});
  assert.equal(page.asked(), before, "nothing changed");
  page.spec = "s2";
  await page.show({ specs: { p1: { last: 1, requirements: [] } } });
  assert.equal(page.asked(), before + 1);
  assert.deepEqual(await page.approve(), { plan_sha256: "p1", spec_sha256: "s2" });
});
