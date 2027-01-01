// Runs the chat "Quick start" of the real page, index.html with app.mjs, up to the card with the roadmap. The document, the
// clock, and the server with its tracker are written here and know only what these tests use.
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
const ticket = (key, epic, more = {}) => ({ key, epic, title: `Ticket ${key}`, goal: "", open: [], after: [], ...more });
const firstPlan = {
  summary: "", milestones: [{ key: "m1", title: "First use", goal: "One team uses it" }],
  epics: [{ key: "remind", title: "Remind", milestone: "m1" }, { key: "care", title: "Care", milestone: "m1" }],
  tickets: [ticket("send", "remind", { after: ["store"] }), ticket("store", "remind"), ticket("list", "care")],
};

// newServer is Ideamill with a tracker behind it. It follows the rules that the routes have: nothing is published without an
// approval of exactly that plan, and what exists is not created again.
function newServer({ plan = firstPlan, brief = {}, target = { repo: "octo/shop", public: false } } = {}) {
  const server = {
    calls: [], created: [], // {key, number} of each issue in the tracker
    target, isPublic: target.public ?? false, old: [], // tickets that look like an old issue: {key, number, title}
    breakAfter: Infinity, gate: null, files: null, readable: null,
    spec: "s1", scores: null,
    session: {
      id, title: "Plants", stage: "planned", mode: "autonomous", repo: target.repo, created: began, messages: [], brief, plan,
      approvals: {}, issues: {}, doubles: {}, quick_text: { latest: "Plants" }, quick: { latest: { state: "ready", began, steps: [] } },
    },
  };
  const { session } = server;
  const hash = () => `p-${JSON.stringify(session.plan).length}-${session.plan.tickets.map(({ title }) => title).join()}`;
  server.change = (next) => { Object.assign(session, { plan: next, stage: "planned" }); };
  server.posts = () => server.calls.filter((call) => !call.startsWith("GET "));
  server.count = (start) => server.calls.filter((call) => call.startsWith(start)).length;

  async function publish({ dry_run: dry, plan_sha256: sent, repo }) {
    if (sent !== hash()) return [409, { error: "Look at the new plan first." }];
    if (repo !== session.repo) return [409, { error: "Pick the repo of the session." }];
    if (!["approved", "published"].includes(session.stage) || !session.approvals[sent]) return [409, { error: "Approve the plan first." }];
    const doubles = server.old.filter(({ key }) => !session.issues[key]).map((one) => ({ ...one, choice: session.doubles[one.key]?.choice ?? "create" }));
    const report = { dry_run: dry, repo, public: server.isPublic, created: [], updated: [], edited: [], closed: [], missing: [], dropped: [], labels: [], sub_issues: [], blocked_by: [], not_linked: [], doubles };
    if (dry) return [200, report];
    for (const { key } of [...session.plan.epics, ...session.plan.tickets]) {
      if (session.issues[key] || session.doubles[key]?.choice === "leave") continue;
      if (server.created.length >= server.breakAfter) return [502, { error: "Go on: GitHub broke." }];
      const number = 101 + server.created.length;
      server.created.push({ key, number });
      session.issues = { ...session.issues, [key]: { repo, number } };
      if (server.created.length === 2) await server.gate;
    }
    session.stage = "published";
    return [200, report];
  }

  async function answer(method, url, body) {
    if (url === "api/sessions") return [200, [{ id, title: session.title, created: began, quick_state: "ready" }]];
    if (url === "api/health") return [200, { ok: true }];
    switch (`${method} ${url.slice(base.length)}`) {
      case "GET ": return [200, session];
      case "GET /quick": return [200, { ...session.quick.latest, target: server.target }];
      case "GET /readiness": return [200, {
        plan: session.plan, plan_sha256: hash(), spec_sha256: server.spec, approved: false, problems: [],
        scores: session.plan.tickets.map(({ key, open }) => ({ key, result: open.length ? "review" : "ready", problems: [] })),
        waves: [["store", "list"], ["send"]],
      }];
      case "POST /approve":
        if (body.plan_sha256 !== hash() || body.spec_sha256 !== server.spec) return [409, { error: "Look at the new plan first." }];
        Object.assign(session, { stage: "approved", approvals: { [hash()]: began } });
        return [200, session];
      case "POST /publish": return publish(body);
      case "PUT /doubles":
        session.doubles = { ...session.doubles, [body.key]: { repo: body.repo, number: body.number, choice: body.choice } };
        return [200, session];
      case "POST /repo":
        session.repo = body.repo;
        server.target = { repo: body.repo, public: server.isPublic };
        return [200, session];
      case "GET /openspec.zip": return [200, {}];
    }
    return [404, { error: `No route ${method} ${url}` }];
  }
  server.fetch = async (url, { method, body } = {}) => {
    server.calls.push(`${method} ${url}${body ? ` ${body}` : ""}`);
    const [status, said] = await answer(method, url, body && JSON.parse(body));
    const sent = structuredClone(said);
    return { ok: status < 400, status, json: async () => sent, blob: async () => new Blob(["zip"]) };
  };
  return server;
}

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
  page.button = () => page.text("roadmap-create");
  page.press = async () => { page.id("roadmap-create").click(); await settle(); };
  page.links = () => page.id("roadmap-view").all().filter((e) => e.tag === "a").map((e) => e.href);
  const location = { pathname: "/", hash: `#/quick/${id}` };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : page.root; },
  };
  const window = { addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) };
  Object.assign(globalThis, { document, window, location, fetch: server.fetch });
  await import(`./app.mjs?roadmap=${++loads}`);
  await settle();
  return page;
}

test("roadmap: the card shows milestones, epics and tickets in order, and how many are ready", async (t) => {
  const plan = { ...firstPlan, tickets: [...firstPlan.tickets.slice(0, 2), ticket("list", "care", { title: "<b>List</b>", open: ["Who pays?"] })] };
  const page = await open(t, newServer({ plan }));
  const text = page.text("roadmap-view");
  const at = ["First use", "Remind", "Ticket store", "Ticket send", "Care", "<b>List</b>"].map((part) => text.indexOf(part));
  assert.ok(at.every((place, i) => place >= 0 && place > (at[i - 1] ?? -1)), text);
  assert.match(page.text("roadmap-ready"), /^2 of 3 tickets/);
  assert.match(text, /<b>List<\/b> not ready yet/);
  assert.equal(page.button(), "Create 5 issues in octo/shop");
  const controls = page.id("roadmap").all().filter((e) => e.listeners.click);
  for (const control of controls) assert.equal(control.tag, "button");
});

test("roadmap: one press approves the plan and creates every issue", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  let goOn;
  server.gate = new Promise((resolve) => { goOn = resolve; });
  await page.press();
  page.id("roadmap-create").click(); // a second press meanwhile does nothing
  t.mock.timers.tick(2000);
  await settle();
  assert.match(page.text("roadmap-state"), /2 of 5 issues exist/);
  assert.match(page.id("quick-news").textContent, /2 of 5 issues exist/);
  goOn();
  await settle();

  const posts = server.posts();
  assert.deepEqual(posts.map((call) => call.split(" ")[1].slice(base.length)), ["/approve", "/publish", "/publish"]);
  assert.match(posts[0], /"spec_sha256":"s1"/);
  assert.match(posts[1], /"dry_run":true/);
  assert.match(posts[2], /"dry_run":false/);
  assert.equal(server.session.stage, "published");
  assert.deepEqual(server.created.map(({ key }) => key).sort(), ["care", "list", "remind", "send", "store"]);
  assert.equal(page.text("roadmap-question"), "");
  const addresses = server.created.map(({ number }) => `https://github.com/octo/shop/issues/${number}`).sort();
  assert.deepEqual(page.links().sort(), addresses);
  assert.equal(page.button(), "");

  const again = await open(t, server);
  assert.deepEqual(again.links().sort(), addresses, "also after a reload");
  assert.match(again.text("roadmap-state"), /5 of 5/);
});

test("roadmap: a changed plan creates nothing and shows the new card", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  server.change({ ...firstPlan, tickets: [...firstPlan.tickets, ticket("mail", "care", { title: "Ticket of somebody else" })] });
  await page.press();
  assert.equal(server.created.length, 0);
  assert.equal(server.count(`POST ${base}/publish`), 0);
  assert.equal(server.session.stage, "planned");
  assert.match(page.text("roadmap-view"), /Ticket of somebody else/);
  assert.match(page.text("roadmap-problem"), /plan changed/);
  assert.equal(page.button(), "Create 6 issues in octo/shop");

  server.spec = "s2"; // only the specification
  await page.press();
  assert.equal(server.created.length, 0);
  await page.press(); // about the card that stands there now
  assert.equal(server.created.length, 6);
  assert.equal(page.text("roadmap-problem"), "");
});

test("roadmap: a ticket like an old issue asks before anything is created", async (t) => {
  const server = newServer();
  server.old = [{ key: "list", number: 7, title: "A list of plants" }, { key: "send", number: 8, title: "Send mails" }];
  const page = await open(t, server);
  await page.press();
  assert.equal(server.created.length, 0);
  assert.equal(server.count(`POST ${base}/publish`), 1, "only the dry run");
  assert.match(page.text("roadmap-question"), /Ticket list.*looks like #7: A list of plants/);
  assert.equal(page.focused, page.id("roadmap-question-title"));
  assert.equal(page.text("roadmap-public"), "");

  page.id("roadmap-doubles").all().find((e) => e.dataset.double === "list leave").click();
  await settle();
  assert.equal(server.created.length, 0, "a choice creates nothing");
  assert.match(page.button(), /create 4 issues in octo\/shop/);
  await page.press();
  assert.deepEqual(server.created.map(({ key }) => key).sort(), ["care", "remind", "send", "store"]);
  assert.equal(server.session.doubles.send.choice, "create", "the answer is stored");
  assert.ok(page.links().includes("https://github.com/octo/shop/issues/7"));
});

test("roadmap: a repo that is public against the card asks before anything is created", async (t) => {
  for (const target of [{ repo: "octo/shop", public: false }, { repo: "octo/shop" }]) { // the other, or not known
    const server = newServer({ target });
    server.isPublic = true;
    const page = await open(t, server);
    assert.doesNotMatch(page.text("roadmap-target"), /everybody can read/);
    await page.press();
    assert.equal(server.created.length, 0);
    assert.match(page.text("roadmap-question"), /octo\/shop is public, and everybody can read/);
    await page.press();
    assert.equal(server.created.length, 5);
  }
});

test("roadmap: after a break the same button creates only what is missing", async (t) => {
  const server = newServer();
  server.breakAfter = 3;
  let page = await open(t, server);
  await page.press();
  assert.equal(server.created.length, 3);
  assert.match(page.text("roadmap-problem"), /GitHub broke/);
  assert.match(page.text("roadmap-state"), /3 of 5 issues exist/);
  page = await open(t, server); // also after a reload
  assert.equal(page.button(), "Create the other 2 issues in octo/shop");
  server.breakAfter = Infinity;
  await page.press();
  const keys = server.created.map(({ key }) => key);
  assert.equal(keys.length, 5);
  assert.equal(new Set(keys).size, 5, "one issue each");
  assert.equal(page.links().length, 5);
});

test("roadmap: without a press nothing is approved or published", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  assert.notEqual(page.button(), "");
  for (let i = 0; i < 3; i++) {
    t.mock.timers.tick(2000);
    await settle();
  }
  await open(t, server);
  assert.deepEqual(server.posts(), []);
  assert.equal(server.session.stage, "planned");
});

test("roadmap: a public repo is named before the decision", async (t) => {
  const server = newServer({ target: { repo: "octo/shop", public: true } });
  const page = await open(t, server);
  assert.match(page.text("roadmap-target"), /octo\/shop.*everybody can read/);
  assert.deepEqual(server.posts(), []);
  await page.press();
  assert.equal(server.created.length, 5, "the card said it, so nobody is asked again");
});

test("roadmap: open points stand apart from the assumptions", async (t) => {
  const brief = { assumptions: ["One reminder is enough Why: The team is small"], risks: ["Open point: Who pays for the mails?", "It can rain"] };
  const plan = { ...firstPlan, tickets: [...firstPlan.tickets.slice(1), ticket("send", "remind", { open: ["Who may see the addresses?"] })] };
  const page = await open(t, newServer({ brief, plan }));
  const assumed = page.text("roadmap-assumptions");
  const points = page.text("roadmap-open");
  assert.match(assumed, /One reminder is enough Why: The team is small/);
  assert.doesNotMatch(assumed, /pays|addresses/);
  assert.match(points, /Who pays for the mails\?/);
  assert.match(points, /Who may see the addresses\?.*Ticket send/);
  assert.match(points, /not ready/);
  assert.doesNotMatch(points, /One reminder|rain/);
});

test("roadmap: without a repo the card asks for one", async (t) => {
  const server = newServer({ target: { repo: "" } });
  const page = await open(t, server);
  assert.equal(page.button(), "");
  assert.match(page.text("roadmap-target"), /No repo/);
  page.id("roadmap-pick").click();
  await settle();
  assert.deepEqual(server.posts(), []);
  assert.notEqual(page.text("roadmap-problem"), "");
  page.id("roadmap-repo").value = "https://github.com/octo/shop";
  page.id("roadmap-pick").click();
  await settle();
  assert.deepEqual(server.posts(), [`POST ${base}/repo {"repo":"octo/shop"}`]);
  assert.equal(page.id("roadmap-form").visible, false);
  assert.equal(page.text("roadmap-problem"), "");
  assert.equal(page.button(), "Create 5 issues in octo/shop");
});

test("roadmap: without a token the card names the variable and offers the files", async (t) => {
  const server = newServer({ target: { repo: "octo/shop", public: true, problem: "Set IDEAMILL_GITHUB_TOKEN to a token: the variable is missing." } });
  const page = await open(t, server);
  assert.match(page.text("roadmap-blocked"), /IDEAMILL_GITHUB_TOKEN/);
  assert.equal(page.button(), "");
  page.id("roadmap-files").click();
  await settle();
  assert.equal(server.count(`GET ${base}/openspec.zip`), 1);
  assert.equal(page.saved.length, 1);
  assert.match(page.saved[0], /\.zip$/);
  assert.deepEqual(server.posts(), []);
});
