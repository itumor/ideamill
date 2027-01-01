// Runs the chat "Quick start" of the real page, index.html with app.mjs, from the published roadmap on: the second decision,
// and what became of the tickets. The document, the clock, and the server with its tracker are written here.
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
const minutes = 60 * 1000;
const ticket = (key, more = {}) => ({ key, epic: "remind", title: `Ticket ${key}`, goal: "", open: [], after: [], ...more });

// newServer is Ideamill with a tracker behind it. send waits for store, and list is not ready.
function newServer({ stage = "published", repo = "octo/shop", tickets = [ticket("send", { after: ["store"] }), ticket("store"), ticket("list")], doubles = {} } = {}) {
  const plan = { summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "remind", title: "Remind", milestone: "m1" }], tickets };
  const keys = ["remind", ...tickets.map(({ key }) => key)].filter((key) => doubles[key]?.choice !== "leave");
  const numbers = Object.fromEntries(keys.map((key, i) => [key, { repo, number: 101 + i }]));
  const server = {
    calls: [], labels: new Set(), // keys of the tickets with the label factory
    missing: { list: ["the goal is missing", "nobody answered \"Who pays?\""] },
    refusal: null, lookFails: null, gate: null, lookGate: null,
    states: {}, // what the tracker says of a ticket, if it is not just waiting
    looks: 0,
    session: {
      id, title: "Plants", stage, mode: "autonomous", repo, created: began, messages: [], brief: {}, plan, approvals: {}, progress: {},
      issues: stage === "published" ? numbers : {}, doubles, quick_text: { latest: "Plants" }, quick: { latest: { state: "ready", began, steps: [] } },
    },
  };
  const { session } = server;
  server.sent = (route) => server.calls.filter((call) => call.startsWith(`POST ${base}/${route} `)).map((call) => JSON.parse(call.slice(call.indexOf("{"))));

  async function answer(method, url, body) {
    if (url === "api/sessions") return [200, [{ id, title: session.title, created: began, quick_state: "ready" }]];
    if (url === "api/health") return [200, { ok: true }];
    switch (`${method} ${url.slice(base.length)}`) {
      case "GET ": return [200, session];
      case "GET /quick": return [200, { ...session.quick.latest, target: { repo, public: false } }];
      case "GET /readiness": return [200, {
        plan, plan_sha256: "p1", spec_sha256: "s1", approved: true, problems: [], waves: [["store", "list"], ["send"]],
        scores: tickets.map(({ key }) => ({ key, result: server.missing[key] ? "review" : "ready", problems: (server.missing[key] ?? []).map((text) => ({ text })) })),
      }];
      case "POST /approve":
        session.stage = "approved";
        return [200, session];
      case "POST /publish":
        if (!body.dry_run) Object.assign(session, { stage: "published", issues: numbers });
        return [200, { dry_run: body.dry_run, repo, public: false, doubles: [] }];
      case "POST /release": {
        await server.gate;
        if (server.refusal) return server.refusal;
        const report = { released: [], already: [], not_released: [] };
        for (const one of [...tickets].sort((a, b) => a.after.length - b.after.length).filter(({ key }) => body.keys.includes(key))) {
          const blockers = one.after.filter((key) => !server.labels.has(key));
          if (server.labels.has(one.key)) report.already.push({ key: one.key });
          else if (blockers.length) report.not_released.push({ key: one.key, blockers });
          else {
            server.labels.add(one.key);
            report.released.push({ key: one.key });
          }
        }
        return [200, report];
      }
      case "POST /progress": {
        server.looks++;
        const read = new Date(Date.parse(began) + server.looks * 1000).toISOString();
        const stateOf = ({ key, after }) => server.states[key] ?? { state: server.labels.has(key) && !after.length ? "building" : "waiting" };
        const progress = Object.fromEntries(tickets.map((one) => [one.key, { ...stateOf(one), read }]));
        await server.lookGate;
        if (server.lookFails) return server.lookFails;
        session.progress = progress;
        return [200, { progress }];
      }
    }
    return [404, { error: `No route ${method} ${url}` }];
  }
  server.fetch = async (url, { method, body } = {}) => {
    server.calls.push(`${method} ${url}${body ? ` ${body}` : ""}`);
    const [status, said] = await answer(method, url, body && JSON.parse(body));
    const sent = structuredClone(said);
    return { ok: status < 400, status, json: async () => sent };
  };
  return server;
}

let loads = 0;
const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };

// open loads the chat; with the same server it is a reload.
async function open(t, server) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval"] });
  const page = { focused: null };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.text = (name) => (page.id(name)?.visible ? page.id(name).textContent : "");
  page.press = async () => { page.id("quick-build-send").click(); await settle(); };
  page.wait = async (time) => { t.mock.timers.tick(time); await settle(); };
  const listeners = {};
  const location = { pathname: "/", hash: `#/quick/${id}` };
  page.go = async (hash) => {
    location.hash = hash;
    for (const listener of listeners.hashchange ?? []) listener({ type: "hashchange" });
    await settle();
  };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : page.root; },
  };
  const window = { addEventListener(type, listener) { (listeners[type] ??= []).push(listener); }, matchMedia: () => ({ matches: false, addEventListener() {} }) };
  Object.assign(globalThis, { document, window, location, fetch: server.fetch });
  await import(`./app.mjs?quickbuild=${++loads}`);
  await settle();
  return page;
}

test("build: a press gives only the ready tickets", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  assert.match(page.text("quick-build-ready"), /^2 tickets are ready.* 1 is not ready/);
  assert.equal(page.text("quick-build-send"), "Build with Proofmill");
  let goOn;
  server.gate = new Promise((resolve) => { goOn = resolve; });
  await page.press();
  await page.press(); // a second press meanwhile does nothing
  goOn();
  await settle();
  assert.deepEqual(server.sent("release"), [{ plan_sha256: "p1", repo: "octo/shop", keys: ["send", "store"] }]);
  assert.deepEqual([...server.labels].sort(), ["send", "store"]);
  assert.match(page.text("quick-build-state"), /^2 tickets were given to Proofmill/);
  assert.match(page.id("quick-news").textContent, /2 tickets were given/);
  const states = page.text("quick-build-progress");
  assert.match(states, /Ticket store \(store\): is being built/);
  assert.match(states, /Ticket send \(send\): waits/);
  assert.doesNotMatch(states, /Ticket list/);
  assert.equal(page.text("quick-build-send"), "", "nothing is left to give");
  assert.equal(page.focused, page.id("quick-build-title"));
});

test("build: without a press no ticket is given", async (t) => {
  const server = newServer({ stage: "planned" });
  const page = await open(t, server);
  assert.equal(page.text("quick-build"), "", "no offer before the issues exist");
  page.id("roadmap-create").click();
  await settle();
  assert.equal(server.session.stage, "published");
  assert.equal(page.text("quick-build-send"), "Build with Proofmill");
  assert.equal(server.looks, 0, "right after publishing there is nothing to see");
  await page.wait(5 * minutes);
  assert.equal(server.looks, 1);
  await open(t, server); // also after a reload
  assert.deepEqual(server.sent("release"), []);
  assert.equal(server.labels.size, 0);
});

test("build: a ticket that is not ready is named with its reason", async (t) => {
  const server = newServer();
  server.missing.store = ["the tests are missing"];
  const page = await open(t, server);
  const others = page.text("quick-build-others");
  assert.match(others, /Ticket list \(list\): the goal is missing; nobody answered "Who pays\?"/);
  assert.match(others, /Ticket store \(store\): the tests are missing/);
  assert.doesNotMatch(others, /Ticket send/);

  // A ready ticket can wait for one that is not.
  await page.press();
  assert.equal(server.labels.size, 0);
  assert.match(page.text("quick-build-result"), /Ticket send \(send\): it waits for Ticket store \(store\)/);
  assert.equal(page.text("quick-build-send"), "Build with Proofmill");
});

test("build: a merged ticket is shown at the next look", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.press();
  server.states = { store: { state: "merged" }, send: { state: "stuck", cause: "given_up", author: "mill", reason: "<b>No tests</b>" } };
  assert.doesNotMatch(page.text("quick-build-progress"), /merged/);
  await page.wait(5 * minutes);
  for (const one of [page, await open(t, server)]) {
    assert.match(one.text("quick-build-progress"), /Ticket store \(store\): merged/);
    assert.match(one.text("quick-build-progress"), /Ticket send \(send\): stuck: the factory stopped\. mill: <b>No tests<\/b>/);
  }
  assert.match(page.id("quick-news").textContent, /Ticket store \(store\): merged/);
});

test("build: a specification that is not good enough is refused with the sentence of the route", async (t) => {
  const server = newServer();
  const sentence = "Correct the specification first: no ticket was released, because it has 70 of 90 points.";
  server.refusal = [409, { error: sentence }];
  const page = await open(t, server);
  await page.press();
  assert.equal(page.text("quick-build-problem"), sentence);
  assert.equal(page.id("quick-news").textContent, sentence);
  assert.equal(server.labels.size, 0);
  server.refusal = null;
  await page.press();
  assert.equal(page.text("quick-build-problem"), "");
  assert.equal(server.labels.size, 2);
});

test("build: a look that fails keeps the last known states", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.press();
  server.lookFails = [502, { error: "GitHub is down." }];
  await page.wait(5 * minutes);
  assert.match(page.text("quick-build-progress"), /Ticket store \(store\): is being built/);
  assert.match(page.text("quick-build-look"), /GitHub is down/);
  assert.equal(page.text("quick-build-problem"), "");
  server.lookFails = null;
  await page.wait(5 * minutes);
  assert.equal(page.text("quick-build-look"), "");
});

test("build: a look that began before the press is followed by another", async (t) => {
  const server = newServer();
  let goOn;
  server.lookGate = new Promise((resolve) => { goOn = resolve; });
  const page = await open(t, server);
  await page.press();
  assert.equal(server.looks, 1);
  goOn();
  await settle();
  assert.equal(server.looks, 2);
  assert.match(page.text("quick-build-progress"), /Ticket store \(store\): is being built/);
});

test("build: leaving the chat ends the looking, and coming back looks at once", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  assert.equal(server.looks, 1);
  await page.go("#/quick");
  await page.wait(10 * minutes);
  assert.equal(server.looks, 1);
  await page.go(`#/quick/${id}`);
  assert.equal(server.looks, 2);
  await page.wait(5 * minutes);
  assert.equal(server.looks, 3);
});

test("build: a ticket that was left out for an old issue is not offered", async (t) => {
  const server = newServer({ doubles: { store: { repo: "octo/shop", number: 7, choice: "leave" } }, tickets: [ticket("store"), ticket("mail")] });
  const page = await open(t, server);
  assert.match(page.text("quick-build-ready"), /^1 ticket is ready/);
  await page.press();
  assert.deepEqual(server.sent("release")[0].keys, ["mail"]);
});

test("build: a project on GitLab gets no offer", async (t) => {
  const server = newServer({ repo: "gitlab.com/octo/shop" });
  const page = await open(t, server);
  assert.notEqual(page.text("roadmap-view"), "");
  assert.equal(page.text("quick-build"), "");
  assert.equal(server.looks, 0);
});
