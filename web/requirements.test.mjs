// Runs requirements.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { byEpic, corrected, goOn, losesPlace, startRequirements } from "./requirements.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const plan = {
  epics: [{ key: "water", title: "Water the plants" }, { key: "share", title: "Share the list" }],
  tickets: [{ key: "remind", epic: "water", title: "Remind a person" }],
};
const statements = { S1: { text: "No plant dies" }, S2: { text: "An old wish", gone: true } };
const dry = { ticket: "remind", text: "A dry plant shows a drop" };
const both = { ticket: "remind", text: "Two requirements carry this" };
const scenario = (number, of, more = {}) => ({ id: number, name: `Case ${number}`, given: [], when: ["a plant is dry"], then: ["a drop is there"], of, test: "", plain: false, ...more });
const requirement = (number, of, more = {}) => ({
  id: number, epic: "water", name: `Name ${number}`, kind: "functional", text: `It SHALL do ${number}.`, critical: false, from: [], scenarios: [scenario(`${number}.1`, of)], ...more,
});
const two = () => [requirement("R1", [dry, both], { critical: true, from: [1, 2, 9] }), requirement("R2", [both])];

class Element {
  constructor(page, tag) { Object.assign(this, { page, tag, id: "", attributes: new Map(), children: [], listeners: {}, hidden: false, textContent: "", value: "" }); }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() { this.page.focused = this.id; }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  get text() { return this.all().map((e) => e.textContent).join("\n"); }
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };

// open shows a session with these requirements. page.session is what the server has stored.
async function open(t, requirements, problems = []) {
  const page = { sent: [], focused: "", version: 1, problems };
  const fixed = [...html.matchAll(/<([a-z0-9]+) id="(requirements[a-z-]*)"/g)].map(([, tag, name]) => Object.assign(new Element(page, tag), { id: name }));
  page.all = () => [...new Set(fixed.flatMap((e) => e.all()))];
  page.at = (name) => page.all().find((e) => e.id === name) ?? null;
  page.session = { id, plan, statements, specs: requirements ? { h: { last: 9, requirements } } : {} };
  page.store = (spec) => {
    page.version++;
    page.session = { ...page.session, specs: { h: spec } };
  };
  page.report = () => ({ plan_sha256: "h", spec_sha256: `s${page.version}`, spec: page.session.specs.h, problems: page.problems });
  page.put = (body) => {
    page.store(body.spec);
    return Response.json(page.report());
  };
  page.click = async (name) => {
    page.at(name).focus();
    page.at(name).listeners.click();
    await settle();
  };
  page.type = (name, value) => {
    const area = page.at(name);
    area.value = value;
    area.listeners.input();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = {
    getElementById: page.at,
    createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.at(page.focused); },
  };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    if (method === "GET") return Response.json(url === `${api}/spec` ? page.report() : page.session);
    assert.equal(`${method} ${url}`, `PUT ${api}/spec`);
    page.sent.push(JSON.parse(body));
    return page.put(JSON.parse(body));
  };
  page.show = async (session) => {
    page.part.show(session);
    await settle();
  };
  page.part = startRequirements((session) => page.part.show(session));
  await page.show(page.session);
  return page;
}

// group returns the box of a requirement.
const group = (page, number) => page.all().find((e) => e.attributes.get("aria-labelledby") === `requirement-${number}-title`);

test("a changed step is saved", async (t) => {
  const page = await open(t, two());
  assert.equal(page.at("requirements").hidden, false);
  await page.click("requirements-save");
  assert.equal(page.sent.length, 0, "nothing changed");
  page.type("requirement-R1.1-then-0", "a  big\ndrop is there ");
  assert.equal(page.at("requirements-drop").hidden, false);
  await page.click("requirements-save");
  const [body] = page.sent;
  assert.equal(body.plan_sha256, "h");
  assert.equal(body.spec_sha256, "s1");
  assert.equal("taken_out" in body, false);
  assert.deepEqual(body.spec.requirements[0].scenarios[0].then, ["a big drop is there"]);
  assert.equal(body.spec.requirements[0].edited, true);
  assert.deepEqual(body.spec.requirements[1], two()[1], "the other one has no mark");
  assert.equal(page.at("requirements-working").textContent, "The requirements are saved.");
  assert.equal(page.at("requirements-drop").hidden, true);
  assert.match(group(page, "R1").text, /Corrected by a person/);
});

test("name and text are saved", async (t) => {
  const page = await open(t, two());
  page.type("requirement-R2-name", " ");
  await page.click("requirements-save");
  assert.equal(page.sent.length, 0);
  assert.match(page.at("requirements-problem").textContent, /R2 a name/);
  assert.equal(page.focused, "requirement-R2-name");
  page.type("requirement-R2-name", "Better");
  page.type("requirement-R2-text", "It MUST work.");
  await page.click("requirements-save");
  const [, second] = page.sent[0].spec.requirements;
  assert.deepEqual([second.name, second.text, second.edited], ["Better", "It MUST work.", true]);
});

test("taking out needs a reason and names the criteria", async (t) => {
  const page = await open(t, two());
  await page.click("requirement-R1-out");
  assert.equal(page.focused, "requirement-R1-reason");
  const lost = page.at("requirement-R1-criteria").text;
  assert.match(lost, /Remind a person: A dry plant shows a drop/);
  assert.doesNotMatch(lost, /Two requirements/, "R2 carries it too");

  await page.click("requirement-R1-sure");
  assert.match(page.at("requirement-R1-missing").textContent, /Give a reason/);
  assert.equal(page.focused, "requirement-R1-reason");
  await page.click("requirements-save");
  assert.equal(page.sent.length, 0);

  page.type("requirement-R1-reason", " Nobody needs it ");
  await page.click("requirement-R1-sure");
  assert.equal(page.focused, "requirement-R1-back");
  await page.click("requirement-R1-back");
  assert.equal(page.focused, "requirement-R1-out");
  assert.equal(page.at("requirements-drop").hidden, true, "nothing is changed any more");

  await page.click("requirement-R1-out");
  page.type("requirement-R1-reason", "Nobody needs it");
  await page.click("requirement-R1-sure");
  page.put = (body) => { // the server gives the criterion a plain scenario
    page.store({ last: 10, requirements: [...body.spec.requirements, requirement("R10", [dry])] });
    return Response.json(page.report());
  };
  await page.click("requirements-save");
  assert.deepEqual(page.sent[0].taken_out, { R1: "Nobody needs it" });
  assert.deepEqual(page.sent[0].spec.requirements, [two()[1]]);
  assert.equal(group(page, "R1"), undefined);
  assert.match(group(page, "R10").text, /A dry plant shows a drop/);
  assert.equal(page.at("requirements-drop").hidden, true);
});

test("HTML in a text is shown as text", async (t) => {
  const bad = "<img src=x onerror=alert(1)>";
  const page = await open(t, [requirement("R1", [{ ticket: "remind", text: bad }], {
    name: bad, text: bad, from: [1], scenarios: [scenario("R1.1", [{ ticket: "remind", text: bad }], { name: bad, then: [bad] })],
  })], [{ key: "R1", text: bad }]);
  await page.show({ ...page.session, statements: { S1: { text: bad } }, plan: { ...plan, epics: [{ key: "water", title: bad }] } });
  assert.equal(page.all().some(({ tag }) => tag === "img"), false);
  assert.equal(page.at("requirement-R1-name").value, bad);
  assert.equal(page.at("requirement-R1-text").value, bad);
  assert.equal(page.at("requirement-R1.1-then-0").value, bad);
  const texts = page.at("requirements-view").all().map((e) => e.textContent);
  for (const whole of [bad, `S1: ${bad}`, `Remind a person: ${bad}`, `Scenario R1.1: ${bad}`]) assert.ok(texts.includes(whole), whole);
  assert.doesNotMatch(readFileSync(new URL("requirements.mjs", import.meta.url), "utf8"), /innerHTML|outerHTML|insertAdjacentHTML/);
});

test("problems stand beside their requirement", async (t) => {
  const page = await open(t, two(), [
    { key: "R1", text: "neither SHALL nor MUST" }, { key: "R2.1", text: "the scenario has no when" },
    { key: "remind", text: "a criterion is missing" }, { key: "Design", text: "no reason" },
  ]);
  assert.match(group(page, "R1").text, /neither SHALL nor MUST/);
  assert.doesNotMatch(group(page, "R1").text, /no when/);
  assert.match(group(page, "R2").text, /the scenario has no when/);
  assert.deepEqual(page.at("requirements-problems").children.map((e) => e.textContent), ["remind: a criterion is missing"]);
});

test("a requirement shows its statements and criteria", async (t) => {
  const page = await open(t, two());
  const { text } = group(page, "R1");
  for (const words of ["S1: No plant dies", "S2: An old wish (no longer in the brief)", "S9: this statement does not exist",
    "Remind a person: A dry plant shows a drop", "Kind: functional. Critical.", "Scenario R1.1: Case R1.1"]) assert.ok(text.includes(words), words);
  assert.match(group(page, "R2").text, /Not critical/);
  assert.deepEqual(page.at("requirements-view").children.filter(({ tag }) => tag === "h4").map((e) => e.textContent), ["Water the plants", "Share the list"]);
});

test("steps can be added and taken out with the keyboard", async (t) => {
  const page = await open(t, two());
  await page.click("requirement-R1.1-given-add");
  assert.equal(page.focused, "requirement-R1.1-given-0", "the new step has the focus");
  page.type("requirement-R1.1-given-0", "it is summer");
  await page.click("requirement-R1.1-when-add"); // stays blank
  await page.click("requirement-R1.1-then-add");
  page.type("requirement-R1.1-then-1", "a message goes out");
  await page.click("requirement-R1.1-then-0-out");
  assert.equal(page.focused, "requirement-R1.1-then-0", "the next step has the focus");
  assert.equal(page.at("requirement-R1.1-then-0").value, "a message goes out");
  await page.click("requirement-R2.1-then-0-out");
  assert.equal(page.focused, "requirement-R2.1-then-add");

  const view = page.at("requirements-view").all();
  const buttons = view.filter(({ tag }) => tag === "button");
  assert.ok(buttons.every((e) => e.type === "button" && e.textContent));
  assert.equal(new Set(buttons.map((e) => e.textContent)).size, buttons.length, "each button has a name of its own");
  const labels = view.filter(({ tag }) => tag === "label");
  assert.deepEqual(labels.map((e) => e.htmlFor), view.filter(({ tag }) => tag === "textarea").map((e) => e.id));

  await page.click("requirements-save");
  const [first, second] = page.sent[0].spec.requirements.map(({ scenarios }) => scenarios[0]);
  assert.deepEqual([first.given, first.when, first.then], [["it is summer"], ["a plant is dry"], ["a message goes out"]]);
  assert.deepEqual(second.then, []);
});

test("edits stay when something else changes, and saving cannot replace what nobody saw", async (t) => {
  const page = await open(t, two());
  page.type("requirement-R1-text", "It SHALL be mine.");
  page.at("requirement-R1-text").focus();
  page.store({ last: 9, requirements: two(), design: { depth: "small" } });
  await page.show(page.session);
  assert.equal(page.at("requirement-R1-text").value, "It SHALL be mine.");
  assert.equal(page.focused, "requirement-R1-text");

  page.store({ last: 9, requirements: [two()[1]] });
  await page.show(page.session);
  assert.match(page.at("requirements-problem").textContent, /changed meanwhile/);
  page.put = () => Response.json({ error: "Look first." }, { status: 409 });
  await page.click("requirements-save");
  assert.equal(page.sent[0].spec_sha256, "s2");
  assert.deepEqual(page.sent[0].spec.design, { depth: "small" });
  assert.equal(page.at("requirements-problem").textContent, "Look first.");
  assert.equal(page.at("requirement-R1-text").value, "It SHALL be mine.");

  await page.click("requirements-drop");
  assert.equal(group(page, "R1"), undefined);
  assert.equal(page.at("requirement-R2-text").value, "It SHALL do R2.");
});

test("what is typed while saving stays", async (t) => {
  const page = await open(t, two());
  page.type("requirement-R1-text", "First");
  const { put } = page;
  page.put = (body) => {
    page.type("requirement-R1-text", "Second");
    return put(body);
  };
  await page.click("requirements-save");
  assert.equal(page.sent[0].spec.requirements[0].text, "First");
  assert.equal(page.at("requirement-R1-text").value, "Second");
  assert.equal(page.at("requirements-drop").hidden, false);
});

test("without a specification the page shows no requirements", async (t) => {
  const page = await open(t);
  assert.equal(page.at("requirements").hidden, true);
  await page.show(null);
  await page.show({ id });
  assert.equal(page.at("requirements").hidden, true);
});

test("old data without epics or statements is shown", async (t) => {
  const old = requirement("R1", [dry]);
  delete old.from;
  const page = await open(t, [old]);
  await page.show({ id, plan: {}, specs: page.session.specs });
  assert.match(page.at("requirements-view").text, /names no statement/);
  assert.deepEqual(byEpic({}, [old]).map(({ requirements }) => requirements.length), [1]);
});

test("a requirement of the repo with another name is renamed", () => {
  const stored = [requirement("R1", [dry], { change: "modified", spec: "plants" })];
  const [renamed] = corrected(stored, [{ ...stored[0], name: "New" }], {});
  assert.deepEqual([renamed.change, renamed.was, renamed.edited], ["renamed", "Name R1", true]);
  const [back] = corrected([renamed], [{ ...renamed, name: "Name R1" }], {});
  assert.equal(back.change, "modified");
  assert.equal("was" in back, false);
});

test("the criteria and the draft follow what is out", () => {
  assert.deepEqual(losesPlace("R1", two(), {}), [dry]);
  assert.deepEqual(losesPlace("R1", two(), { R2: "why" }), [dry, both]);
  const [first, second] = two();
  const saved = [{ ...first, edited: true }, requirement("R3", [dry])];
  assert.deepEqual(goOn(saved, [first, second], [first, second]), saved);
});
