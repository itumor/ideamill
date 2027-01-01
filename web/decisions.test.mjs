// Runs the card "Your decisions" in the chat "Quick start" of the real page, index.html with app.mjs. The document, the clock and
// the server are written here. What belongs to the list is decided and tested in internal/server.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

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

import { lackText } from "./decisions.mjs";

const began = "2027-01-01T00:00:00Z";
const id = "0123456789abcdef";
const base = `api/sessions/${id}`;
const gateReason = "Confirm or correct the critical assumption S24, because nobody knows whether it is true: \"The list has pages\".";
const openReason = "Answer the open question of the ticket \"send\" and take it out there: \"Who may open the page?\".";
const gateText = `Correct the specification first: no ticket was released, because the specification is not ready. ${openReason} ${gateReason}`;

const access = { id: "q1", title: "", question: "Who may open the page?", answer: "Only people of the team can open the page.", reason: "The plants belong to the team.", only_you: true };
const sort = { id: "q2", title: "", question: "How is the list sorted?", answer: "The list is sorted by name.", reason: "People look for a name.", only_you: false };
const unknown = { id: "q3", title: "Note on the currency", question: "Which one is it?", answer: "", reason: "", only_you: true };
const pages = { id: "S24", text: "The list has pages. Why: Nobody reads a long list." };

const viewOf = (questions, assumptions, more = {}) => ({
  plan_sha256: "p1", spec_sha256: "s1", questions, assumptions,
  lacking: { decisions: questions.length + assumptions.length, points: 0, others: 0, ...more },
});

// newServer is Ideamill with a published plan. Two tickets and the brief ask who may open the page.
function newServer({ view = viewOf([access, sort], [pages]), stage = "published" } = {}) {
  const ticket = (key, open) => ({ key, epic: "remind", title: `Ticket ${key}`, goal: "", open, after: [] });
  const open = view && !view.questions.length ? [[], []] : [["Who may open the page?"], ["Who may open the page?", "How is the list sorted?"]];
  const tickets = [ticket("store", open[0]), ticket("send", open[1])];
  const plan = { summary: "", milestones: [], epics: [{ key: "remind", title: "Remind", milestone: "" }], tickets };
  const issues = Object.fromEntries(["remind", "store", "send"].map((key, i) => [key, { repo: "octo/shop", number: 101 + i }]));
  const server = {
    view, calls: [], release: null, accept: null,
    ready: false, // the gate and the tickets, as the page reads them before the press
    session: {
      id, title: "Plants", stage, mode: "autonomous", repo: "octo/shop", created: began, messages: [], plan, specs: { p1: {} }, approvals: {}, progress: {},
      brief: { assumptions: [pages.text, "Plants are green."], risks: ["Open point: Who may open the page?"] },
      statements: { S24: { id: "S24", kind: "assumption", text: pages.text }, S25: { id: "S25", kind: "assumption", text: "Plants are green." } },
      issues, doubles: {}, quick_text: { latest: "Plants" }, quick: { latest: { state: "ready", began, steps: [] } }, quick_changes: {},
    },
  };
  const { session } = server;
  server.sent = (route) => server.calls.filter((call) => call.startsWith(`POST ${base}/${route} `)).map((call) => JSON.parse(call.slice(call.indexOf("{"))));
  function answer(method, url, body) {
    if (url === "api/sessions") return [200, [{ id, title: session.title, created: began, quick_state: "ready" }]];
    if (url === "api/health") return [200, { ok: true }];
    const check = (name, ok, ...texts) => ({ name, text: name, ok, reasons: texts.map((text) => ({ place: "S24", text })) });
    switch (`${method} ${url.slice(base.length)}`) {
      case "GET ": return [200, session];
      case "GET /quick": {
        const run = session.quick.latest;
        return [200, run.state === "ready" ? { ...run, target: { repo: "octo/shop", public: false }, ...(server.view && { decisions: server.view }) } : run];
      }
      case "GET /quality": return [200, { checks: server.ready ? [check("open", true)] : [check("open", false, openReason), check("assumptions", false, gateReason)] }];
      case "GET /readiness": return [200, {
        plan, plan_sha256: "p1", spec_sha256: "s1", problems: [], waves: [],
        scores: tickets.map(({ key, open }) => ({
          key, result: server.ready ? "ready" : "review",
          problems: server.ready ? [] : open.map((text) => ({ part: "open", text: `nobody answered "${text}": write the answer into the ticket` })),
        })),
      }];
      case "POST /quick/decisions":
        if (server.accept) return server.accept();
        session.quick = { latest: { state: "running", began, steps: [{ name: "plan", began, says: "" }] } };
        session.quick_text = { latest: body.questions.length ? "Accept all recommendations" : "Improve again" };
        return [202, session.quick.latest];
      case "POST /release": return server.release ?? [200, { released: [], already: [], not_released: [] }];
      case "POST /progress": return [200, { progress: {} }];
    }
    return [404, { error: `No route ${method} ${url}` }];
  }
  server.fetch = async (url, { method, body } = {}) => {
    server.calls.push(`${method} ${url}${body ? ` ${body}` : ""}`);
    const [status, said, headers = {}] = answer(method, url, body && JSON.parse(body));
    const sent = structuredClone(said);
    return { ok: status < 400, status, headers: { get: (name) => headers[name] ?? null }, json: async () => sent };
  };
  return server;
}

let loads = 0;
const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };

async function open(t, server) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval"] });
  const page = { focused: null, spoken: [] };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.text = (name) => (page.id(name)?.visible ? page.id(name).textContent : "");
  page.press = async (name = "quick-build-send") => { page.id(name).click(); await settle(); };
  page.wait = async (time) => { t.mock.timers.tick(time); await settle(); };
  page.off = () => page.id("quick-build-send").getAttribute("aria-disabled") === "true";
  const location = { pathname: "/", hash: `#/quick/${id}` };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag), addEventListener() {},
    get activeElement() { return page.focused?.visible ? page.focused : page.root; },
  };
  const window = {
    addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }),
    speechSynthesis: { getVoices: () => [], speak: ({ text }) => page.spoken.push(text), cancel() {} },
  };
  class SpeechSynthesisUtterance {
    constructor(text) { this.text = text; }
  }
  Object.assign(globalThis, { document, window, location, fetch: server.fetch, SpeechSynthesisUtterance });
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: { getItem: () => null, setItem() {} } });
  await import(`./app.mjs?decisions=${++loads}`);
  await settle();
  return page;
}


// visible returns only what a person can see of an element.
const visible = (element) => (element.hidden ? "" : element.childNodes.map((n) => (n instanceof Element ? visible(n) : n)).join(" "));
const times = (text, part) => text.split(part).length - 1;
const refusedWith = (numbers) => [409, { error: gateText }, { "Ideamill-Lacking": numbers }];

test("decisions: a question of two tickets and the brief stands once without numbers and keys", async (t) => {
  const page = await open(t, newServer());
  const card = page.text("roadmap");
  assert.equal(times(card, "Who may open the page?"), 1, card);
  assert.equal(times(card, "The list has pages"), 1, card);
  assert.match(page.text("roadmap-view"), /Plants are green/, "what needs no yes stays among the assumptions");
  const list = page.text("decisions-list");
  assert.match(list, /^Only you can decide thisWho may open the page\?Recommended: Only people of the team can open the page\.Why: The plants belong to the team\./);
  assert.match(list, /Other questionsHow is the list sorted\?.*needs your yesThe list has pages\. Why: Nobody reads a long list\.$/);
  assert.match(page.text("decisions-about"), /answer in the message field, one or all, in your own words\.$/);
  assert.equal(page.text("decisions-accept"), "Accept all recommendations (3)");
  assert.doesNotMatch(card, /\b[SR]\d+\b|"send"|critical assumption/);
});

test("decisions: the button sends exactly what the card shows", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.press("decisions-accept");
  assert.deepEqual(server.sent("quick/decisions"), [{ plan_sha256: "p1", spec_sha256: "s1", questions: [access, sort], assumptions: [pages] }]);
  // The run goes on in the chat, and the card waits for its end.
  assert.match(page.text("quick-lines"), /Accept all recommendations.*Working on it/);
  assert.equal(page.text("roadmap"), "");
  assert.equal(page.text("quick-stop"), "Stop");
  server.session.quick = { latest: { state: "ready", began, steps: [] } };
  Object.assign(server, { view: viewOf([], []), ready: true });
  await page.wait(2000);
  assert.notEqual(page.text("roadmap"), "");
  assert.equal(page.text("decisions"), "", "nothing is left to decide");
  assert.equal(page.text("decisions-improve"), "");
});

test("decisions: without a press nothing is sent", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.wait(10 * 60 * 1000);
  await open(t, server);
  assert.deepEqual(server.calls.filter((call) => call.startsWith("POST") && !call.includes("/progress")), []);
});

test("decisions: a question without a recommendation is not in the number and asks for a message", async (t) => {
  const page = await open(t, newServer({ view: viewOf([unknown, sort], []) }));
  assert.equal(page.text("decisions-accept"), "Accept all recommendations (1)");
  assert.match(page.text("decisions-list"), /Note on the currency: Which one is it\?There is no recommendation\. Answer it in a message\./);
  assert.match(page.text("decisions-about"), /1 question has no recommendation and needs a message\.$/);
  const alone = await open(t, newServer({ view: viewOf([unknown], []) }));
  assert.equal(alone.text("decisions-accept"), "", "there is nothing to accept");
  assert.match(alone.text("roadmap-ready"), /1 decision is open\.$/);
});

test("decisions: a changed plan shows the new card", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  const sentence = "Look at the new card, then decide: something changed after this card was drawn, so nothing was stored.";
  server.accept = () => {
    server.view = { ...viewOf([sort], []), plan_sha256: "p2" };
    return [409, { error: sentence }];
  };
  await page.press("decisions-accept");
  assert.equal(page.text("decisions-problem"), sentence);
  assert.equal(page.id("quick-news").textContent, sentence);
  assert.equal(page.text("decisions-accept"), "Accept all recommendations (1)");
  assert.doesNotMatch(page.text("decisions-list"), /Who may open the page/);
  server.accept = null;
  await page.press("decisions-accept");
  assert.equal(server.sent("quick/decisions")[1].plan_sha256, "p2", "the next press sends the new card");
});

test("decisions: a refused build shows one sentence and the link", async (t) => {
  const sentence = "Nothing was given to Proofmill yet: 3 decisions are open.";
  const check = async (page) => {
    assert.equal(page.text("quick-build-problem"), sentence);
    assert.equal(page.id("quick-news").textContent, sentence);
    assert.doesNotMatch(page.text("roadmap"), /Correct the specification|critical assumption|take it out|nobody answered/);
    assert.equal(page.text("quick-build-way"), "Go to “Your decisions”");
    const address = globalThis.location.hash;
    page.id("quick-build-way").children[0].click();
    assert.equal(page.focused, page.id("decisions-title"));
    assert.equal(globalThis.location.hash, address);
  };
  // The card knows before the press that the specification is not ready.
  const server = newServer();
  const page = await open(t, server);
  assert.equal(page.text("quick-build-ready"), "No ticket can be built yet: 3 decisions are open.");
  assert.equal(page.text("quick-build-way"), "");
  await page.press();
  assert.equal(server.sent("release").length, 0);
  await check(page);

  // Only the server knows it, because something changed after the card was drawn.
  const late = newServer({ view: viewOf([], []) });
  late.ready = true;
  const other = await open(t, late);
  late.release = refusedWith("decisions=3, points=2, others=1");
  Object.assign(late, { ready: false, view: viewOf([access, sort], [pages], { points: 2, others: 1 }) });
  await other.press();
  assert.equal(late.sent("release").length, 1);
  await check(other);
});

test("decisions: missing points offer to improve again and ask for no decision", async (t) => {
  const server = newServer({ view: viewOf([], [], { points: 7 }) });
  const page = await open(t, server);
  assert.equal(page.text("decisions"), "");
  await page.press();
  assert.equal(page.text("quick-build-problem"), "Nothing was given to Proofmill yet: no decision is open, but 7 points are missing.");
  assert.equal(page.text("quick-build-way"), "Improve again");
  assert.equal(page.text("decisions-improve"), "Improve again");
  assert.doesNotMatch(visible(page.id("roadmap")), /Accept|[Yy]our decisions|recommendation|Answer/);
  page.id("quick-build-way").children[0].click();
  await settle();
  assert.deepEqual(server.sent("quick/decisions"), [{ plan_sha256: "p1", spec_sha256: "s1", questions: [], assumptions: [] }]);
  assert.match(page.text("quick-lines"), /Improve again/);
});

test("decisions: another refusal keeps its sentence", async (t) => {
  const sentence = "Press the button again later: GitHub allows no more calls now. No ticket is started twice.";
  const server = newServer({ view: viewOf([], []) });
  Object.assign(server, { ready: true, release: [503, { error: sentence }] });
  const page = await open(t, server);
  await page.press();
  assert.equal(page.text("quick-build-problem"), sentence);
  assert.equal(page.text("quick-build-way"), "");
});

test("decisions: a server without the list shows the open points as before", async (t) => {
  const page = await open(t, newServer({ view: null }));
  assert.equal(page.text("decisions"), "");
  assert.match(page.text("roadmap-open"), /Who may open the page\?.*Answer it here in the chat\./);
});

test("decisions: the numbers in words", () => {
  for (const [lack, want] of [
    [{ decisions: 1, points: 3, others: 2 }, "1 decision is open"],
    [{ decisions: 0, points: 1, others: 0 }, "no decision is open, but 1 point is missing"],
    [{ decisions: 0, points: 0, others: 2 }, "no decision is open, but 2 things are missing"],
    [{ decisions: 0, points: 4, others: 1 }, "no decision is open, but 4 points and 1 other thing are missing"],
    [{ decisions: 0, points: 0, others: 0 }, ""],
  ]) assert.equal(lackText(lack), want);
});
