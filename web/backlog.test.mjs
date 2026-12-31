// Runs the real page, index.html with app.mjs and backlog.mjs, against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { everyRepo, filtered, noRepo, reposOf, sorted } from "./backlog.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "" });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get lastElementChild() { return this.children.at(-1) ?? null; }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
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
  contains(other) {
    for (let e = other; e; e = e.parent) if (e === this) return true;
    return false;
  }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  get visible() {
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return true;
  }
  focus() { if (this.visible) this.page.focused = this; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click");
    if (this.getAttribute("type") !== "submit") return;
    let form = this;
    while (form.tag !== "form") form = form.parent;
    assert.equal(form.fire("submit"), false, "the form would leave the page");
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
  // A list has the value of its chosen option, as in a browser.
  for (const list of root.all().filter((e) => e.tag === "select")) {
    const options = list.children;
    list.value = (options.find((e) => e.attributes.has("selected")) ?? options[0])?.getAttribute("value") ?? "";
  }
  return root;
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

const proposal = (id, more = {}) => ({
  id, session: "s-old", session_title: "Plants", repo: "ann/plants", kind: "repair", title: `Step ${id}`, reason: "It is late.",
  use: "It is on time.", size: "small", state: "proposed", look: 1, sources: [{ kind: "feedback", id: "F1", text: "The mail is <b>late</b>" }], ...more,
});

let loads = 0;

// open loads the page at hash with these proposals on the server.
async function open(proposals, hash = "#/backlog") {
  const page = { focused: null, calls: [], changed: [], proposals, error: null, found: [] };
  const sessions = [{ id: "s-old", title: "Plants", stage: "published", mode: "guided", created: "2026-01-01T00:00:00Z", messages: [] }];
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.titles = () => page.id("backlog-list").children.map((item) => item.children[0].textContent);
  page.button = (name) => page.id("backlog-list").all().find((e) => e.tag === "button" && e.getAttribute("aria-label") === name) ?? null;
  page.choose = (id, value) => {
    page.id(id).value = value;
    page.id(id).fire("change");
  };
  page.location = {
    pathname: "/",
    get hash() { return hash; },
    set hash(value) {
      hash = value;
      setImmediate(() => page.changed.forEach((listener) => listener()));
    },
  };
  function answer(method, url, body) {
    const [, id, decision] = /^api\/backlog\/(.+)\/(.+)$/.exec(url) ?? [];
    if (id) {
      const states = { accept: "accepted", reject: "rejected", later: "later", back: "proposed" };
      const one = page.proposals.find((p) => p.id === id);
      Object.assign(one, { state: states[decision], why: body.reason });
      if (decision === "accept") {
        one.started = "s-new";
        const { session, title, reason, use, sources } = one;
        sessions.unshift({ id: "s-new", title, stage: "interview", mode: "assisted", created: "2026-01-02T00:00:00Z", messages: [], start: { [id]: { session, title, reason, use, sources } } });
      }
      return one;
    }
    if (url === "api/backlog") {
      if (method === "POST") page.proposals.push(...page.found.splice(0));
      return { proposals: page.proposals };
    }
    if (url === "api/sessions") return sessions;
    return sessions.find((one) => url === `api/sessions/${one.id}`);
  }
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.document = document;
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") page.changed.push(listener); } };
  const fetch = async (url, { method, body }) => {
    const sent = body && JSON.parse(body);
    page.calls.push([`${method} ${url}`, sent]);
    if (page.error) return Response.json({ error: page.error.text }, { status: page.error.status });
    return Response.json(answer(method, url, sent));
  };
  Object.assign(globalThis, { document, window, location: page.location, fetch });
  await import(`./app.mjs?backlog=${++loads}`);
  await settle();
  page.posts = () => page.calls.filter(([call]) => call.startsWith("POST"));
  return page;
}

test("sorted puts the most useful first, and by size the smallest", () => {
  const list = [proposal("a", { size: "large" }), proposal("b"), proposal("c", { look: 2, size: "medium" }), proposal("d", { look: 2 })];
  const ids = (by) => sorted(list, by).map(({ id }) => id).join("");
  assert.equal(ids("use"), "cdab");
  assert.equal(ids("size"), "dbca");
  assert.equal(list.map(({ id }) => id).join(""), "abcd", "the given list is changed");
});

test("filtered takes one repo and one state", () => {
  const list = [proposal("a"), proposal("b", { repo: "" }), proposal("c", { repo: "ann/shop", state: "rejected" })];
  const ids = (repo, state) => filtered(list, repo, state).map(({ id }) => id).join("");
  assert.equal(ids(everyRepo, "all"), "abc");
  assert.equal(ids(everyRepo, "proposed"), "ab");
  assert.equal(ids("ann/shop", "all"), "c");
  assert.equal(ids(noRepo, "all"), "b");
  assert.deepEqual(reposOf(list).map(([value]) => value), [everyRepo, "ann/plants", "ann/shop", noRepo]);
});

test("the link opens the backlog, and nothing asks for it before", async () => {
  const page = await open([proposal("a")], "");
  assert.equal(page.id("welcome").visible, true);
  assert.equal(page.id("backlog").visible, false);
  assert.ok(!page.calls.some(([call]) => call.includes("backlog")));

  page.location.hash = page.id("backlog-link").href;
  await settle();
  assert.equal(page.id("backlog").visible, true);
  assert.equal(page.id("welcome").visible, false);
  assert.equal(page.id("backlog-link").getAttribute("aria-current"), "page");
  assert.equal(page.focused, page.id("backlog-title"));
  assert.match(page.document.title, /Backlog/);
  assert.match(page.text("backlog-list"), /The mail is <b>late<\/b>/);

  page.location.hash = "#/s/s-old";
  await settle();
  assert.equal(page.id("backlog").visible, false);
  assert.equal(page.id("session").visible, true);
  assert.equal(page.id("start").visible, false, "a session without a proposal shows none");
});

test("the page sorts and filters", async () => {
  const page = await open([proposal("a", { size: "large" }), proposal("b", { repo: "ann/shop" }), proposal("c", { state: "later" })]);
  assert.deepEqual(page.titles(), ["Step a", "Step b"]);
  page.choose("backlog-sort", "size");
  assert.deepEqual(page.titles(), ["Step b", "Step a"]);
  page.choose("backlog-repo", "ann/plants");
  assert.deepEqual(page.titles(), ["Step a"]);
  page.choose("backlog-state", "later");
  assert.deepEqual(page.titles(), ["Step c"]);
  page.choose("backlog-state", "accepted");
  assert.deepEqual(page.titles(), []);
  assert.equal(page.id("backlog-none").visible, true);
});

test("a double click on Accept sends one call and opens the new session", async () => {
  const page = await open([proposal("a")]);
  const accept = page.button("Accept: Step a");
  accept.click();
  assert.equal(accept.getAttribute("aria-disabled"), "true");
  accept.click();
  await settle();
  assert.deepEqual(page.posts(), [["POST api/backlog/a/accept", {}]]);
  assert.equal(page.location.hash, "#/s/s-new");
  assert.equal(page.text("session-title"), "Step a");
  assert.equal(page.id("start").visible, true);
  assert.match(page.text("start-view"), /It is late\..*It is on time\..*The mail is <b>late<\/b>/);
  assert.equal(page.text("messages"), "", "the proposal is no message");
  assert.ok(page.id("sessions").children.some((item) => item.textContent.includes("Step a")), "the list has the new session");

  page.location.hash = "#/backlog";
  await settle();
  page.choose("backlog-state", "accepted");
  assert.ok(page.id("backlog-list").all().some((e) => e.href === "#/s/s-new"), "the accepted one leads to its session");
  assert.equal(page.button("Accept: Step a"), null);
});

test("a rejection needs a reason, stays findable and can be taken back", async () => {
  const page = await open([proposal("a")]);
  page.button("Reject: Step a").click();
  const reason = page.id("backlog-reason");
  assert.equal(page.focused, reason);
  page.button("Reject with this reason: Step a").click();
  await settle();
  assert.deepEqual(page.posts(), []);
  assert.match(page.text("backlog-problem"), /why/);

  reason.value = " Too dear ";
  reason.fire("input");
  page.choose("backlog-sort", "size"); // draws the list again
  assert.equal(page.id("backlog-reason").value, " Too dear ", "the typed reason is kept");
  page.button("Reject with this reason: Step a").click();
  await settle();
  assert.deepEqual(page.posts(), [["POST api/backlog/a/reject", { reason: "Too dear" }]]);
  assert.deepEqual(page.titles(), []);
  assert.match(page.text("backlog-working"), /rejected/);
  assert.equal(page.focused, page.id("backlog-title"), "the focus is not lost");

  page.choose("backlog-state", "rejected");
  assert.match(page.text("backlog-list"), /Rejected because: Too dear/);
  page.button("Take back: Step a").click();
  await settle();
  page.choose("backlog-state", "proposed");
  assert.deepEqual(page.titles(), ["Step a"]);
});

test("a proposal can be put off and found again", async () => {
  const page = await open([proposal("a")]);
  page.button("Put off: Step a").click();
  await settle();
  assert.deepEqual(page.posts(), [["POST api/backlog/a/later", {}]]);
  assert.deepEqual(page.titles(), []);
  page.choose("backlog-state", "later");
  assert.ok(page.button("Accept: Step a"));
  assert.ok(page.button("Take back: Step a"));
});

test("a look shows what is new, once", async () => {
  const page = await open([]);
  assert.match(page.text("backlog-none"), /No proposal/);
  page.found = [proposal("a"), proposal("b")];
  page.id("backlog-look").click();
  assert.match(page.text("backlog-working"), /is looking/);
  page.id("backlog-look").click();
  await settle();
  assert.equal(page.posts().length, 1);
  assert.deepEqual(page.titles(), ["Step a", "Step b"]);
  assert.equal(page.text("backlog-working"), "2 new proposals.");
  page.id("backlog-look").click();
  await settle();
  assert.match(page.text("backlog-working"), /nothing new/);
});

test("an error is told and changes nothing", async () => {
  const page = await open([proposal("a")]);
  page.error = { status: 409, text: "Take the proposal back first: it is rejected." };
  page.button("Accept: Step a").click();
  await settle();
  assert.match(page.text("backlog-problem"), /Take the proposal back first/);
  assert.deepEqual(page.titles(), ["Step a"]);
  assert.equal(page.location.hash, "#/backlog");
  assert.equal(page.button("Accept: Step a").getAttribute("aria-disabled"), null);
});
