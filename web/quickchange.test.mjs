// Runs the chat "Quick start" of the real page after a message that changes its plan. The document, the clock and the server are
// written here and know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { changeLines, earlierLines } from "./quick.mjs";
import { issuesText } from "./roadmap.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, style: {}, value: "", className: "", scrollTop: 0, scrollHeight: 0, clientHeight: 0 });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  set innerHTML(_) { assert.fail("text must not become HTML"); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
  get href() { return this.getAttribute("href"); }
  set href(value) { this.setAttribute("href", value); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) {
    for (const node of nodes) {
      if (node instanceof Element) node.parent = this;
      this.childNodes.push(node);
    }
  }
  replaceChildren(...nodes) {
    for (const child of this.children) child.parent = null;
    this.childNodes = [];
    this.append(...nodes);
  }
  remove() {
    if (this.parent) this.parent.childNodes = this.parent.childNodes.filter((n) => n !== this);
    this.parent = null;
  }
  contains(other) {
    for (let e = other; e; e = e.parent) if (e === this) return true;
    return false;
  }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  get visible() {
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return this.page.root.contains(this);
  }
  focus() { if (this.visible) this.page.focused = this; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) {
    const event = { type, target: this, preventDefault() {} };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
  }
  click() {
    if (this.tag === "a" && !this.parent) { // a download
      this.page.saved.push(this.getAttribute("download"));
      return;
    }
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click");
    if (this.getAttribute("type") !== "submit") return;
    let form = this;
    while (form.tag !== "form") form = form.parent;
    form.fire("submit");
  }
}

function parse(page) {
  const root = new Element(page, "#document");
  let at = root;
  for (const [, close, tag, attributes, text] of html.matchAll(/<(\/?)([a-z][a-z0-9]*)([^>]*)>|([^<]+)/g)) {
    if (text !== undefined) {
      if (text.trim()) at.append(text.trim());
    } else if (close) at = at.parent;
    else {
      const element = new Element(page, tag);
      for (const [, name, value] of attributes.matchAll(/([a-z-]+)(?:="([^"]*)")?/g)) element.setAttribute(name, value ?? "");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  return root;
}

const at = "2027-01-01T00:00:00Z";
const id = "0123456789abcdef";
const ticket = (key, title, more = {}) => ({ key, epic: "remind", title, open: [], after: [], ...more });
const planOf = (...tickets) => ({ milestones: [{ key: "m1", title: "First use" }], epics: [{ key: "remind", title: "Remind", milestone: "m1" }], tickets });
const pays = "Who pays for the mails?";
const before = planOf(ticket("send", "Send mails", { open: [pays] }), ticket("store", "Store plants"), ticket("export", "Export as CSV"));
const after = planOf(ticket("send", "Send short mails"), ticket("store", "Store plants"), ticket("list", "Show a list"));
const step = (name, ended) => ({ name, began: at, ...(ended ? { ended: at } : {}), says: ended ? `${name} is done.` : "" });
const ready = { state: "ready", began: at, steps: [step("interview", true), step("plan", true)] };
const card = (more = {}) => ({
  repo: "octo/shop", stage: "planned", assumptions: ["One mail is enough Why: The team is small"], risks: [`Open point: ${pays}`],
  waves: [["store"], ["send", "export"]], results: { send: "review", store: "ready", export: "ready" }, issues: {}, doubles: {}, ...more,
});
const turn = (more = {}) => ({
  text: "Water the plants", state: "ready", plan: before, card: card(), instructions: [], points: [], scope: {}, applied: true,
  new: [{ key: "list", title: "Show a list" }], changed: [{ key: "send", title: "Send short mails" }], removed: [{ key: "export", title: "Export as CSV" }],
  left_out: [{ wish: "and paint it", why: "No ticket is about colours." }], ...more,
});

// newServer has one chat. The run of the next message is running until the test ends it.
function newServer(session) {
  const server = {
    calls: [],
    session: { id, title: "Plants", stage: "planned", mode: "autonomous", repo: "octo/shop", created: at, messages: [], brief: {}, plan: before, issues: {}, doubles: {}, quick_text: { latest: "Water the plants" }, quick: { latest: ready }, quick_changes: {}, ...session },
  };
  server.fetch = async (url, { method, body } = {}) => {
    const { session } = server;
    server.calls.push(`${method} ${url}`);
    let said = session;
    if (url === "api/sessions") said = [{ id, title: session.title, created: at, quick_state: session.quick.latest.state }];
    else if (url === "api/health") said = { ok: true };
    else if (url.endsWith("/readiness")) said = { plan: session.plan, plan_sha256: `hash of ${session.plan.tickets.map(({ title }) => title)}`, problems: [], scores: session.plan.tickets.map(({ key, open }) => ({ key, result: open.length ? "review" : "ready" })), waves: [] };
    else if (url.endsWith("/quick")) {
      if (method === "POST") {
        session.quick_text = { latest: JSON.parse(body).text };
        session.quick_changes = { 1: turn({ applied: false, new: [], changed: [], removed: [], left_out: [] }) };
        session.quick = { latest: { state: "running", began: at, steps: [step("interview", false)] } };
      }
      said = { ...session.quick.latest, ...(session.quick.latest.state === "ready" ? { target: { repo: session.repo, public: false } } : {}) };
    }
    const sent = structuredClone(said);
    return { ok: true, status: 200, json: async () => sent };
  };
  return server;
}

const changed = (more = {}) => ({ plan: after, quick_text: { latest: "Leave out the export" }, quick_changes: { 1: turn() }, ...more });

let loads = 0;
const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };

// open loads the chat; with the same server it is a reload.
async function open(t, server) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const page = { focused: null, saved: [] };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.text = (name) => (page.id(name)?.visible ? page.id(name).textContent : "");
  page.lines = () => page.id("quick-lines").children;
  page.kinds = () => page.lines().map((e) => e.className.replace("quick-", ""));
  page.earlier = () => page.lines().filter((e) => e.className === "quick-earlier");
  page.tick = async () => { t.mock.timers.tick(2000); await settle(); };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : page.root; },
  };
  const window = { addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) };
  Object.assign(globalThis, { document, window, location: { pathname: "/", hash: `#/quick/${id}` }, fetch: server.fetch });
  await import(`./app.mjs?change=${++loads}`);
  await settle();
  return page;
}

test("chat: the lines name new, changed and removed tickets", async (t) => {
  const page = await open(t, newServer(changed()));
  const said = page.lines().filter((e) => e.className === "quick-change").map((e) => e.textContent);
  assert.deepEqual(said, ["New: Show a list.", "Changed: Send short mails.", "Removed: Export as CSV.", "Not done: “and paint it”. No ticket is about colours."]);
  assert.match(page.text("roadmap-view"), /Show a list/);
  assert.doesNotMatch(page.text("roadmap-view"), /Export as CSV/);

  assert.deepEqual(changeLines(undefined), []);
  assert.deepEqual(changeLines({ applied: false, new: [{ key: "a" }] }), [], "nothing was changed yet");
  assert.deepEqual(changeLines({ applied: true, new: [], changed: [], removed: [] }).map(({ text }) => text), ["No ticket changed."]);
  assert.equal(changeLines({ applied: true, removed: [{ key: "a", title: " " }] })[0].text, "Removed: a.");
});

test("chat: a settled point is not in the new card", async (t) => {
  const page = await open(t, newServer(changed()));
  assert.equal(page.text("roadmap").includes(pays), false);
  assert.equal(page.earlier()[0].textContent.includes(pays), true, "the earlier card stays as it was");
  assert.match(page.text("roadmap-ready"), /^3 of 3 tickets/);
});

test("chat: the button of an earlier card is off", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  assert.equal(page.earlier().length, 0);
  assert.equal(page.text("roadmap-create"), "Create 4 issues in octo/shop");
  page.id("quick-text").value = "Leave out the export";
  page.id("quick-form").fire("submit");
  await settle();

  const isOff = (when) => {
    assert.equal(page.earlier().length, 1, when);
    const buttons = page.earlier()[0].all().filter((e) => e.tag === "button");
    assert.deepEqual(buttons.map((e) => e.textContent), ["Create 4 issues in octo/shop"], when);
    assert.ok(buttons.every((e) => e.getAttribute("disabled") !== null && !e.listeners.click), when);
    assert.equal(page.earlier()[0].all().some((e) => e.getAttribute("id")), false, "an id stands once in a page");
  };
  isOff("while the run works");
  assert.equal(page.id("roadmap").visible, false);
  assert.deepEqual(page.kinds(), ["person", "ending", "earlier", "person", "working"]);
  assert.doesNotMatch(page.id("quick-news").textContent, /was ready|Water/, "what was there before is no news");

  Object.assign(server.session, changed(), { quick: { latest: { ...ready, state: "running", steps: [step("interview", true), step("plan", true), step("code", false)] } } });
  await page.tick();
  assert.match(page.id("quick-news").textContent, /Removed: Export as CSV\./);
  server.session.quick = { latest: ready };
  await page.tick();
  isOff("beside the new card");
  const order = ["person", "ending", "earlier", "person", "done", "done", "change", "change", "change", "change", "ending"];
  assert.deepEqual(page.kinds(), order);
  assert.equal(page.text("roadmap-create"), "Create 4 issues in octo/shop");

  const again = await open(t, server);
  assert.deepEqual(again.kinds(), order, "also after a reload");
  assert.ok(again.earlier()[0].all().filter((e) => e.tag === "button").every((e) => e.getAttribute("disabled") !== null));
  assert.deepEqual(server.calls.filter((call) => !call.startsWith("GET ")), [`POST api/sessions/${id}/quick`]);
});

test("chat: the card says what happens to the issues that exist", async (t) => {
  const issue = (number) => ({ repo: "octo/shop", number });
  const issues = { remind: issue(1), send: issue(2), store: issue(3), export: issue(4) };
  const server = newServer(changed({ issues }));
  const page = await open(t, server);
  const said = page.text("roadmap-issues");
  assert.match(said, /^1 issue is missing and will be created\./);
  assert.match(said, /3 issues exist and get the new text\. One that a person edited, closed or deleted is left alone\./);
  assert.match(said, /1 issue belongs to what is no longer in the plan: #4\. Ideamill closes none, so it stays open/);
  assert.deepEqual(server.calls.filter((call) => !call.startsWith("GET ")), [], "it says so before the press");

  const report = { plan: after };
  assert.equal(issuesText({ session: { stage: "planned", issues: {} }, report }), "", "nothing exists");
  assert.equal(issuesText({ session: { stage: "planned", issues: { send: issue(0) } }, report }), "", "nobody knows whether it exists");
  assert.equal(issuesText({ session: { stage: "published", issues }, report }), "", "nothing is left to decide");
});

test("chat: the turns stand in their order, with the changes at the message that made them", () => {
  const turns = Object.fromEntries(Array.from({ length: 10 }, (_, i) => [i + 1, turn({ text: `Message ${i}`, left_out: [], new: [], changed: [], removed: [{ key: "x", title: `Ticket ${i + 1}` }] })]));
  turns[1] = { ...turns[1], state: "dropped", reason: "The calendar does it.", card: undefined, plan: undefined, applied: false };
  const texts = earlierLines({ quick_changes: turns }).filter(({ state }) => state !== "earlier").map(({ text }) => text);
  assert.deepEqual(texts.slice(0, 5), ["Message 0", "Ideamill advises against this idea: The calendar does it.", "Message 1", "The plan was ready, with 1 epic and 3 tickets.", "Message 2"]);
  assert.deepEqual(texts.slice(-3), ["Message 9", "Removed: Ticket 9.", "The plan was ready, with 1 epic and 3 tickets."]);
  assert.deepEqual(earlierLines({}), []);
});
