// Runs the card of a Quick start without a repo on the real page, index.html with app.mjs, until a new repo has its issues.
// The document, the clock, and the server with its GitHub are written here and know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { nameFrom, nameProblem } from "./newrepo.mjs";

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
const plan = {
  summary: "", milestones: [{ key: "m1", title: "First use", goal: "" }],
  epics: [{ key: "remind", title: "Remind", milestone: "m1" }],
  tickets: ["store", "send"].map((key) => ({ key, epic: "remind", title: `Ticket ${key}`, goal: "", open: [], after: [] })),
};
const hash = "p1";

// newServer is Ideamill with GitHub behind it, and follows the rules of its routes. stop names where a call breaks: "files"
// after the repo exists, or "issues" after the first issue.
function newServer({ title = "Water my plants!", owner = "octocat", taken = [] } = {}) {
  const server = { calls: [], repos: new Map(taken.map((name) => [name, { foreign: true, issues: [] }])), created: 0, stop: "", owner };
  const session = server.session = {
    id, title, stage: "planned", mode: "autonomous", repo: "", created: began, messages: [], brief: {}, plan, approvals: {}, issues: {},
    doubles: {}, new_repos: {}, quick_text: { latest: title }, quick: { latest: { state: "ready", began, steps: [] } },
  };
  server.posts = () => server.calls.filter(({ method }) => method !== "GET");
  server.sent = (route) => server.posts().filter(({ url }) => url === `${base}${route}`).map(({ body }) => body);

  function create({ plan_sha256: sent, owner: to, name, private: closed, license, confirmed }) {
    const repo = `${to}/${name}`;
    if (sent !== hash || session.stage !== "approved") return [409, { error: "Approve the plan first." }];
    if (!confirmed) return [400, { error: "Confirm first." }];
    const begun = session.new_repos[repo];
    if (Object.keys(session.new_repos).length && (!begun || begun.private !== closed || begun.license !== license)) return [409, { error: "Another new repo is not finished." }];
    if (!begun) {
      if (server.repos.has(repo)) return [409, { error: `Choose another name: ${repo} exists already on GitHub.` }];
      server.repos.set(repo, { private: closed, license, issues: [] });
      server.created++;
      session.new_repos = { [repo]: { private: closed, license, id: 70 } };
    }
    if (server.stop === "files") return [409, { error: "Press “Go on” in a few seconds: the repo is there." }];
    Object.assign(session, { repo, new_repos: {} });
    return [200, { repo, private: closed, commit: "c" }];
  }

  function publish({ dry_run: dry, plan_sha256: sent, repo }) {
    if (sent !== hash || session.stage !== "approved" || repo !== session.repo) return [409, { error: "Approve the plan first." }];
    const at = server.repos.get(repo);
    const report = { dry_run: dry, repo, public: !at.private, doubles: [] };
    if (dry) return [200, report];
    for (const { key } of [...plan.epics, ...plan.tickets]) {
      if (session.issues[key]) continue;
      if (server.stop === "issues" && at.issues.length) return [502, { error: "GitHub broke." }];
      at.issues.push(key);
      session.issues = { ...session.issues, [key]: { repo, number: at.issues.length } };
    }
    session.stage = "published";
    return [200, report];
  }

  function answer(method, url, body) {
    if (url === "api/sessions") return [200, []];
    if (url === "api/health") return [200, { ok: true }];
    switch (`${method} ${url.slice(base.length)}`) {
      case "GET ": return [200, session];
      case "GET /quick": return [200, { ...session.quick.latest, target: session.repo ? { repo: session.repo, public: !server.repos.get(session.repo).private } : { repo: "" } }];
      case "GET /readiness": return [200, { plan, plan_sha256: hash, problems: [], waves: [["store", "send"]] }];
      case "GET /newrepo": return server.owner ? [200, { owner: server.owner }] : [503, { error: "Set IDEAMILL_GITHUB_TOKEN first." }];
      case "POST /approve":
        Object.assign(session, { stage: "approved", approvals: { [hash]: began } });
        return [200, session];
      case "POST /newrepo": return create(body);
      case "POST /publish": return publish(body);
    }
    return [404, { error: `No route ${method} ${url}` }];
  }
  server.fetch = async (url, { method, body } = {}) => {
    const read = body && JSON.parse(body);
    server.calls.push({ method, url, body: read });
    const [status, said] = answer(method, url, read);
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
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const page = { focused: null };
  page.root = parse(page);
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.text = (name) => (page.id(name)?.visible ? page.id(name).textContent : "");
  page.button = () => page.text("roadmap-create");
  page.press = async () => { page.id("roadmap-create").click(); await settle(); };
  page.links = () => page.id("roadmap-view").all().filter((e) => e.tag === "a").map((e) => e.href);
  page.fill = (field, value) => {
    const control = page.id(`roadmap-new-${field}`);
    assert.ok(control.visible, `${field} cannot be filled in`);
    control.value = value;
    control.fire("input");
  };
  const location = { pathname: "/", hash: `#/quick/${id}` };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : page.root; },
  };
  const window = { addEventListener() {}, matchMedia: () => ({ matches: false, addEventListener() {} }) };
  Object.assign(globalThis, { document, window, location, fetch: server.fetch });
  await import(`./app.mjs?quicknewrepo=${++loads}`);
  await settle();
  return page;
}

const routes = (server) => server.posts().map(({ url }) => url.slice(base.length));

test("quick new repo: the card proposes a name from the title and shows owner, readers and licence", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  assert.ok(page.id("roadmap-form").visible, "a repo that exists can be named too");
  assert.equal(page.id("roadmap-new-owner").value, "octocat");
  assert.equal(page.id("roadmap-new-name").value, "water-my-plants");
  assert.match(page.text("roadmap-new-about"), /private.*only people with access.*no licence/);
  assert.equal(page.button(), "Create the private repo octocat/water-my-plants and 3 issues in it");

  page.fill("name", "green");
  page.fill("visibility", "public");
  page.fill("license", "mit");
  assert.match(page.text("roadmap-new-about"), /everybody can read it.*MIT License/);
  assert.equal(page.button(), "Create the public repo octocat/green and 3 issues in it");
  page.fill("name", "no good");
  assert.equal(page.button(), "");
  assert.match(page.text("roadmap-new-hint"), /name of the repo/);
  assert.deepEqual(server.posts(), [], "nothing is approved or written before the press");
});

test("quick new repo: every title gives a name that is accepted", () => {
  for (const title of ["Water my plants!", "Übersicht für Köche", "植物", "", undefined, "...", "a/b.git", "x".repeat(200), "word ".repeat(40)]) {
    const name = nameFrom(title);
    assert.equal(nameProblem({ owner: "octo", name }), "", `${title} gives ${name}`);
    assert.ok(name.length <= 100 && !name.endsWith(".git"), name);
  }
  assert.equal(nameFrom("Übersicht für Köche"), "ubersicht-fur-koche");
});

test("quick new repo: without a known owner there is no button until the person writes one", async (t) => {
  const server = newServer({ owner: "" });
  const page = await open(t, server);
  assert.equal(page.button(), "");
  assert.match(page.text("roadmap-new-hint"), /IDEAMILL_GITHUB_TOKEN.*Write the owner/);
  page.fill("owner", "octo");
  assert.match(page.button(), /private repo octo\/water-my-plants/);
  assert.equal(page.text("roadmap-new-hint"), "");
});

test("quick new repo: one press creates the repo and every issue", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  page.id("roadmap-create").click();
  page.id("roadmap-create").click(); // a second press meanwhile does nothing
  await settle();
  assert.deepEqual(routes(server), ["/approve", "/newrepo", "/publish", "/publish"]);
  assert.deepEqual(server.sent("/publish").map(({ dry_run: dry }) => dry), [true, false]);
  assert.equal(server.created, 1);
  assert.deepEqual(server.repos.get("octocat/water-my-plants").issues.toSorted(), ["remind", "send", "store"]);
  assert.equal(page.links().length, 3);
  assert.ok(page.links().every((address) => address.startsWith("https://github.com/octocat/water-my-plants/issues/")));
  assert.equal(page.button(), "");
  assert.equal(page.id("roadmap-new").visible, false);
  assert.match(page.text("roadmap-target"), /octocat\/water-my-plants/);
});

test("quick new repo: private without a licence is the default", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  await page.press();
  const [sent] = server.sent("/newrepo");
  assert.equal(sent.private, true);
  assert.equal(sent.license, "");
  assert.equal(server.repos.get("octocat/water-my-plants").private, true);
});

test("quick new repo: what the person chose is created, and a public one is not asked about again", async (t) => {
  const server = newServer();
  const page = await open(t, server);
  page.fill("owner", "octo");
  page.fill("visibility", "public");
  page.fill("license", "mit");
  await page.press();
  const made = server.repos.get("octo/water-my-plants");
  assert.equal(made.private, false);
  assert.equal(made.license, "mit");
  assert.equal(made.issues.length, 3);
});

test("quick new repo: a taken name asks for another one", async (t) => {
  const server = newServer({ taken: ["octocat/water-my-plants"] });
  const page = await open(t, server);
  await page.press();
  assert.match(page.text("roadmap-problem"), /Choose another name: octocat\/water-my-plants exists/);
  assert.equal(page.focused, page.id("roadmap-new-name"));
  assert.deepEqual(routes(server), ["/approve", "/newrepo"], "nothing is published");
  assert.equal(server.created, 0);
  assert.deepEqual(server.repos.get("octocat/water-my-plants").issues, []);

  page.fill("name", "my-plants");
  assert.equal(page.button(), "Create the private repo octocat/my-plants and 3 issues in it");
  await page.press();
  assert.equal(page.text("roadmap-problem"), "");
  assert.equal(server.repos.get("octocat/my-plants").issues.length, 3);
  assert.deepEqual(server.repos.get("octocat/water-my-plants").issues, []);
});

test("quick new repo: after a break the same button goes on with the same repo", async (t) => {
  for (const reload of [false, true]) {
    const server = newServer();
    server.stop = "files";
    let page = await open(t, server);
    page.fill("name", "green");
    page.fill("license", "mit");
    const name = page.button();
    await page.press();
    assert.match(page.text("roadmap-problem"), /the button below/);
    if (reload) page = await open(t, server);
    assert.equal(page.button(), name);
    assert.equal(page.id("roadmap-new-name").visible, false, "its values are fixed");
    assert.match(page.text("roadmap-new-about"), /octocat\/green was begun.*not created twice/);

    server.stop = "issues"; // the next press finishes the repo and breaks later
    await page.press();
    assert.equal(server.repos.get("octocat/green").issues.length, 1);
    if (reload) page = await open(t, server);
    assert.equal(page.button(), "Create the other 2 issues in octocat/green");
    server.stop = "";
    await page.press();
    assert.equal(server.created, 1, "no second repo");
    assert.deepEqual([...server.repos.keys()], ["octocat/green"]);
    assert.equal(new Set(server.repos.get("octocat/green").issues).size, 3);
    assert.equal(server.repos.get("octocat/green").issues.length, 3);
    const [first, second] = server.sent("/newrepo");
    assert.deepEqual(second, first);
  }
});
