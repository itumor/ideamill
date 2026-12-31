// Runs design.mjs and writespec.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startDesign } from "./design.mjs";
import { startWriteSpec, steps } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const plan = { summary: "Plants", milestones: [], epics: [], tickets: [] };
const code = { plan_sha256: "h", repo: "octo/shop", commit: "c0ffee1234", evidence: [{ id: "E1", file: "list.go", line: 7, quote: "type List", says: "There is a list" }] };
const design = {
  depth: "small",
  parts: [{ topic: "current_state", text: "A <b>list</b>", evidence: ["E1"] }, { topic: "proposed_architecture", text: "A timer", evidence: [] }],
  decisions: [{ what: "One file", why: "It is enough", alternatives: ["A database"], evidence: [] }],
  not_needed: [{ topic: "rollback", why: "Nothing is stored" }],
};
const requirements = [{ id: "R1", scenarios: [{ plain: false }] }];

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), children: [], listeners: {}, hidden: false, textContent: "", value: "" }); }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() {}
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  get text() { return this.all().map((e) => e.textContent).join("\n"); }
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };

// open shows a session whose specification is spec. page.session is what the server has stored.
async function open(t, spec, designCode = { h: code }) {
  const page = { sent: [], ids: new Map(), problems: [], version: 1 };
  page.session = { id, plan, repo: "", repos: {}, code: {}, specs: spec ? { h: spec } : {}, design_code: designCode };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="((?:design|writespec)[a-z-]*)"/g)) page.ids.set(name, new Element(tag));
  page.at = (name) => page.ids.get(name);
  page.report = () => ({ plan_sha256: "h", spec_sha256: `s${page.version}`, spec: page.session.specs.h, problems: page.problems });
  page.store = (next) => {
    page.version++;
    page.session = { ...page.session, specs: { h: next } };
  };
  page.answers = {
    [`POST ${api}/spec`]: () => {
      if (!page.session.specs.h) page.store({ last: 1, requirements });
      return Response.json(page.report());
    },
    [`POST ${api}/design`]: () => {
      page.store({ ...page.session.specs.h, design });
      page.session.design_code = { h: code };
      return Response.json(page.report());
    },
    [`PUT ${api}/spec`]: (body) => {
      page.store(body.spec);
      return Response.json(page.report());
    },
  };
  page.click = async (name) => {
    page.at(name).listeners.click();
    await settle();
  };
  page.areas = () => page.at("design-view").all().filter((e) => e.tag === "textarea");
  page.type = (from, to) => {
    const area = page.areas().find((e) => e.value === from);
    area.value = to;
    area.listeners.input();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    if (url === `${api}/readiness`) return Response.json({ plan, plan_sha256: "h" });
    if (method === "GET") return Response.json(url === `${api}/spec` ? page.report() : page.session);
    page.sent.push([`${method} ${url}`, JSON.parse(body)]);
    return page.answers[`${method} ${url}`](JSON.parse(body));
  };
  const show = (session) => {
    page.write.show(session);
    page.design.show(session);
  };
  page.write = startWriteSpec(show);
  page.design = startDesign(show);
  page.show = show;
  show(page.session);
  await settle();
  return page;
}

const calls = (page) => page.sent.map(([call]) => call);

test("the design step runs after the requirements", async (t) => {
  const names = steps.map(({ name }) => name);
  assert.ok(names.indexOf("technical design") > names.indexOf("requirements"));
  const page = await open(t);
  await page.click("writespec-send");
  assert.deepEqual(calls(page), [`POST ${api}/spec`, `POST ${api}/design`]);
  assert.deepEqual(page.sent[1][1], { plan_sha256: "h" });
  assert.match(page.at("writespec-working").textContent, /Technical design \(small\): 2 parts, 1 decisions/);
  assert.match(page.at("design-view").text, /Proposed architecture/);
});

test("a design that fits the plan is not written again", async (t) => {
  const page = await open(t, { last: 1, requirements, design });
  await page.click("writespec-send");
  assert.deepEqual(calls(page), [`POST ${api}/spec`]);

  page.problems = [{ key: "R1", text: "It is about a requirement" }];
  await page.click("writespec-send");
  assert.equal(calls(page).includes(`POST ${api}/design`), false);
  page.problems = [{ key: "Design", text: "the design says nothing about rollback" }];
  await page.click("writespec-send");
  assert.equal(calls(page).at(-1), `POST ${api}/design`);
});

test("a design of an older plan is written again", async (t) => {
  const page = await open(t, { last: 1, requirements, design }, { h: { ...code, plan_sha256: "old" } });
  assert.match(page.at("design-state").textContent, /The plan changed after this design was written/);
  await page.click("writespec-send");
  assert.equal(calls(page).at(-1), `POST ${api}/design`);
  assert.doesNotMatch(page.at("design-state").textContent, /The plan changed/);
});

test("the page says that the design step failed and there is no design", async (t) => {
  const page = await open(t);
  const failed = "Write the specification again: the model gave no usable design. The specification stays without a technical design.";
  page.answers[`POST ${api}/design`] = () => Response.json({ ...page.report(), failed });
  await page.click("writespec-send");
  assert.equal(page.at("writespec-problem").textContent, failed);
  assert.match(page.at("writespec-working").textContent, /Requirements in the specification: 1/);
  assert.equal(page.at("design").hidden, false);
  assert.match(page.at("design-state").textContent, /no technical design/);
  assert.equal(page.areas().length, 0);
  assert.equal(page.at("design-buttons").hidden, true);
});

test("the page shows the design and saves edited texts", async (t) => {
  const page = await open(t, { last: 1, requirements, design });
  assert.deepEqual(page.areas().map((e) => e.value), ["A <b>list</b>", "A timer", "One file", "It is enough", "A database", "Nothing is stored"]);
  const labels = page.at("design-view").all().filter((e) => e.tag === "label");
  assert.deepEqual(labels.map((e) => e.htmlFor), page.areas().map((e) => e.id), "each text has a name");
  assert.match(page.at("design-view").text, /E1: list\.go, line 7, commit c0ffee1: There is a list/);

  await page.click("design-save");
  assert.equal(page.sent.length, 0, "nothing changed");
  page.type("A timer", "A better timer");
  page.type("A database", "A database: too much\n\nA queue");
  assert.equal(page.at("design-drop").hidden, false);
  page.show({ ...page.session, title: "Renamed" }); // something else was drawn meanwhile
  await page.click("design-save");
  const [[call, body]] = page.sent;
  assert.equal(call, `PUT ${api}/spec`);
  assert.equal(body.plan_sha256, "h");
  assert.equal(body.spec_sha256, "s1");
  assert.equal(body.spec.design.parts[1].text, "A better timer");
  assert.deepEqual(body.spec.design.decisions[0].alternatives, ["A database: too much", "A queue"]);
  assert.deepEqual(body.spec.requirements, requirements);
  assert.equal(page.at("design-working").textContent, "The design is saved.");
  assert.equal(page.at("design-drop").hidden, true);
});

test("edits stay when saving fails or the saved design is another one", async (t) => {
  const page = await open(t, { last: 1, requirements, design });
  const refused = "Look at the new requirements first: they are not the ones that you sent.";
  page.type("A timer", "Mine");
  page.store({ last: 1, requirements, design: { ...design, not_needed: [] } });
  page.show(page.session);
  await settle();
  assert.match(page.at("design-problem").textContent, /changed meanwhile/);
  page.answers[`PUT ${api}/spec`] = () => Response.json({ error: refused }, { status: 409 });
  await page.click("design-save");
  assert.equal(page.sent[0][1].spec_sha256, "s1", "the hash is the one of the design that the person saw");
  assert.equal(page.at("design-problem").textContent, refused);
  assert.ok(page.areas().some((e) => e.value === "Mine"));

  await page.click("design-drop");
  assert.deepEqual(page.areas().map((e) => e.value).slice(0, 2), ["A <b>list</b>", "A timer"]);
  assert.equal(page.areas().length, 5);
});

test("the page names what is wrong with the design", async (t) => {
  const page = await open(t, { last: 1, requirements, design });
  page.problems = [{ key: "Design", text: "decision 1 has no reason" }, { key: "R1", text: "the requirement has no scenario" }];
  page.show({ ...page.session, design_code: {} });
  await settle();
  assert.deepEqual(page.at("design-problems").children.map((e) => e.textContent), ["decision 1 has no reason"]);
});

test("without a specification the page shows no design", async (t) => {
  const page = await open(t);
  assert.equal(page.at("design").hidden, true);
  page.show(null);
  assert.equal(page.sent.length, 0);
});
