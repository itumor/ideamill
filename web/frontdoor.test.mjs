// Runs the real page as a browser opens it: all scripts of index.html in their order, against a small document, an address with
// its history and a server written here. Nothing here needs a network, a model or a microphone.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const scripts = [...html.matchAll(/<script type="module" src="([^"]+)"><\/script>/g)].map(([, src]) => src);
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, {
      page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, style: {},
      value: "", className: "", scrollTop: 0, clientHeight: 400, writes: 0,
    });
  }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  set innerHTML(_) { assert.fail("text must not become HTML"); }
  insertAdjacentHTML() { assert.fail("text must not become HTML"); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
  get href() { return this.getAttribute("href"); }
  set href(value) { this.setAttribute("href", value); }
  get scrollHeight() { return 100 * this.all().filter((e) => e.tag === "li").length; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) {
    this.writes++;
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
    if (!this.parent) return;
    this.parent.childNodes = this.parent.childNodes.filter((n) => n !== this);
    this.parent = null;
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
  get native() { return ["button", "input", "textarea", "select"].includes(this.tag) || (this.tag === "a" && this.attributes.has("href")); }
  get tabbable() { return this.visible && !this.attributes.has("disabled") && (this.native ? this.getAttribute("tabindex") !== "-1" : this.getAttribute("tabindex") === "0"); }
  get name() {
    const label = this.getAttribute("aria-label");
    if (label) return label;
    if (!["input", "textarea", "select"].includes(this.tag)) return this.textContent;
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
    assert.ok(this.visible, `${this.name} cannot be clicked`);
    this.focus();
    if (!this.fire("click")) return;
    if (this.tag === "a") this.page.location.hash = this.href;
    if (this.tag === "button" && this.getAttribute("type") === "submit") assert.equal(this.closest("form").fire("submit"), false, "the form would leave the page");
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
  return root;
}

const id = "0123456789abcdef";

// The server has one session, which is also a Quick start that ended.
function answer(url) {
  const session = {
    id, title: "A shop", stage: "interview", mode: "autonomous", created: "2027-01-01T00:00:00Z", messages: [{ role: "person", text: "A shop for plants" }],
    quick_text: { latest: "A shop for plants" }, quick: {},
  };
  const run = { state: "stopped", reason: "You stopped it.", began: session.created, steps: [] };
  if (url === "api/sessions") return [200, [{ id, title: session.title, created: session.created, quick_state: run.state }]];
  if (url === `api/sessions/${id}`) return [200, session];
  if (url === `api/sessions/${id}/quick`) return [200, run];
  if (url === `api/sessions/${id}/step`) return [200, { running: false, name: "", problem: "" }];
  if (url === "api/backlog") return [200, { proposals: [], repos: [], problems: [] }];
  if (url === "api/lessons") return [200, { lessons: [], problems: [] }];
  if (url === "api/health") return [200, { ok: true, speech: false, llm: "fake" }];
  return [404, { error: `${url} is not there.` }];
}

let loads = 0;

// open loads the page at an address with this hash. page.entries is the history of the tab.
async function open(hash) {
  const page = { focused: null, changed: [], entries: [hash] };
  page.root = parse(page);
  page.body = page.root.all().find((e) => e.tag === "body");
  page.location = {
    pathname: "/",
    get hash() { return page.entries.at(-1); },
    set hash(value) {
      if (value === page.entries.at(-1)) return;
      page.entries.push(value);
      setImmediate(() => page.changed.forEach((listener) => listener()));
    },
  };
  page.id = (name) => page.root.all().find((e) => e.getAttribute("id") === name) ?? null;
  page.active = () => (page.focused?.visible ? page.focused : page.body);
  page.link = (within, name) => {
    const found = within.all().filter((e) => e.tag === "a" && e.visible && e.textContent === name);
    assert.equal(found.length, 1, `there are ${found.length} links ${name}`);
    return found[0];
  };
  page.go = async (link) => {
    link.click();
    await settle();
  };
  const document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag), addEventListener() {}, get activeElement() { return page.active(); },
  };
  const window = {
    addEventListener: (type, listener) => { if (type === "hashchange") page.changed.push(listener); },
    matchMedia: () => ({ matches: false, addEventListener() {} }),
  };
  const history = { replaceState: (_, __, to) => { page.entries[page.entries.length - 1] = to; } }; // no event, as in a browser
  const localStorage = { getItem: () => null, setItem() {} };
  const MutationObserver = class { observe() {} };
  const fetch = async (url) => {
    const [status, body] = answer(url);
    return { ok: status < 400, status, json: async () => structuredClone(body) };
  };
  Object.assign(globalThis, { document, window, location: page.location, history, localStorage, MutationObserver, fetch });
  loads++;
  for (const script of scripts) await import(`./${script}?front=${loads}`);
  await settle();
  return page;
}

async function settle() {
  for (let i = 0; i < 15; i++) await new Promise(setImmediate);
}

test("front door: no hash opens the field of Quick start with the focus", async () => {
  const page = await open("");
  assert.equal(page.id("quick").visible, true);
  assert.equal(page.id("welcome").visible, false);
  assert.equal(page.active(), page.id("quick-text"));
  assert.deepEqual(page.entries, ["#/quick"], "the way back does not stop at the address without a hash");

  // The same when somebody takes the hash away while the page is open.
  await page.go(page.link(page.id("quick-side"), "Step by step"));
  assert.equal(page.id("quick").visible, false);
  page.location.hash = "";
  await settle();
  assert.equal(page.active(), page.id("quick-text"));
  assert.deepEqual(page.entries, ["#/quick", "#/", "#/quick"]);
});

test("front door: the address of a session shows its page as before", async () => {
  const page = await open(`#/s/${id}`);
  assert.deepEqual(page.entries, [`#/s/${id}`]);
  assert.equal(page.id("session").visible, true);
  assert.equal(page.id("session-title").textContent, "A shop");
  assert.equal(page.id("quick").visible, false);
  assert.equal(page.id("problem").textContent, "");

  const welcome = await open("#/");
  assert.deepEqual(welcome.entries, ["#/"]);
  assert.equal(welcome.id("welcome").visible, true);
  assert.equal(welcome.id("new-idea").visible, true);
});

test("front door: both side bars lead to the other view, the backlog and the rules", async () => {
  const page = await open("");
  const side = page.id("quick-side");
  const nav = page.root.all().find((e) => e.tag === "nav");
  for (const [name, part] of [["Backlog", "backlog"], ["Rules", "lessons"], ["Step by step", "welcome"]]) {
    await page.go(page.link(side, name));
    assert.equal(page.id(part).visible, true, `${name} of Quick start`);
    assert.equal(page.id("quick").visible, false);
    await page.go(page.link(nav, "Quick start"));
    assert.equal(page.active(), page.id("quick-text"), "one click leads back");
  }
  await page.go(page.link(side, "Step by step"));
  for (const [name, part] of [["Backlog", "backlog"], ["Rules", "lessons"]]) {
    await page.go(page.link(nav, name));
    assert.equal(page.id(part).visible, true, `${name} of the step by step way`);
  }

  // Where the side bar is closed, the link beside the title leads there too.
  await page.go(page.link(nav, "Quick start"));
  page.id("quick-toggle").click();
  await page.go(page.link(page.id("quick"), "Step by step"));
  assert.equal(page.id("welcome").visible, true);

  // Each Quick start can be opened step by step.
  const chat = await open(`#/quick/${id}`);
  await chat.go(chat.link(chat.id("quick"), "Details"));
  assert.equal(chat.location.hash, `#/s/${id}`);
  assert.equal(chat.id("session").visible, true);
  assert.equal(chat.id("session-title").textContent, "A shop");
});
