// Runs the real page, index.html with app.mjs, against a small document and server written here: the list "Parts of this
// idea" and the fold of "Correct the requirements". They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const css = readFileSync(new URL("app.css", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);
const controls = ["button", "input", "select", "textarea", "summary"];

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parentElement: null, listeners: {}, dataset: {}, style: {}, value: "", open: false });
  }
  get id() { return this.getAttribute("id") ?? ""; }
  set id(value) { this.setAttribute("id", value); }
  get children() { return this.childNodes.filter((n) => n instanceof Element); }
  get lastElementChild() { return this.children.at(-1) ?? null; }
  get textContent() { return this.childNodes.map((n) => (n instanceof Element ? n.textContent : n)).join(""); }
  set textContent(text) { this.replaceChildren(...(text === "" ? [] : [String(text)])); }
  get hidden() { return this.attributes.has("hidden"); }
  set hidden(on) { if (on) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
  get href() { return this.getAttribute("href"); }
  set href(value) { this.setAttribute("href", value); }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); this.changed(name); }
  removeAttribute(name) { if (this.attributes.delete(name)) this.changed(name); }
  changed(name) { for (const watcher of this.page.watchers) watcher.tell(this, name); }
  append(...nodes) {
    for (const node of nodes) {
      if (node instanceof Element) node.parentElement = this;
      this.childNodes.push(node);
    }
  }
  replaceChildren(...nodes) {
    for (const child of this.children) child.parentElement = null;
    this.childNodes = [];
    this.append(...nodes);
  }
  contains(other) { return Boolean(other) && other.above().includes(this); }
  above() { return [this, ...(this.parentElement?.above() ?? [])]; }
  all() { return [this, ...this.children.flatMap((c) => c.all())]; }
  closest(tag) { return this.above().find((e) => e.tag === tag) ?? null; }
  // What is folded is not visible, apart from the summary.
  get visible() {
    const above = this.above();
    return above.at(-1) === this.page.root && !above.some((e, i) => e.hidden || (e.tag === "details" && !e.open && i > 0 && above[i - 1].tag !== "summary"));
  }
  get native() { return controls.includes(this.tag) || (this.tag === "a" && this.attributes.has("href")); }
  focus() { if (this.visible && (this.native || this.attributes.has("tabindex"))) this.page.focused = this; }
  scrollIntoView() { this.page.scrolled.push(this.id); }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) {
    let stopped = false;
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() { stopped = true; }, ...more };
    for (const e of this.above()) {
      for (const listener of e.listeners[type] ?? []) listener(event);
      if (stopped) break;
    }
    return !event.defaultPrevented;
  }
  click() {
    const go = this.fire("click");
    const summary = this.closest("summary");
    if (go && summary) summary.parentElement.open = !summary.parentElement.open;
    if (go && this.tag === "a") this.page.location.hash = this.href;
  }
}

function parse(page) {
  const root = new Element(page, "#document");
  let at = root;
  for (const [, close, tag, attributes, text] of html.matchAll(/<(\/?)([a-z][a-z0-9]*)([^>]*)>|([^<]+)/g)) {
    if (text !== undefined) {
      if (text.trim()) at.append(text.trim());
    } else if (close) at = at.parentElement;
    else {
      const element = new Element(page, tag);
      for (const [, name, value] of attributes.matchAll(/([a-z-]+)(?:="([^"]*)")?/g)) element.setAttribute(name, value ?? "");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  return root;
}

const settle = async () => { for (let i = 0; i < 30; i++) await new Promise(setImmediate); };

const idOf = (n) => String(n).padStart(16, "0");
const requirement = (id) => ({
  id, epic: "water", name: `Name ${id}`, kind: "functional", text: `It SHALL do ${id}.`, critical: true, from: [],
  scenarios: [{ id: `${id}.1`, name: "Dry", given: [], when: ["a plant is dry"], then: ["a drop is there"], of: [] }],
});
const ticket = { key: "remind", epic: "water", title: "Remind a person", goal: "", acceptance: [], depends_on: [], open: [], assumptions: [], risk: "low" };
// A published plan with a specification shows nearly every part.
const sessionOf = (n) => ({
  id: idOf(n), title: `Idea ${n}`, created: "2027-01-01T00:00:00Z", stage: "published", mode: "guided", repo: "octo/shop", messages: [], questions: [], brief: {},
  statements: {}, issues: { remind: { number: 1, url: "https://github.com/octo/shop/issues/1" } },
  plan: { summary: "", milestones: [], epics: [{ key: "water", title: "Water the plants" }], tickets: [ticket] },
  specs: { h: { last: 2, requirements: [requirement("R1"), requirement("R2")] } },
});

let loads = 0;

// open loads the page with two ideas and shows the first. page.stored is what the server has.
async function open(t, { problems = [] } = {}) {
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval"] });
  let hash = `#/s/${idOf(1)}`;
  const page = { focused: null, watchers: [], scrolled: [], hashes: [], resized: [], stored: [sessionOf(1), sessionOf(2)], problems, height: 40, style: {}, failure: null };
  page.root = parse(page);
  page.at = (id) => page.root.all().find((e) => e.id === id) ?? null;
  page.body = page.root.all().find((e) => e.tag === "body");
  page.active = () => (page.focused?.visible ? page.focused : page.body); // what is hidden loses the focus
  page.focus = () => page.active().id || page.active().textContent; // a name, because a failed check prints what it compares
  Object.defineProperty(page.at("bar"), "offsetHeight", { get: () => page.height + (page.at("parts-open").getAttribute("aria-expanded") === "true" ? 400 : 0) });
  page.location = {
    pathname: "/",
    get hash() { return hash; },
    set hash(value) {
      hash = value;
      page.hashes.push(value);
    },
  };
  const changed = [];
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    for (const listener of changed) listener();
    await settle();
  };
  // rename saves another name, and the page shows what the server has then.
  page.rename = async () => {
    page.at("rename-form").fire("submit");
    await settle();
  };
  page.links = () => page.at("parts-list").all().filter((e) => e.tag === "a" && e.visible);
  page.link = (text) => page.links().find((e) => e.textContent === text);
  page.names = () => page.links().map((e) => e.textContent);
  page.fold = () => page.at("requirements-fold");
  page.type = (id, value) => {
    page.at(id).value = value;
    page.at(id).fire("input");
  };
  // press does with a key what a browser does at the control that has the focus.
  page.press = (key) => {
    const at = page.active();
    if (!at.fire("keydown", { key })) return;
    if (key === "Enter" ? at.native : key === " " && ["button", "summary"].includes(at.tag)) at.click();
  };
  const document = {
    title: "", hidden: false, documentElement: { style: { setProperty: (name, value) => { page.style[name] = value; } } },
    getElementById: page.at,
    createElement: (tag) => new Element(page, tag),
    addEventListener: (type, listener) => page.root.addEventListener(type, listener),
    get activeElement() { return page.active(); },
  };
  class MutationObserver {
    constructor(callback) { Object.assign(this, { callback, targets: new Map(), waits: false }); page.watchers.push(this); }
    observe(target, { attributeFilter }) { this.targets.set(target, attributeFilter); }
    tell(target, name) {
      if (this.waits || !this.targets.get(target)?.includes(name)) return;
      this.waits = true;
      queueMicrotask(() => {
        this.waits = false;
        this.callback();
      });
    }
  }
  class ResizeObserver {
    constructor(callback) { this.callback = callback; }
    observe(target) { page.resized.push([target.id, this.callback]); }
  }
  const fetch = async (url, { method, body } = {}) => {
    const reply = (status, answer) => ({ ok: status < 400, status, json: async () => structuredClone(answer) });
    if (url === "api/sessions") return reply(200, page.stored);
    const [, id, rest = ""] = /^api\/sessions\/([0-9]+)(.*)$/.exec(url) ?? [];
    const session = page.stored.find((s) => s.id === id);
    if (!session) return reply(404, { error: "Not here." });
    if (rest === "" && method === "PATCH") Object.assign(session, JSON.parse(body));
    if (rest === "") return reply(200, session);
    if (rest === "/spec" && page.failure) return reply(500, { error: page.failure });
    if (rest === "/spec") return reply(200, { plan_sha256: "h", spec_sha256: "s", spec: session.specs.h, problems: page.problems });
    if (rest === "/trace") return reply(200, { plan_sha256: "h", spec_sha256: "s", links: [], gaps: [], needed: 0, covered: 0 });
    if (rest === "/quality" && !page.unrated) {
      const reasons = ["R2", "R1.1", "gone"].map((place) => ({ place, text: "It has no test." }));
      return reply(200, { plan_sha256: "h", score: 80, threshold: 90, categories: [], findings: [], failed: [], checks: [{ name: "scenarios", text: "Complete", ok: false, reasons }] });
    }
    return reply(404, { error: "Not here." });
  };
  const fakes = { document, window: { addEventListener: (type, listener) => { if (type === "hashchange") changed.push(listener); } }, location: page.location, fetch, MutationObserver, ResizeObserver };
  const old = Object.fromEntries(Object.keys(fakes).map((name) => [name, globalThis[name]]));
  t.after(() => Object.assign(globalThis, old));
  Object.assign(globalThis, fakes);
  await import(`./app.mjs?parts=${++loads}`);
  await settle();
  return page;
}

// partsOf returns the titles of the parts that the page shows, in its order, without what stands inside another part.
const partsOf = (page) => page.at("session").all()
  .filter((e) => e.tag === "h3" && e.above().every((above) => !above.hidden))
  .map((e) => e.textContent);

test("the list has the shown parts in the order of the page", async (t) => {
  const page = await open(t);
  assert.deepEqual(page.names(), partsOf(page));
  const wanted = ["Interview", "Brief", "Plan", "Requirements", "Correct the requirements", "Technical design", "Quality", "Publish", "Build"];
  assert.deepEqual(page.names().filter((name) => wanted.includes(name)), wanted);
  assert.equal(page.at("settle").hidden, true, "nothing is open");
  assert.equal(page.names().includes("Still to decide"), false);

  const nav = page.at("parts");
  assert.equal(nav.tag, "nav");
  assert.equal(page.at(nav.getAttribute("aria-labelledby")).textContent, "Parts of this idea");
  const places = ["session-title", "parts", "rename-form"].map((id) => html.indexOf(`id="${id}"`));
  assert.deepEqual(places, places.toSorted((a, b) => a - b), "it stands below the name of the idea");

  // Each title of the page is known, also of a part that is hidden here.
  const titles = page.at("session").all().filter((e) => e.tag === "h3");
  for (const title of titles) assert.equal(title.getAttribute("tabindex"), "-1", `${title.id} can get the focus`);
  assert.deepEqual(page.at("parts-list").all().filter((e) => e.tag === "a").map((e) => e.textContent), titles.map((e) => e.textContent));
});

test("the list follows the parts and keeps the focus", async (t) => {
  const page = await open(t);
  const quality = page.link("Quality");
  quality.focus();
  page.at("settle").hidden = false; // without a call of show
  await settle();
  assert.deepEqual(page.names(), partsOf(page));
  assert.ok(page.link("Still to decide"));
  assert.equal(page.focus(), "Quality", "another part came, and the focus stayed");

  page.at("quality").hidden = true;
  await settle();
  assert.equal(page.names().includes("Quality"), false);
  assert.deepEqual(page.names(), partsOf(page));
  assert.equal(page.focus(), "Publish", "the next link has the focus");

  // "Build" and the last part go away when the plan is no longer published, and the last one that is left gets the focus.
  page.links().at(-1).focus();
  page.unrated = true; // quality stays away
  page.stored[0].stage = "approved";
  await page.rename();
  assert.equal(page.names().includes("Build"), false);
  assert.equal(page.focus(), "Progress");

  // So does the focus inside a part that goes away.
  page.at("trace-title").focus();
  Object.defineProperty(page.at("trace-title"), "visible", { value: true }); // a browser takes the focus away only later
  page.at("trace").hidden = true;
  await settle();
  assert.equal(page.focus(), "publish-title", "quality is hidden too");
});

test("a link to Build moves the focus and keeps the address", async (t) => {
  const page = await open(t);
  const before = page.location.hash;
  page.link("Build").click();
  assert.equal(page.focus(), "release-title");
  assert.deepEqual(page.scrolled.slice(-1), ["release-title"]);
  assert.equal(page.location.hash, before);
  assert.deepEqual(page.hashes, []);
  assert.equal(page.link("Build").href, before, "in a new tab it opens this idea");
  await page.go(2);
  assert.equal(page.link("Build").href, `#/s/${idOf(2)}`);
});

test("the requirements are folded at first and one click opens them", async (t) => {
  const page = await open(t);
  const field = () => page.at("requirement-R1-text");
  assert.equal(page.fold().open, false);
  assert.equal(field().visible, false);
  assert.equal(page.at("requirements-count").textContent, "2 requirements");
  assert.ok(page.at("requirements-line").visible);
  page.at("requirements-line").click();
  assert.equal(field().visible, true);
  page.at("requirements-line").click();
  assert.equal(page.fold().open, false, "without changes it can be folded again");

  page.link("Correct the requirements").click();
  assert.equal(page.fold().open, true, "a link into it opens it");
  assert.equal(page.focus(), "requirements-title");
});

test("unsaved changes keep the requirements open", async (t) => {
  const page = await open(t);
  page.at("requirements-line").click();
  page.type("requirement-R1-text", "It SHALL be mine.");
  page.at("requirements-line").click();
  assert.equal(page.fold().open, true);
  assert.match(page.at("requirements-working").textContent, /Save or drop/);

  await page.go(2);
  assert.equal(page.fold().open, false, "the other idea has no changes");
  await page.go(1);
  assert.equal(page.fold().open, true);
  assert.equal(page.at("requirement-R1-text").value, "It SHALL be mine.");

  page.at("requirements-drop").click();
  await settle();
  assert.equal(page.focus(), "requirements-title");
  page.at("requirements-line").click();
  assert.equal(page.fold().open, false);

  // A question for a reason is unsaved work too.
  page.at("requirements-line").click();
  page.at("requirement-R1-out").click();
  page.at("requirements-line").click();
  assert.equal(page.fold().open, true);
});

test("a link under Quality opens the requirements", async (t) => {
  const page = await open(t);
  const links = page.at("quality-checks").all().filter((e) => e.tag === "a");
  const wanted = ["requirement-R2-title", "requirement-R1.1-title", "requirements-title"]; // the last one is not in the page
  assert.equal(links.length, wanted.length);
  for (const [i, link] of links.entries()) {
    page.fold().open = false;
    link.click();
    assert.equal(page.fold().open, true, link.textContent);
    assert.equal(page.focus(), wanted[i]);
    assert.equal(page.scrolled.at(-1), wanted[i]);
  }
  assert.deepEqual(page.hashes, []);
});

test("a problem opens the requirements and they stay open until the idea is left", async (t) => {
  const page = await open(t, { problems: [{ key: "Design", text: "no reason" }] });
  assert.equal(page.fold().open, false, "a problem of the design stands beside the design");
  page.problems = [{ key: "R1", text: "neither SHALL nor MUST" }];
  await page.go(2);
  assert.equal(page.fold().open, true);
  page.at("requirements-line").click();
  await page.rename();
  assert.equal(page.fold().open, false, "the person knows this problem");

  page.problems = [];
  await page.go(1);
  assert.equal(page.fold().open, false);
  page.at("requirements-line").click();
  await page.rename();
  page.stored[0].specs.h.requirements.push(requirement("R3"));
  await page.rename();
  assert.equal(page.at("requirements-count").textContent, "3 requirements");
  assert.equal(page.fold().open, true, "it stays open when the idea is drawn again");
  await page.go(2);
  page.failure = "Try again.";
  page.stored[0].specs.h.requirements.pop();
  await page.go(1);
  assert.equal(page.fold().open, true, "a failed reading is a problem too");
  assert.equal(page.at("requirements-problem").textContent, "Try again.");
  assert.equal(page.fold().contains(page.at("requirements-problem")), false, "it is heard also while the rest is folded");
});

test("the list stays in reach and covers neither text nor focus", async (t) => {
  const page = await open(t);
  const rule = (selector) => css.match(new RegExp(`(?:^|\\n)${selector} \\{([^}]*)\\}`))?.[1] ?? "";
  assert.match(rule("#bar"), /position: sticky;\s*top: 0;/);
  assert.match(rule("#bar"), /background: var\(--back\)/);
  assert.match(rule("html"), /scroll-padding-top: calc\(var\(--bar, 0px\)/);
  // What runs stands in the same bar, so the two cannot cover each other.
  assert.ok(page.at("bar").contains(page.at("parts")) && page.at("bar").contains(page.at("step")));
  assert.doesNotMatch(rule("#step"), /sticky/);
  assert.equal(page.at("bar").parentElement.id, "session", "it stays as long as the idea is in the window");

  // The room at the top follows the height of the bar.
  assert.equal(page.style["--bar"], "40px");
  page.height = 90;
  const [[watched, measure]] = page.resized;
  assert.equal(watched, "bar");
  measure();
  assert.equal(page.style["--bar"], "90px");

  // In a narrow window it is one line. A link folds it before the page scrolls.
  const narrow = css.slice(css.indexOf("@media (max-width: 60rem)"));
  assert.match(narrow, /#parts-open\[aria-expanded="false"\] \+ #parts-list \{\s*display: none;/);
  assert.match(rule("#parts-open"), /display: none/, "in a wide window the list is open");
  const button = page.at("parts-open");
  assert.equal(button.getAttribute("aria-controls"), "parts-list");
  button.click();
  assert.equal(button.getAttribute("aria-expanded"), "true");
  assert.equal(page.style["--bar"], "490px");
  let room = "";
  page.at("release-title").scrollIntoView = () => { room = page.style["--bar"]; };
  page.link("Build").click();
  assert.equal(room, "90px");
  assert.equal(button.getAttribute("aria-expanded"), "false");
});

test("the list and the fold work with the keyboard alone", async (t) => {
  const page = await open(t);
  const heard = []; // voice.mjs listens at the document and would start a recording with the space bar
  page.root.addEventListener("keydown", ({ key }) => heard.push(key));
  const line = page.at("requirements-line");
  line.focus();
  page.press(" ");
  assert.equal(page.fold().open, true);
  page.press("Enter");
  assert.equal(page.fold().open, false);
  assert.deepEqual(heard, ["Enter"]);

  const button = page.at("parts-open");
  button.focus();
  page.press("Enter");
  assert.equal(button.getAttribute("aria-expanded"), "true");
  page.link("Plan").focus();
  page.press("Escape");
  assert.equal(button.getAttribute("aria-expanded"), "false");
  assert.equal(page.focus(), "parts-open");
  page.press(" ");
  assert.equal(button.getAttribute("aria-expanded"), "true");
  page.link("Publish").focus();
  page.press("Enter");
  assert.equal(page.focus(), "publish-title");
});
