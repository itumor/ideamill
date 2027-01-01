// Runs the real page against a small document and a server written here, a copy of those in planchanges.test.mjs:
// what the page shows of the wishes that no change fulfils.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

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
  // visible is false for what is hidden, folded away or no longer in the page.
  get visible() {
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) {
      if (e.hidden || (e.parent?.tag === "details" && !e.parent.open && e.tag !== "summary")) return false;
    }
    return true;
  }
  get native() { return ["button", "input", "select", "textarea", "summary"].includes(this.tag); }
  // name is what a screen reader says for a control.
  get name() {
    if (this.attributes.has("aria-label")) return this.getAttribute("aria-label");
    for (let e = this.parent; e; e = e.parent) if (e.tag === "label") return e.childNodes.filter((n) => !n.native).map((n) => n.textContent ?? n).join("");
    return this.textContent;
  }
  focus() { if (this.visible && (this.native || this.attributes.has("tabindex"))) this.page.focused = this; }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) {
    let stopped = false;
    const event = { type, target: this, preventDefault() {}, stopPropagation() { stopped = true; }, ...more };
    for (let e = this; e && !stopped; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    return stopped;
  }
  click() {
    assert.ok(this.visible, `${this.name} cannot be clicked`);
    this.focus();
    if (this.tag === "summary") {
      this.parent.open = !this.parent.open;
      this.parent.fire("toggle");
    } else this.fire("click");
    if (this.getAttribute("type") === "submit") {
      let form = this;
      while (form.tag !== "form") form = form.parent;
      form.fire("submit");
    }
  }
  // enter does what a person does with a field: type or choose, and leave it.
  enter(value) {
    assert.ok(this.visible && !this.attributes.has("readonly"), `${this.name} cannot be changed`);
    this.focus();
    if (this.getAttribute("type") === "checkbox") this.checked = value;
    else this.value = value;
    if (this.tag === "select") assert.ok(this.children.some((o) => o.value === value), `${this.name} has no choice ${value}`);
    this.fire("input");
    this.fire("change");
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

const ticket = (key, after = [], more = {}) => ({
  key, epic: "care", title: `Title ${key}`, goal: `Goal ${key}`, build: ["a part"], acceptance: ["one", "two"], tests: ["a test"],
  not_in: ["an app"], after, risk: "low", open: [], covers: ["Reminders"], ...more,
});
const newPlan = () => ({
  summary: "Plants get water.",
  milestones: [{ key: "m1", title: "First", goal: "One team" }, { key: "m2", title: "Second", goal: "All teams" }],
  epics: [{ key: "care", title: "Care", goal: "Nobody forgets", milestone: "m1" }, { key: "share", title: "Share", goal: "All see it", milestone: "m2" }],
  tickets: [ticket("send", ["store"]), ticket("store"), ticket("invite", ["store", "send"], { epic: "share", covers: ["Invitations"] })],
});

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
const hashOf = (plan) => `hash of ${JSON.stringify(plan)}`;
const copy = (value) => JSON.parse(JSON.stringify(value));
const idOf = (n) => String(n).padStart(16, "0");
let loads = 0;

// open loads the page with one session for each entry and shows the first.
async function open(...entries) {
  const sessions = entries.map((more, i) => ({
    id: idOf(i + 1), title: `Idea ${i + 1}`, stage: more.plan ? "planned" : "interview", created: "2026-01-01T00:00:00Z", messages: [], questions: [],
    brief: { in_scope: ["Reminders", "Invitations"] }, approvals: {}, issues: {}, ...more,
  }));
  let hash = `#/s/${idOf(1)}`;
  let changed;
  // problems and warnings are what the rules of the server would find.
  const page = { focused: null, sessions, calls: [], asked: [], yes: true, down: false, gate: null, problems: [], warnings: {}, changes: [], leftOut: undefined };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.text = (id) => page.id(id).textContent;
  page.control = (name) => {
    const found = page.id("plan").all().filter((e) => e.native && e.visible && e.name.startsWith(name));
    assert.ok(found.length, `there is no control ${name}`);
    return found[0];
  };
  // field finds what can be filled in by its label, with or without the explanation behind it.
  page.field = (name) => {
    const found = page.id("plan").all().find((e) => ["input", "select", "textarea"].includes(e.tag) && e.visible && (e.name === name || [",", ":", " (fixed"].some((end) => e.name.startsWith(name + end))));
    assert.ok(found, `there is no field ${name}`);
    return found;
  };
  page.has = (name) => page.id("plan").all().some((e) => e.native && e.visible && e.name.startsWith(name));
  page.unfold = (...names) => { for (const name of names) page.control(name).click(); };
  page.press = async (id) => {
    page.id(id).click();
    await settle();
  };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    changed();
    await settle();
  };
  page.put = (session, plan) => {
    if (JSON.stringify(plan) !== JSON.stringify(session.plan)) session.stage = "planned";
    session.plan = copy(plan);
  };
  const answer = (method, url, body) => {
    if (url === "api/sessions") return [200, sessions];
    const [, id, , what, query] = /^api\/sessions\/([0-9]+)(\/([a-z/]+))?(?:\?(.*))?$/.exec(url);
    const session = sessions.find((s) => s.id === id);
    const approved = ["approved", "published"].includes(session.stage) && hashOf(session.plan) in session.approvals;
    switch (`${method} ${what ?? ""}`) {
      case "PATCH ": Object.assign(session, body); break;
      case "POST plan": return [200, { plan_sha256: hashOf(session.plan), changes: page.changes, left_out: page.leftOut }]; // undefined is not sent
      case "POST plan/changes": {
        if (body.plan_sha256 !== hashOf(session.plan)) return [409, { error: "Look at the new plan first." }];
        const plan = copy(session.plan);
        for (const { key, tickets } of body.changes) plan.tickets = plan.tickets.flatMap((t) => (t.key === key ? tickets : [t]));
        page.put(session, plan);
        break;
      }
      case "PUT plan":
        if (new URLSearchParams(query).get("plan_sha256") !== hashOf(session.plan)) return [409, { error: "Look at the new plan first." }];
        page.put(session, body);
        break;
      case "GET readiness": {
        const { plan } = session;
        const waves = [];
        for (let rest = plan.tickets; rest.length;) {
          const wave = rest.filter((t) => t.after.every((key) => waves.flat().includes(key))).map(({ key }) => key);
          if (!wave.length) break;
          waves.push(wave);
          rest = rest.filter(({ key }) => !wave.includes(key));
        }
        const scores = plan.tickets.map(({ key }) => {
          const problems = page.warnings[key] ?? [];
          return { key, score: 100 - 10 * problems.length, result: problems.length ? "review" : "ready", problems };
        });
        return [200, { plan, plan_sha256: hashOf(plan), approved, problems: page.problems, scores, waves }];
      }
      case "POST approve":
        if (body.plan_sha256 !== hashOf(session.plan)) return [409, { error: "Look at the new plan first." }];
        session.approvals[body.plan_sha256] = "2026-01-02T00:00:00Z";
        session.stage = "approved";
    }
    return [200, session];
  };
  const fetch = async (url, { method, body }) => {
    const sent = body && JSON.parse(body);
    page.calls.push([method, url.replace(/^api\/sessions\/?/, "").replace(/\?.*/, ""), sent]);
    if (page.down) throw new TypeError("Failed to fetch");
    const [status, value] = answer(method, url, sent);
    const text = JSON.stringify(value);
    if (page.gate) await page.gate;
    return { ok: status < 400, status, json: async () => JSON.parse(text) };
  };
  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.active = () => document.activeElement;
  const window = {
    addEventListener: (type, listener) => { if (type === "hashchange") changed = listener; },
    confirm: (text) => { page.asked.push(text); return page.yes; },
  };
  Object.assign(globalThis, { document, window, fetch, location: { pathname: "/", get hash() { return hash; } } });
  await import(`./app.mjs?leftout=${++loads}`);
  await settle();
  page.sent = (method, what) => page.calls.filter(([m, url]) => m === method && url.endsWith(what)).map(([, , body]) => body);
  return page;
}

const changed = (key, more) => {
  const old = newPlan().tickets.find((t) => t.key === key);
  return { kind: "change", key, tickets: [{ ...old, ...more }], drops: [], quote: "" };
};

const words = "Make a second epic for the tap, and let store wait";
const epic = { wish: "Make a second epic for the tap", why: "Epics <b>cannot</b> be changed." };

// ask types an instruction for which the server has this answer.
async function ask(page, changes, leftOut) {
  Object.assign(page, { changes, leftOut });
  page.id("instruct").enter(words);
  await page.press("instruct-send");
}
const click = async (page, name) => {
  page.control(name).click();
  await settle();
};

test("a wish that was left out stands above the changes", async () => {
  const page = await open({ plan: newPlan() });
  const change = changed("store", { title: "Disk" });
  await ask(page, [change], [epic]);
  const text = page.text("changes");
  assert.ok(page.id("changes").visible);
  for (const part of ["Not done", epic.wish, epic.why, "Change: Title store (store)"]) assert.ok(text.includes(part), part);
  assert.ok(text.indexOf("Not done") < text.indexOf(epic.wish) && text.indexOf(epic.why) < text.indexOf("Change: Title store"));
  assert.equal(page.id("changes").all().some((e) => e.tag === "b"), false, "words of the model are only text");
  assert.match(page.text("instruct-state"), /1 change is proposed/);

  await click(page, "Take over");
  assert.deepEqual(page.sent("POST", "changes"), [{ plan_sha256: hashOf(newPlan()), changes: [change] }], "left_out is not sent back");
  assert.equal(page.sessions[0].plan.tickets[1].title, "Disk");
  assert.equal(page.id("changes").visible, false);
});

test("left out wishes stand in place of the sentence that nothing changes", async () => {
  const page = await open({ plan: newPlan() });
  await ask(page, [], [epic]);
  assert.ok(page.id("changes").visible);
  for (const part of ["Not done", epic.wish, epic.why]) assert.ok(page.text("changes").includes(part), part);
  assert.equal(page.text("instruct-state"), "");
  assert.equal(page.has("Take over"), false);

  // Nothing was proposed, so a changed plan makes no proposal outdated.
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Mine");
  await page.press("plan-save");
  assert.equal(page.id("changes").visible, false);
  assert.equal(page.text("instruct-state"), "");

  await ask(page, [], []);
  assert.equal(page.id("changes").visible, false);
  assert.match(page.text("instruct-state"), /Nothing would change/);
});

test("an answer without left_out is shown as before", async () => {
  const page = await open({ plan: newPlan() });
  for (const leftOut of [undefined, []]) {
    await ask(page, [changed("store", { title: "Disk" })], leftOut);
    assert.ok(page.has("Take over: Change: Title store (store)"));
    assert.equal(page.text("changes").includes("Not done"), false);
    assert.match(page.text("instruct-state"), /1 change is proposed/);
    await ask(page, [], leftOut);
    assert.equal(page.id("changes").visible, false);
    assert.match(page.text("instruct-state"), /Nothing would change/);
  }
});
