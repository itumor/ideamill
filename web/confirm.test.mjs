// Confirming assumptions: "Confirm" and "Confirm all" in the brief, and the line before the specification is written. It runs
// interview.mjs and writespec.mjs with a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startInterview, unconfirmed } from "./interview.mjs";
import { statementsOf } from "./requirements.mjs";
import { startWriteSpec } from "./writespec.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const path = `api/sessions/${id}/assumptions/confirm`;

// A stand-in for each element. It knows only what these tests use.
class Element {
  constructor(page, tag) { Object.assign(this, { page, tagName: tag.toUpperCase(), nodes: [], listeners: {}, attributes: {}, dataset: {}, value: "", hidden: false }); }
  get children() { return this.nodes.filter((node) => node instanceof Element); }
  get lastElementChild() { return this.children.at(-1); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  contains(other) { return this.all().includes(other); }
  getAttribute(name) { return this.attributes[name] ?? null; }
  setAttribute(name, value) { this.attributes[name] = value; }
  removeAttribute(name) { delete this.attributes[name]; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() { this.page.focused = this; }
  scrollIntoView() {}
  all() { return [this, ...this.children.flatMap((child) => child.all())]; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open gives the modules a page. answer gets the address and the body of each call that is no GET.
function open(t, answer = () => assert.fail("no call was expected")) {
  const elements = new Map();
  const page = { focused: null };
  page.at = (name) => {
    if (!elements.has(name)) elements.set(name, new Element(page, "div"));
    return elements.get(name);
  };
  page.buttons = (name) => page.at("brief").all().filter((e) => e.tagName === "BUTTON" && e.textContent === name);
  const names = ["document", "window", "location", "fetch"];
  const old = names.map((name) => [name, globalThis[name]]);
  t.after(() => { for (const [name, value] of old) globalThis[name] = value; });
  globalThis.document = {
    getElementById: page.at, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused && [...elements.values()].some((e) => e.contains(page.focused)) ? page.focused : null; },
  };
  globalThis.window = new Element(page, "window");
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { body }) => answer(url, body && JSON.parse(body));
  return page;
}

const assumption = (number, text) => [number, { id: number, kind: "assumption", text, gone: false }];
const first = "needs: The list has pages";
const second = "Mails are sent at night";
const assuming = (more = {}) => ({
  id, messages: [{ role: "ideamill", text: "An old answer." }], questions: [], brief: { assumptions: [first, second] },
  statements: Object.fromEntries([["S1", { id: "S1", kind: "risk", text: second, gone: false }], assumption("S4", first), assumption("S5", second)]), ...more,
});
const decided = (session) => ({ ...session, messages: [...session.messages, { role: "person", text: "Yes" }], brief: { assumptions: [] } });

function interviewOf(page, session) {
  const interview = startInterview((next) => interview.show(next));
  interview.show(session);
  return interview;
}

test("Confirm all confirms every assumption with one call", async (t) => {
  const sent = [];
  const page = open(t, (...call) => {
    sent.push(call);
    return Response.json(decided(assuming()));
  });
  interviewOf(page, assuming());
  const [all] = page.buttons("Confirm all");
  all.focus();
  all.listeners.click();
  all.listeners.click(); // it is on its way already
  await settle();
  assert.deepEqual(sent, [[path, { statements: ["S4", "S5"] }]]);
  assert.equal(page.buttons("Confirm").length, 0);
  assert.match(page.at("news").textContent, /^2 assumptions/);
  assert.equal(page.focused, page.at("brief-title"), "the focus does not get lost with the button");
});

test("Confirm confirms one assumption without the interview", async (t) => {
  const sent = [];
  const page = open(t, (...call) => {
    sent.push(call);
    return Response.json(decided(assuming()));
  });
  interviewOf(page, assuming());
  page.buttons("Confirm")[1].listeners.click();
  await settle();
  assert.deepEqual(sent, [[path, { statements: ["S5"] }]]);
});

test("Confirm all is there only for more than one assumption", (t) => {
  const page = open(t);
  const interview = interviewOf(page, assuming({ brief: { assumptions: [first] } }));
  assert.equal(page.buttons("Confirm").length, 1);
  assert.equal(page.buttons("Confirm all").length, 0);
  interview.show(assuming());
  assert.equal(page.buttons("Confirm all").length, 1);
});

test("a refused confirmation says why and can be tried again", async (t) => {
  let free = false;
  let calls = 0;
  const page = open(t, () => {
    calls++;
    return free ? Response.json(decided(assuming())) : Response.json({ error: "Wait until the plan is made, then confirm this again." }, { status: 409 });
  });
  interviewOf(page, assuming());
  page.buttons("Confirm")[0].listeners.click();
  await settle();
  assert.match(page.at("failure").textContent, /^Wait until the plan is made/);
  assert.match(page.at("unsent").textContent, /What it needs: The list has pages/);
  assert.equal(page.buttons("Confirm").length, 2);
  free = true;
  page.at("try-again").listeners.click();
  await settle();
  assert.equal(calls, 2);
  assert.equal(page.at("failure").textContent, "");
  assert.equal(page.buttons("Confirm").length, 0);
});

test("the page says how many assumptions are not confirmed before the specification is written", (t) => {
  assert.ok(html.indexOf('id="writespec-open"') < html.indexOf('id="writespec-assumptions"'));
  assert.ok(html.indexOf('id="writespec-assumptions"') < html.indexOf('id="writespec-send"'));
  const page = open(t);
  const line = page.at("writespec-assumptions");
  const part = startWriteSpec(() => {}, []);
  const plan = { tickets: [] };
  part.show(assuming({ plan }));
  assert.equal(line.hidden, false);
  assert.match(line.textContent, /^2 assumptions are not confirmed\./);
  const link = line.lastElementChild;
  link.listeners.click({ preventDefault() {} });
  assert.equal(page.focused, page.at("brief-title"));

  part.show(assuming({ plan, title: "Other" }));
  assert.equal(line.lastElementChild, link, "the link stays while the line says the same");
  part.show(assuming({ plan, brief: { assumptions: [second] } }));
  assert.match(line.textContent, /^1 assumption is not confirmed\./);
  part.show(assuming({ plan, brief: { assumptions: [] } }));
  assert.equal(line.hidden, true);
  assert.equal(line.textContent, "");
});

test("an assumption that the code confirms is not counted", () => {
  assert.deepEqual(unconfirmed(assuming({ checks: { S4: { state: "confirmed" }, S5: { state: "unknown" } } })), [second]);
  assert.deepEqual(unconfirmed({}), []);
});

test("a requirement shows the decision that took the place of its assumption", () => {
  const statements = { S4: { text: "Pages", gone: true }, S7: { text: "Pages" }, S8: { text: "Old", gone: true } };
  assert.deepEqual(statementsOf({ from: [4, 7] }, statements, { S4: "S6", S6: "S7" }), ["S7: Pages"]);
  assert.deepEqual(statementsOf({ from: [8, 9] }, statements, {}), ["S8: Old (no longer in the brief)", "S9: this statement does not exist"]);
  assert.equal(statementsOf({ from: [1] }, statements, { S1: "S2", S2: "S1" }).length, 1, "a circle ends");
});
