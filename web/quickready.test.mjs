// Runs the chat "Quick start" of the real page, index.html with app.mjs, while the specification as a whole is ready or not: what
// the card, the voice and the button "Build with Proofmill" say then. Document, clock, server and voice are written here.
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

const began = "2027-01-01T00:00:00Z";
const id = "0123456789abcdef";
const base = `api/sessions/${id}`;
const ticket = (key, more = {}) => ({ key, epic: "remind", title: `Ticket ${key}`, goal: "", open: [], after: [], ...more });
const check = (name, ...texts) => ({ name, text: `The check ${name}`, ok: !texts.length, reasons: texts.map((text) => ({ place: "Specification", text })) });
const good = [200, { checks: [check("specification"), check("score"), check("open")] }];
const lowScore = "Correct what costs points: the score is 41 of 100, and at least 90 are needed.";
const bad = [200, { checks: [check("specification"), check("score", lowScore), check("scenarios", "R1.1 has no test.", "R1.2 has no test.")] }];
const blocked = `No ticket can be built yet. Missing first: ${lowScore} After that 2 more things are missing.`;

// newServer is Ideamill with two tickets that have enough points of their own. quality is what it answers about the whole.
function newServer({ quality = good, stage = "published", tickets = [ticket("store"), ticket("send")], problems = {}, specs = {} } = {}) {
  const plan = { summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "remind", title: "Remind", milestone: "m1" }], tickets };
  const issues = Object.fromEntries(["remind", ...tickets.map(({ key }) => key)].map((key, i) => [key, { repo: "octo/shop", number: 101 + i }]));
  const server = {
    quality, calls: [], release: null,
    session: {
      id, title: "Plants", stage, mode: "autonomous", repo: "octo/shop", created: began, messages: [], brief: {}, plan, specs, approvals: {}, progress: {},
      issues: stage === "published" ? issues : {}, doubles: {}, quick_text: { latest: "Plants" }, quick: { latest: { state: "ready", began, steps: [] } }, quick_changes: {},
    },
  };
  const { session } = server;
  server.releases = () => server.calls.filter((call) => call.startsWith(`POST ${base}/release`)).length;
  function answer(method, url, body) {
    if (url === "api/sessions") return [200, [{ id, title: session.title, created: began, quick_state: "ready" }]];
    if (url === "api/health") return [200, { ok: true }];
    switch (`${method} ${url.slice(base.length)}`) {
      case "GET ": return [200, session];
      case "GET /quick": return [200, { ...session.quick.latest, target: { repo: "octo/shop", public: false } }];
      case "GET /quality": return server.quality;
      case "GET /readiness": return [200, {
        plan, plan_sha256: "p1", spec_sha256: "s1", problems: [], waves: [],
        scores: tickets.map(({ key }) => ({ key, result: problems[key] ? "review" : "ready", problems: problems[key] ?? [] })),
      }];
      case "POST /approve":
        session.stage = "approved";
        return [200, session];
      case "POST /publish":
        if (!body.dry_run) Object.assign(session, { stage: "published", issues });
        return [200, { dry_run: body.dry_run, repo: "octo/shop", public: false, doubles: [] }];
      case "POST /release": return server.release ?? [200, { released: body.keys.map((key) => ({ key })), already: [], not_released: [] }];
      case "POST /progress": return [200, { progress: {} }];
    }
    return [404, { error: `No route ${method} ${url}` }];
  }
  server.fetch = async (url, { method, body } = {}) => {
    server.calls.push(`${method} ${url}`);
    const [status, said] = answer(method, url, body && JSON.parse(body));
    const sent = structuredClone(said);
    return { ok: status < 400, status, json: async () => sent };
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
  await import(`./app.mjs?quickready=${++loads}`);
  await settle();
  return page;
}

// listen opens a chat whose run becomes ready while the person watches, and returns the page with what was read aloud.
async function listen(t, server) {
  const { latest } = server.session.quick;
  server.session.quick.latest = { ...latest, state: "running" };
  const page = await open(t, server);
  page.id("quick-read").checked = true;
  page.id("quick-read").fire("change");
  server.session.quick.latest = latest;
  await page.wait(2000);
  page.said = page.spoken.join(" ");
  assert.match(page.said, /The roadmap has/);
  return page;
}

const callsReady = /\d+ (of \d+ )?tickets? (is|are) ready/;

// saysNoneIsReady looks at each place of the card where a ticket could look ready.
function saysNoneIsReady(page) {
  for (const place of ["roadmap-ready", "quick-build-ready"]) assert.match(page.text(place), /^No ticket can be built yet\./, place);
  assert.doesNotMatch(page.text("roadmap"), callsReady);
  assert.equal(page.text("roadmap-view").match(/not ready yet/g)?.length, 2, "each ticket has the mark");
}

test("chat ready: the card and the voice say that no ticket can be built yet", async (t) => {
  const page = await listen(t, newServer({ quality: bad }));
  saysNoneIsReady(page);
  assert.equal(page.text("roadmap-ready"), blocked);
  assert.ok(page.said.includes(blocked), page.said);
  assert.doesNotMatch(page.said, callsReady);
});

test("chat ready: a press sends nothing and shows the reason", async (t) => {
  const server = newServer({ quality: bad });
  const page = await open(t, server);
  assert.equal(page.text("quick-build-send"), "Build with Proofmill");
  assert.equal(page.off(), true);
  assert.equal(page.text("quick-build-problem"), "");
  const before = server.calls.length;
  await page.press();
  assert.equal(server.calls.length, before, "nothing is sent");
  assert.ok(page.text("quick-build-problem").includes(lowScore));
  assert.ok(page.id("quick-news").textContent.includes(lowScore), "a screen reader hears it");
});

test("chat ready: creating the issues stays possible", async (t) => {
  const server = newServer({ quality: bad, stage: "planned" });
  const page = await open(t, server);
  await page.press("roadmap-create");
  assert.equal(server.session.stage, "published");
  saysNoneIsReady(page);
  assert.equal(page.off(), true);
});

test("chat ready: a ready specification counts the tickets as before", async (t) => {
  const server = newServer({ problems: { send: [{ part: "tests", text: "the tests are missing: write which tests show that it works" }] } });
  const page = await listen(t, server);
  assert.match(page.text("roadmap-ready"), /^1 of 2 tickets are ready to be built\.$/);
  assert.match(page.text("quick-build-ready"), /^1 ticket is ready to be built\. 1 is not ready\.$/);
  assert.match(page.said, /1 of 2 tickets are ready to be built\./);
  assert.equal(page.text("roadmap-view").match(/not ready yet/g).length, 1);
  assert.equal(page.off(), false);
  await page.press();
  assert.equal(server.releases(), 1);
});

test("chat ready: an open question is answered in the chat", async (t) => {
  const question = "Who pays: write \"me\" or \"you\"?";
  const server = newServer({
    quality: [200, { checks: [check("specification"), check("open", "Answer the open question and take it out there."), check("score", lowScore)] }],
    tickets: [ticket("store"), ticket("send", { open: [question] })],
    problems: { send: [
      { part: "build", text: "too large, split it: 9 things to build, write tickets with at most 8 each" },
      { part: "open", text: `nobody answered ${JSON.stringify(question)}: write the answer into the ticket and remove the question` },
      { part: "covers", text: "the link to the brief is missing: write which items of its scope this ticket covers, word for word" },
    ] },
  });
  const page = await open(t, server);
  assert.match(page.text("roadmap-ready"), /Missing first: 1 question is open\. Answer it here in the chat\. After that 1 more thing is missing\./);
  assert.match(page.text("roadmap-open"), /Who pays.*Answer it here in the chat\./);
  const others = page.text("quick-build-others");
  assert.ok(others.includes(`too large: 9 things to build; the link to the brief is missing; nobody answered ${JSON.stringify(question)}. Answer it here in the chat.`), others);
  assert.doesNotMatch(page.text("roadmap"), /into the ticket|remove the question|take it out|word for word|write tickets/);
});

test("chat ready: more open questions of a ticket get the advice once", async (t) => {
  const asks = (question) => ({ part: "open", text: `nobody answered "${question}": write the answer into the ticket and remove the question` });
  const page = await open(t, newServer({ problems: { send: [asks("Who pays?"), asks("Who reads?")] } }));
  assert.match(page.text("quick-build-others"), /: nobody answered "Who pays\?"; nobody answered "Who reads\?"\. Answer them here in the chat\.$/);
});

test("chat ready: an earlier card calls no ticket ready", async (t) => {
  const server = newServer();
  const { plan } = server.session;
  const card = { repo: "octo/shop", stage: "planned", assumptions: [], risks: [], waves: [], results: { store: "ready", send: "review" }, issues: {}, doubles: {} };
  server.session.quick_changes = { 1: { text: "Water the plants", state: "ready", plan, card, instructions: [], points: [], scope: {}, applied: true, new: [], changed: [], removed: [], left_out: [] } };
  for (const quality of [bad, good]) {
    server.quality = quality;
    const page = await open(t, server);
    const earlier = page.root.all().filter((e) => e.className === "earlier-card");
    assert.equal(earlier.length, 1);
    assert.match(earlier[0].textContent, /Ticket store/);
    assert.match(earlier[0].textContent, /Only the newest card says which tickets can be built\./);
    assert.doesNotMatch(earlier[0].textContent, callsReady);
    assert.doesNotMatch(earlier[0].textContent, /not ready yet/, "a mark on some tickets makes the others look ready");
  }
});

test("chat ready: an unreadable quality calls no ticket ready", async (t) => {
  const server = newServer({ quality: [500, { error: "Look at the output." }] });
  const page = await listen(t, server);
  saysNoneIsReady(page);
  assert.match(page.text("roadmap-ready"), /could not read.*Look at the output\./);
  assert.match(page.said, /No ticket can be built yet\./);
  assert.doesNotMatch(page.said, callsReady);
  await page.press();
  assert.match(page.text("quick-build-problem"), /Look at the output\./);

  // A press reads it again, and only the next one gives the tickets.
  server.quality = good;
  await page.press();
  assert.equal(server.releases(), 0);
  assert.match(page.text("quick-build-ready"), /^2 tickets are ready/);
  assert.equal(page.text("quick-build-problem"), "");
  await page.press();
  assert.equal(server.releases(), 1);
});

test("chat ready: a plan without a specification calls no ticket ready", async (t) => {
  const page = await open(t, newServer({ quality: [404, { error: "There is none." }] }));
  saysNoneIsReady(page);
  assert.match(page.text("roadmap-ready"), /Missing first: Write the specification/);
});

test("chat ready: a refusal of the server makes the card look again", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  assert.match(page.text("roadmap-ready"), /^2 of 2 tickets/);
  server.release = [409, { error: "The specification is not ready." }];
  server.quality = bad;
  await page.press();
  assert.equal(page.text("quick-build-problem"), "The specification is not ready.");
  saysNoneIsReady(page);
  assert.equal(page.off(), true);
});
