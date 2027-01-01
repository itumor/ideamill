// Runs the real page, index.html with app.mjs and quickpage.mjs, against a small document, a server and a clock that the
// tests move. Nothing here needs a network or a model.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const css = readFileSync(new URL("app.css", import.meta.url), "utf8");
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

const time = (n) => new Date(Date.UTC(2027, 0, 1, 0, n)).toISOString();
const done = (name, says) => ({ name, began: time(1), ended: time(2), says });
const works = (name) => ({ name, began: time(2), says: "" });
const waits = (name) => ({ name, says: "" });
const running = (...steps) => ({ state: "running", began: time(1), steps });

// A server that outlives the page, as the real one does. A test sets how far the run is.
function newBackend() {
  const sessions = new Map();
  const calls = [];
  const backend = {
    sessions,
    calls,
    refuse: null, // [status, sentence] for the next start
    gates: new Map(), // "METHOD url" -> a promise that the answer waits for
    add(title, more = {}) {
      const n = sessions.size + 1;
      const session = { id: n.toString(16).padStart(16, "0"), title, stage: "interview", mode: "autonomous", created: time(n), messages: [], quick_text: {}, quick: {}, ...more };
      sessions.set(session.id, session);
      return session;
    },
    chat(title, run, more) {
      return backend.add(title, { quick: { latest: run }, quick_text: { latest: title }, ...more });
    },
    count: (call) => calls.filter((one) => one.startsWith(call)).length,
    async fetch(url, { method, body } = {}) {
      const call = `${method} ${url}`;
      calls.push(body ? `${call} ${body}` : call);
      const [status, answer] = backend.answer(url, method, body && JSON.parse(body));
      const sent = JSON.stringify(answer);
      await backend.gates.get(call);
      return { ok: status < 400, status, json: async () => JSON.parse(sent) };
    },
    answer(url, method, body) {
      if (url === "api/sessions") {
        if (method === "POST") return [201, backend.add(body.title)];
        return [200, [...sessions.values()].map(({ messages, quick, quick_text, plan, ...entry }) => ({ ...entry, ...(quick.latest ? { quick_state: quick.latest.state } : {}) }))];
      }
      const [, id, rest = ""] = /^api\/sessions\/([^/]+)(.*)$/.exec(url) ?? [];
      const session = sessions.get(id);
      if (!session) return [404, { error: "Choose a session from the list." }];
      if (rest === "/quick" && method === "POST") {
        if (backend.refuse) {
          const [status, error] = backend.refuse;
          backend.refuse = null;
          return [status, { error }];
        }
        if (body.text) session.quick_text = { latest: body.text };
        const before = body.text ? [] : session.quick.latest.steps.filter((one) => one.ended && one.says !== "Cut.");
        session.quick = { latest: running(...before, before.length ? works("plan") : works("interview")) };
        return [202, session.quick.latest];
      }
      if (rest === "/quick/stop") {
        session.quick.latest = { ...session.quick.latest, state: "stopped", reason: "Let the run go on: you stopped it.", steps: session.quick.latest.steps.map((one) => (one.began && !one.ended ? done(one.name, "Cut.") : one)) };
      }
      if (rest.startsWith("/quick")) return [200, session.quick.latest ?? { state: "", steps: [] }];
      if (method === "PATCH") Object.assign(session, body);
      return [200, session];
    },
  };
  return backend;
}

let loads = 0;

// load opens the page as a browser does; calling it again is a reload. The timers of the page before are gone.
async function load(t, backend, hash = "#/quick", { width = 1200 } = {}) {
  t.mock.timers.reset();
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const page = { focused: null, changed: [], mediaChanged: [] };
  page.root = parse(page);
  page.body = page.root.all().find((e) => e.tag === "body");
  page.location = {
    pathname: "/",
    get hash() { return hash; },
    set hash(value) {
      if (value === hash) return;
      hash = value;
      setImmediate(() => page.changed.forEach((listener) => listener()));
    },
  };
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.active = () => (page.focused?.visible ? page.focused : page.body);
  page.lines = () => page.id("quick-lines").children;
  page.texts = () => page.lines().map((e) => e.textContent);
  page.chats = () => page.id("quick-chats").children.map((item) => item.children[0]);
  page.press = (key, more = {}) => page.active().fire("keydown", { key, shiftKey: false, ...more });
  page.type = (text) => {
    page.id("quick-text").value = text;
    page.id("quick-text").fire("input");
  };
  page.tick = async () => {
    t.mock.timers.tick(2000);
    await settle();
  };
  const document = { title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag), get activeElement() { return page.active(); } };
  const window = {
    addEventListener: (type, listener) => { if (type === "hashchange") page.changed.push(listener); },
    matchMedia: (query) => {
      const limit = Number(/max-width: ([\d.]+)rem/.exec(query)[1]) * 16;
      return { get matches() { return width <= limit; }, addEventListener: (_, listener) => page.mediaChanged.push(listener) };
    },
  };
  page.resize = (to) => {
    width = to;
    page.mediaChanged.forEach((listener) => listener());
  };
  Object.assign(globalThis, { document, window, location: page.location, fetch: backend.fetch });
  await import(`./app.mjs?quick=${++loads}`);
  await settle();
  return page;
}

async function settle() {
  for (let i = 0; i < 15; i++) await new Promise(setImmediate);
}

test("quick: enter creates a session and starts its run", async (t) => {
  const backend = newBackend();
  const page = await load(t, backend);
  assert.equal(page.id("quick").visible, true);
  assert.equal(page.id("quick-question").visible, true);
  assert.equal(page.id("quick-question").textContent, "What do you want to build?");
  assert.equal(page.active(), page.id("quick-text"));

  page.type("A shop");
  assert.equal(page.press("Enter", { shiftKey: true }), true, "Shift and Enter is left to the browser, which makes the line");
  page.press("Enter", { isComposing: true });
  assert.equal(backend.sessions.size, 0);

  page.type("A shop\nfor plants");
  page.id("quick-repo").value = " octo/shop ";
  assert.equal(page.press("Enter"), false);
  page.press("Enter"); // a double press makes one session
  await settle();
  assert.equal(backend.sessions.size, 1);
  const [session] = backend.sessions.values();
  assert.equal(session.title, "A shop");
  assert.ok(backend.calls.includes(`POST api/sessions/${session.id}/quick ${JSON.stringify({ text: "A shop\nfor plants", repo: "octo/shop" })}`));
  assert.equal(page.location.hash, `#/quick/${session.id}`);
  assert.equal(page.id("quick-text").value, "");
  assert.equal(page.lines()[0].className, "quick-person");
  assert.equal(page.lines()[0].textContent, "A shop\nfor plants");
  assert.equal(page.id("quick-question").visible, false);
  assert.equal(page.id("quick-send").visible, false);
  assert.equal(page.id("quick-stop").visible, true);
  assert.deepEqual(page.chats().map((e) => e.href), [`#/quick/${session.id}`]);
});

test("quick: an empty text starts nothing", async (t) => {
  const backend = newBackend();
  const page = await load(t, backend);
  page.type(" \n ");
  page.id("quick-send").click();
  await settle();
  assert.equal(backend.sessions.size, 0);
  assert.notEqual(page.id("quick-problem").textContent, "");
});

test("quick: a refused start keeps the text and the session", async (t) => {
  const backend = newBackend();
  const page = await load(t, backend);
  backend.refuse = [429, "Wait until another run has finished."];
  page.type("A shop");
  page.press("Enter");
  await settle();
  assert.equal(page.id("quick-problem").textContent, "Wait until another run has finished.");
  assert.equal(page.id("quick-text").value, "A shop");
  assert.equal(page.location.hash, "#/quick");
  page.type("A better shop");
  page.press("Enter");
  await settle();
  assert.equal(backend.sessions.size, 1);
  const [session] = backend.sessions.values();
  assert.equal(session.title, "A better shop");
  assert.equal(page.location.hash, `#/quick/${session.id}`);
  assert.equal(page.id("quick-problem").textContent, "");
});

test("quick: a step that ends shows its sentence without a reload", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", running(works("interview"), waits("plan")));
  const page = await load(t, backend, `#/quick/${session.id}`);
  const [, line] = page.lines();
  assert.equal(page.lines().length, 2);
  assert.equal(line.className, "quick-working");

  session.quick.latest = running(done("interview", "The brief is ready."), works("plan"));
  await page.tick();
  assert.equal(page.lines()[1], line, "the same line changes");
  assert.equal(line.className, "quick-done");
  assert.match(line.textContent, /The brief is ready\./);
  assert.equal(page.lines()[2].className, "quick-working");
});

test("quick: a reload shows the same chat and goes on watching", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", running(done("interview", "The brief is ready."), works("plan")));
  await load(t, backend, `#/quick/${session.id}`);
  const page = await load(t, backend, `#/quick/${session.id}`);
  assert.equal(page.texts()[0], "A shop");
  assert.match(page.texts()[1], /The brief is ready\./);
  session.quick.latest = running(done("interview", "The brief is ready."), done("plan", "The plan has 2 tickets."), works("code"));
  await page.tick();
  assert.match(page.texts()[2], /The plan has 2 tickets\./);

  // During the interview there is no message yet, and the text is there all the same.
  const early = backend.chat("Early", running(works("interview")));
  const again = await load(t, backend, `#/quick/${early.id}`);
  assert.equal(again.texts()[0], "Early");
});

test("quick: it asks only while the run works and the chat is open", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", running(works("interview")));
  const other = backend.chat("Other", { state: "failed", reason: "The model is gone.", began: time(1), steps: [done("interview", "No answer.")] });
  const look = `GET api/sessions/${session.id}/quick`;
  const page = await load(t, backend, `#/quick/${session.id}`);
  const first = backend.count(look);
  await page.tick();
  assert.equal(backend.count(look), first + 1);

  // The answer comes after the person went on to another chat.
  let release;
  backend.gates.set(look, new Promise((resolve) => { release = resolve; }));
  await page.tick();
  page.location.hash = `#/quick/${other.id}`;
  await settle();
  release();
  await settle();
  assert.equal(page.texts()[0], "Other");
  const before = backend.calls.length;
  await page.tick();
  assert.equal(backend.calls.length, before, "an ended run is not asked for");

  backend.gates.clear();
  page.location.hash = `#/quick/${session.id}`;
  await settle();
  page.location.hash = "#/";
  await settle();
  const left = backend.count(look);
  await page.tick();
  assert.equal(backend.count(look), left);
  assert.equal(page.id("quick").visible, false);
});

test("quick: an error while it watches is shown, and it goes on watching", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", running(works("interview")));
  const page = await load(t, backend, `#/quick/${session.id}`);
  const answers = backend.answer;
  backend.answer = () => [500, { error: "Look at the output." }];
  await page.tick();
  assert.equal(page.id("quick-problem").textContent, "Look at the output.");
  backend.answer = answers;
  session.quick.latest = running(done("interview", "The brief is ready."), works("plan"));
  await page.tick();
  assert.equal(page.id("quick-problem").textContent, "");
  assert.match(page.texts()[1], /The brief is ready\./);
});

test("quick: stop ends the run and offers to go on", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", running(done("interview", "The brief is ready."), works("plan")));
  const page = await load(t, backend, `#/quick/${session.id}`);
  assert.equal(page.id("quick-goon").visible, false);
  page.id("quick-stop").click();
  await settle();
  assert.equal(backend.count(`POST api/sessions/${session.id}/quick/stop`), 1);
  assert.equal(page.id("quick-stop").visible, false);
  assert.equal(page.id("quick-send").visible, true);
  assert.equal(page.active(), page.id("quick-text"), "the focus is not lost with the button");
  assert.match(page.texts().at(-1), /you stopped it/);
  assert.equal(page.lines()[2].className, "quick-problem");

  page.id("quick-goon").click();
  page.id("quick-form").fire("submit"); // nothing else starts meanwhile
  await settle();
  assert.ok(backend.calls.includes(`POST api/sessions/${session.id}/quick {}`), "it goes on where it ended, without the text");
  assert.equal(page.id("quick-goon").visible, false);
  assert.equal(page.id("quick-stop").visible, true);
  assert.equal(page.lines()[1].className, "quick-done");
  assert.equal(page.lines()[2].className, "quick-working");
  session.quick.latest = running(done("interview", "The brief is ready."), done("plan", "The plan is there."), works("code"));
  await page.tick();
  assert.match(page.texts()[2], /The plan is there\./);
});

test("quick: text from the model stays text", async (t) => {
  const evil = "<img src=x onerror=alert(1)>";
  const backend = newBackend();
  const session = backend.chat(`Mine ${evil}`, { state: "dropped", reason: `Because ${evil}`, began: time(1), steps: [done("interview", `Says ${evil}`)] });
  const page = await load(t, backend, `#/quick/${session.id}`);
  const shown = page.texts();
  assert.equal(shown.length, 3);
  for (const text of shown) assert.ok(text.includes(evil), text);
  assert.ok(page.chats()[0].textContent.includes(evil));
  assert.equal(page.id("quick").all().some((e) => e.tag === "img"), false);
});

test("quick: each ending shows its text and its controls", async (t) => {
  const plan = { epics: [{ key: "E1" }], tickets: [{ key: "T1" }, { key: "T2" }] };
  const steps = [done("interview", "It ended.")];
  for (const [state, reason, wanted, goesOn] of [
    ["dropped", "The calendar does it.", /The calendar does it\./, false],
    ["failed", "The model is gone.", /^The model is gone\.$/, true],
    ["stopped", "You stopped it.", /^You stopped it\.$/, true],
    ["ready", undefined, /1 epic and 2 tickets/, false],
  ]) {
    const backend = newBackend();
    const session = backend.chat("A shop", running(works("interview")));
    const page = await load(t, backend, `#/quick/${session.id}`);
    Object.assign(session, { plan, quick: { latest: { state, reason, began: time(1), steps } } });
    await page.tick();
    assert.match(page.texts().at(-1), wanted, state);
    assert.equal(page.id("quick-goon").visible, goesOn, state);
    assert.equal(page.id("quick-stop").visible, false, state);
    assert.match(page.chats()[0].textContent, state === "dropped" ? /advised against/ : new RegExp(state));
    assert.equal(page.id("quick-details").textContent, "Details");
    session.plan = null; // the page of the session has tests of its own
    page.id("quick-details").click();
    await settle();
    assert.equal(page.location.hash, `#/s/${session.id}`);
    assert.equal(page.id("session").visible, true);
    assert.equal(page.id("quick").visible, false);
  }
});

test("quick: new lines are announced alone and the view follows only at the end", async (t) => {
  const backend = newBackend();
  const begin = [done("repo", "Read 3 files."), done("interview", "The brief is ready."), done("plan", "The plan is there."), done("code", "Read the code.")];
  const session = backend.chat("A shop", running(...begin, works("assumptions")));
  const page = await load(t, backend, `#/quick/${session.id}`);
  const news = page.id("quick-news");
  const box = page.id("quick-scroll");
  assert.equal(news.getAttribute("role"), "status"); // which is polite
  assert.equal(news.textContent, "", "what was there is not read again");
  assert.equal(box.all().some((e) => e.getAttribute("aria-live") || ["status", "log", "alert"].includes(e.getAttribute("role"))), false);
  assert.equal(box.scrollTop, box.scrollHeight);

  const untouched = page.lines()[1];
  const { writes } = untouched;
  box.scrollTop = box.scrollHeight - box.clientHeight; // as a browser limits it
  session.quick.latest = running(...begin, done("assumptions", "2 are confirmed."), works("requirements"));
  await page.tick();
  assert.match(news.textContent, /2 are confirmed\./);
  assert.match(news.textContent, /Requirements/);
  assert.doesNotMatch(news.textContent, /A shop|brief|Read/);
  assert.equal(page.lines()[1], untouched);
  assert.equal(untouched.writes, writes, "a line that did not change is not drawn again");
  assert.equal(box.scrollTop, box.scrollHeight);

  const announced = news.writes;
  await page.tick();
  assert.equal(news.writes, announced, "nothing new, nothing said");

  box.scrollTop = 0;
  session.quick.latest = running(...begin, done("assumptions", "2 are confirmed."), done("requirements", "There are 4."), works("design"));
  await page.tick();
  assert.equal(box.scrollTop, 0, "the person reads further up");
});

test("quick: a narrow window has a closed side bar and no sideways scrolling", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", running(works("interview")));
  const wide = await load(t, backend);
  assert.equal(wide.id("quick-side").visible, true);
  wide.id("quick-toggle").click();
  assert.equal(wide.id("quick-side").visible, false, "it can be closed");
  wide.id("quick-toggle").click();
  wide.resize(375);
  assert.equal(wide.id("quick-side").visible, false);

  const page = await load(t, backend, "#/quick", { width: 375 });
  assert.equal(page.id("quick-side").visible, false);
  assert.equal(page.id("quick-toggle").getAttribute("aria-expanded"), "false");
  page.id("quick-toggle").click();
  assert.equal(page.id("quick-toggle").getAttribute("aria-expanded"), "true");
  page.chats()[0].click();
  await settle();
  assert.equal(page.location.hash, `#/quick/${session.id}`);
  assert.equal(page.id("quick-side").visible, false, "it does not cover the chat that was chosen");

  // The rules of the style sheet, as no browser measures here.
  const rules = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map(([, selector, body]) => ({ selector, body })).filter(({ selector }) => selector.includes("#quick"));
  for (const { selector, body } of rules) {
    for (const [, size] of body.matchAll(/(?:^|[\s;])(?:min-)?width:\s*([\d.]+)rem/g)) assert.ok(size * 16 < 375, `${selector.trim()} is too wide`);
    assert.doesNotMatch(body, /white-space:\s*(?:nowrap|pre)\s*;/, selector);
  }
  const of = (selector) => rules.filter((rule) => rule.selector.split(",").some((one) => one.trim() === selector)).map(({ body }) => body).join("");
  const narrow = css.slice(css.lastIndexOf("@media (max-width: 40rem)"));
  assert.match(narrow, /#quick \{\s*grid-template: [^;]*\/ minmax\(0, 1fr\);/);
  assert.match(of("#quick-form"), /grid-template-columns: minmax\(0, 1fr\) auto/);
  assert.match(of("#quick-scroll"), /overflow-wrap: anywhere/);
  assert.match(of("#quick-chat > *"), /max-width: 48rem/);
  assert.match(of("#quick-lines"), /max-width: 48rem/);
});

test("quick: every control has a name and a visible focus with the keyboard", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", { state: "stopped", reason: "You stopped it.", began: time(1), steps: [done("interview", "Cut.")] });
  const page = await load(t, backend, `#/quick/${session.id}`);
  const controls = (ids) => {
    const stops = page.id("quick").all().filter((e) => e.tabbable);
    for (const stop of stops) assert.notEqual(stop.name.trim(), "", `${stop.getAttribute("id")} has no name`);
    for (const id of ids) assert.ok(stops.includes(page.id(id)), `the Tab key does not reach ${id}`);
  };
  controls(["quick-toggle", "quick-new", "quick-all", "quick-scroll", "quick-goon", "quick-details", "quick-text", "quick-repo", "quick-send"]);
  assert.ok(page.chats().every((link) => link.tabbable));
  page.id("quick-goon").click();
  await settle();
  controls(["quick-stop"]);
  // Only native controls listen to clicks, so Enter and the space bar work on each.
  for (const e of page.id("quick").all()) if (e.listeners.click) assert.ok(e.native, e.getAttribute("id"));

  assert.match(css, /:focus-visible \{\s*outline: 3px solid/);
  assert.doesNotMatch(css, /outline(?:-width|-style)?:\s*(?:none|0)/);
  const other = await load(t, backend, "#/");
  assert.ok(other.id("quick-link").tabbable, "the navigation leads to it");
});

test("quick: outside of its address it calls nothing", async (t) => {
  const backend = newBackend();
  backend.chat("A shop", running(works("interview")));
  const page = await load(t, backend, "");
  await page.tick();
  assert.deepEqual(backend.calls, ["GET api/sessions"]);
  assert.equal(page.id("welcome").visible, true, "the first page stays");
});

test("quick: what was typed stays with its chat", async (t) => {
  const backend = newBackend();
  const session = backend.chat("A shop", { state: "ready", began: time(1), steps: [] });
  const page = await load(t, backend);
  page.type("half an idea");
  page.chats()[0].click();
  await settle();
  assert.equal(page.location.hash, `#/quick/${session.id}`);
  assert.equal(page.id("quick-text").value, "");
  page.id("quick-new").click();
  await settle();
  assert.equal(page.id("quick-text").value, "half an idea");
});
