// Runs the real page, index.html with app.mjs, against a small document, location and
// server written here. They know only what the page uses.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "" });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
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
  closest(tag) {
    for (let e = this; e; e = e.parent) if (e.tag === tag) return e;
    return null;
  }
  get visible() {
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return true;
  }
  get native() { return ["button", "input"].includes(this.tag) || (this.tag === "a" && this.attributes.has("href")); }
  get tabbable() { return this.native && this.visible && !this.attributes.has("disabled") && this.getAttribute("tabindex") !== "-1"; }
  get name() {
    if (this.tag !== "input") return this.textContent;
    return this.page.root.all().find((e) => e.tag === "label" && e.getAttribute("for") === this.getAttribute("id"))?.textContent ?? "";
  }
  focus() { if (this.visible && (this.native || this.attributes.has("tabindex"))) this.page.focused = this; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
  click() {
    if (!this.fire("click")) return;
    if (this.tag === "a") this.page.location.hash = this.href;
    if (this.tag === "button" && this.getAttribute("type") !== "button") this.closest("form")?.submit();
  }
  submit() {
    const invalid = this.all().find((e) => e.attributes.has("required") && e.value === "");
    if (invalid) invalid.focus();
    else assert.equal(this.fire("submit"), false, "the form would leave the page");
  }
}

function parse(page) {
  const root = new Element(page, "#document");
  let at = root;
  for (const [, close, tag, attributes, text] of html.matchAll(/<(\/?)([a-z][a-z0-9]*)([^>]*)>|([^<]+)/g)) {
    if (text !== undefined) {
      if (text.trim()) at.append(text.trim());
    } else if (close) {
      assert.equal(at.tag, tag, "index.html is not well formed");
      at = at.parent;
    } else {
      const element = new Element(page, tag);
      for (const [, name, value] of attributes.matchAll(/([a-z-]+)(?:="([^"]*)")?/g)) element.setAttribute(name, value ?? "");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  assert.equal(at, root, "index.html is not well formed");
  return root;
}

// A server that outlives the page, as the real one does.
function newBackend() {
  const sessions = new Map();
  const calls = [];
  const backend = {
    sessions,
    calls,
    down: false,
    gate: null, // answers wait for it
    add(title, more = {}) {
      const n = sessions.size + 1;
      const session = { id: n.toString(16).padStart(16, "0"), title, stage: "interview", mode: "guided", created: new Date(Date.UTC(2026, 0, n)).toISOString(), messages: [], ...more };
      sessions.set(session.id, session);
      return session;
    },
    async fetch(url, { method, body } = {}) {
      calls.push(`${method} ${url}`);
      const [status, answer] = backend.answer(url, method, body && JSON.parse(body));
      const sent = JSON.stringify(answer);
      if (backend.gate) await backend.gate;
      if (backend.down) throw new TypeError("Failed to fetch");
      return { ok: status < 400, status, json: async () => JSON.parse(sent) };
    },
    answer(url, method, body) {
      if (url === "api/sessions") {
        if (method === "POST") return [201, backend.add(body.title.trim())];
        return [200, [...sessions.values()].reverse().map(({ messages, ...entry }) => entry)];
      }
      const session = sessions.get(url.replace(/^api\/sessions\//, ""));
      if (!session) return [404, { error: "Choose a session from the list." }];
      if (method === "PATCH") Object.assign(session, body);
      return [200, session];
    },
  };
  return backend;
}

let loads = 0;

// load opens the page as a browser does; calling it again is a reload.
async function load(backend, hash = "", pathname = "/") {
  const page = { focused: null };
  page.root = parse(page);
  page.body = page.root.all().find((e) => e.tag === "body");
  page.location = {
    pathname,
    get hash() { return hash; },
    set hash(value) {
      if (value === hash) return;
      hash = value;
      setImmediate(() => page.changed.forEach((listener) => listener()));
    },
  };
  page.changed = [];
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  // What is removed or hidden loses the focus.
  page.active = () => (page.focused?.visible ? page.focused : page.body);
  page.titles = () => page.id("sessions").children.map((item) => item.children[0].children[0].textContent);
  page.current = () => page.id("sessions").all().filter((e) => e.getAttribute("aria-current") === "page").map((e) => e.children[0].textContent);
  page.press = (key) => {
    const at = page.active();
    if (key === "Tab") {
      const stops = page.root.all();
      page.focused = stops.slice(stops.indexOf(at) + 1).find((e) => e.tabbable) ?? null;
      return;
    }
    if (!at.fire("keydown", { key })) return;
    if (at.tag === "button" && (key === "Enter" || key === " ")) at.click();
    if (at.tag === "a" && key === "Enter") at.click();
    if (at.tag === "input" && key === "Enter") at.closest("form").all().find((e) => e.getAttribute("type") === "submit").click();
  };
  // tabTo presses Tab until the control with that name has the focus.
  page.tabTo = (name) => {
    for (let i = 0; i < 100; i++) {
      page.press("Tab");
      if (page.active().name.startsWith(name)) return;
    }
    assert.fail(`the Tab key does not reach ${name}`);
  };

  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.active(); },
  };
  page.document = document;
  const window = { addEventListener: (type, listener) => { if (type === "hashchange") page.changed.push(listener); } };
  Object.assign(globalThis, { document, window, location: page.location, fetch: backend.fetch });
  await import(`./app.mjs?load=${++loads}`);
  await settle();
  return page;
}

// settle lets everything run that is ready. Nothing in this file waits for a clock.
async function settle() {
  for (let i = 0; i < 10; i++) await new Promise(setImmediate);
}

test("a person creates, renames and archives a session", async () => {
  const backend = newBackend();
  const page = await load(backend);
  assert.equal(page.id("empty").visible, true);

  page.id("new-idea").click();
  page.id("new-name").value = "A shop";
  page.id("new-form").submit();
  page.id("new-form").submit(); // a double click makes one session
  await settle();
  const [session] = backend.sessions.values();
  assert.equal(backend.sessions.size, 1);
  assert.equal(page.location.hash, `#/s/${session.id}`);
  assert.deepEqual(page.titles(), ["A shop"]);
  assert.deepEqual(page.current(), ["A shop"]);
  assert.equal(page.id("empty").visible, false);
  assert.equal(page.id("new-form").visible, false);
  assert.equal(page.id("session-title").textContent, "A shop");

  page.id("rename-name").value = "A <b>market</b>";
  page.id("rename-form").submit();
  await settle();
  assert.equal(session.title, "A <b>market</b>");
  assert.deepEqual(page.titles(), ["A <b>market</b>"]);
  assert.equal(page.id("session-title").textContent, "A <b>market</b>");
  assert.match(page.document.title, /market/);

  page.id("rename-name").value = "half a na";
  page.id("archive").click();
  await settle();
  assert.equal(session.archived, true);
  assert.deepEqual(page.titles(), []);
  assert.equal(page.id("session-archived").visible, true);
  assert.equal(page.id("rename-name").value, "half a na", "typed text is kept");

  page.id("archive").click();
  await settle();
  assert.equal(session.archived, false);
  assert.deepEqual(page.titles(), ["A <b>market</b>"]);
});

test("a reload opens the same session", async () => {
  const backend = newBackend();
  backend.add("old");
  const wanted = backend.add("wanted");
  backend.add("new");
  const page = await load(backend);
  assert.equal(page.id("welcome").visible, true);
  page.id("sessions").all().find((e) => e.dataset.id === wanted.id).click();
  await settle();
  assert.equal(page.id("session-title").textContent, "wanted");

  for (const archived of [false, true]) {
    wanted.archived = archived; // an archived one stays reachable
    const again = await load(backend, page.location.hash);
    assert.equal(again.id("session-title").textContent, "wanted");
    assert.equal(again.id("session").visible, true);
    assert.equal(again.id("welcome").visible, false);
    assert.deepEqual(again.current(), archived ? [] : ["wanted"]);
  }
});

test("every action works with the keyboard alone", async () => {
  const backend = newBackend();
  backend.add("first");
  const page = await load(backend);

  page.tabTo("New idea");
  page.press("Enter");
  assert.equal(page.active(), page.id("new-name"));
  page.press("Escape");
  assert.equal(page.active(), page.id("new-idea"));
  assert.equal(page.id("new-form").visible, false);

  page.press(" ");
  page.active().value = "second";
  page.press("Enter");
  await settle();
  assert.deepEqual(page.titles(), ["second", "first"]);
  assert.equal(page.active(), page.id("session-title"), "the new session has the focus");

  page.focused = null; // from the top of the page
  page.tabTo("first");
  page.press("Enter");
  await settle();
  assert.equal(page.active(), page.id("session-title"));
  assert.equal(page.active().textContent, "first");

  page.tabTo("Name");
  page.active().value = "renamed";
  page.press("Enter");
  await settle();
  assert.deepEqual(page.titles(), ["second", "renamed"]);
  assert.equal(page.active(), page.id("rename-name"), "the focus stays in the field");

  page.tabTo("Archive");
  page.press("Enter");
  await settle();
  assert.deepEqual(page.titles(), ["second"]);
  assert.equal(page.active(), page.id("archive"), "the focus stays on the button");
  assert.equal(page.active().name, "Bring back");
  page.press(" ");
  await settle();
  assert.deepEqual(page.titles(), ["second", "renamed"]);

  page.id("new-form").hidden = false;
  for (const control of page.root.all().filter((e) => e.native)) assert.notEqual(control.name.trim(), "", "a control has no name");
});

test("drawing the list again keeps the focus in it", async () => {
  const backend = newBackend();
  const first = backend.add("first");
  backend.add("second");
  const page = await load(backend, `#/s/${first.id}`);
  for (const [name, focused] of [["Rename", "first"], ["Archive", "New idea"]]) {
    page.root.all().find((e) => e.tag === "button" && e.name === name).click();
    page.focused = page.id("sessions").all().find((e) => e.dataset.id === first.id); // before the answer comes
    await settle();
    assert.ok(page.active().name.startsWith(focused), `after ${name} the focus is on ${page.active().name || "nothing"}`);
  }
});

test("a slow answer does not replace a newer choice", async () => {
  const backend = newBackend();
  const slow = backend.add("slow");
  const quick = backend.add("quick");
  const page = await load(backend);
  let release;
  backend.gate = new Promise((resolve) => { release = resolve; });
  page.location.hash = `#/s/${slow.id}`;
  await settle();
  backend.gate = null;
  page.location.hash = `#/s/${quick.id}`;
  await settle();
  release();
  await settle();
  assert.equal(page.id("session-title").textContent, "quick");
});

test("the bare file asks for the program and calls nothing", async () => {
  const backend = newBackend();
  const { id } = backend.add("one");
  for (const hash of ["", `#/s/${id}`]) {
    const page = await load(backend, hash, "/web/index.html");
    assert.match(page.id("problem").textContent, /Start Ideamill/);
    assert.equal(page.id("empty").visible, false);
  }
  assert.deepEqual(backend.calls, []);
  await load(backend, "", "/below/"); // the program behind another folder
  assert.deepEqual(backend.calls, ["GET api/sessions"]);
});

test("the page says what went wrong", async () => {
  const backend = newBackend();
  backend.add("one");
  const page = await load(backend, "#/s/ffffffffffffffff");
  assert.match(page.id("problem").textContent, /Choose a session/);
  assert.equal(page.id("welcome").visible, true);
  assert.deepEqual(page.titles(), ["one"]);

  backend.down = true;
  page.id("new-idea").click();
  page.id("new-name").value = "kept";
  page.id("new-form").submit();
  await settle();
  assert.match(page.id("problem").textContent, /does not answer/);
  assert.equal(page.id("new-name").value, "kept");

  const offline = await load(backend);
  assert.match(offline.id("problem").textContent, /does not answer/);
  assert.equal(offline.id("empty").visible, false, "an unknown list is not an empty one");
});
