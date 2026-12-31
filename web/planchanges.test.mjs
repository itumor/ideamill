// Runs the real page, index.html with app.mjs, plan.mjs and planchanges.mjs, against a small document and a
// server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { differences, effectsOf, titleOf } from "./planchanges.mjs";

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
  const page = { focused: null, sessions, calls: [], asked: [], yes: true, down: false, gate: null, problems: [], warnings: {}, changes: [] };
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
      case "POST plan": return [200, { plan_sha256: hashOf(session.plan), changes: page.changes }];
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
  await import(`./app.mjs?planchanges=${++loads}`);
  await settle();
  page.sent = (method, what) => page.calls.filter(([m, url]) => m === method && url.endsWith(what)).map(([, , body]) => body);
  return page;
}

const changed = (key, more) => {
  const old = newPlan().tickets.find((t) => t.key === key);
  return { kind: "change", key, tickets: [{ ...old, ...more }], drops: [], quote: "" };
};
const outOf = (key, drops = []) => ({ kind: "take_out", key, tickets: [], drops, quote: "" });

// ask types an instruction for which the model has these changes.
async function ask(page, changes, words = "Split the store ticket") {
  page.changes = changes;
  page.id("instruct").enter(words);
  await page.press("instruct-send");
}
const click = async (page, name) => {
  page.control(name).click();
  await settle();
};

test("the difference has only the fields that change, now and then", () => {
  const plan = newPlan();
  const [{ name, fields }] = differences(plan, changed("send", { goal: "Mail", after: ["store", "invite"], epic: "share" }));
  assert.equal(name, "Title send (send)");
  assert.deepEqual(fields, [
    { title: "Epic", now: ["Care"], then: ["Share"] },
    { title: "Goal", now: ["Goal send"], then: ["Mail"] },
    { title: "Waits for", now: ["Title store (store)"], then: ["Title store (store)", "Title invite (invite)"] },
  ]);
  const [added] = differences(plan, { kind: "add", key: "", tickets: [ticket("new", ["part"])], drops: [] }, [{ tickets: [ticket("part")] }]);
  assert.ok(added.fields.every(({ now, then }) => now === null && then.length > 0));
  assert.deepEqual(added.fields.find((f) => f.title === "Waits for").then, ["Title part (part)"], "a ticket of another change has a name too");
  const [gone] = differences(plan, outOf("send"));
  assert.ok(gone.fields.length > 0 && gone.fields.every(({ then }) => then === null));
  const split = { kind: "split", key: "store", tickets: [ticket("store", [], { title: "Half" }), ticket("store-b")], drops: [] };
  assert.equal(titleOf(plan, split), "Split: Title store (store) into 2 tickets");
  const parts = differences(plan, split);
  assert.deepEqual(parts[0].fields, [{ title: "Title", now: ["Title store"], then: ["Half"] }]);
  assert.equal(parts[1].fields[0].now, null);
});

test("what happens to other tickets, the epic and the scope is said", () => {
  const plan = newPlan();
  assert.deepEqual(effectsOf(plan, { ...outOf("store"), kind: "split" }), ["Will wait for all parts: Title send (send), Title invite (invite)."]);
  assert.deepEqual(effectsOf(plan, outOf("invite", ["Invitations"]), undefined, { issues: ["invite"], hand: ["invite"] }), [
    "You edited this ticket by hand.", "The epic Share goes too when no ticket is left in it.", "Its issue on GitHub stays.",
    "Leaves the scope, unless another ticket still covers it: Invitations",
  ]);
  assert.deepEqual(effectsOf(plan, outOf("send")), ["Will not wait for it any more: Title invite (invite)."]);
  const asking = newPlan();
  asking.tickets.find(({ key }) => key === "send").open = ["Who pays?"];
  assert.ok(effectsOf(asking, outOf("send")).includes("This question goes too, unless another ticket still asks it: Who pays?"));
});

test("an instruction shows now and then and changes nothing", async () => {
  const page = await open({ plan: newPlan() });
  await ask(page, [changed("send", { title: "<b>Mail</b>", build: ["a part", "a letter"] })], " Send a letter ");
  assert.deepEqual(page.sent("POST", "plan"), [{ instruction: "Send a letter" }]);
  assert.match(page.text("instruct-state"), /1 change is proposed/);
  const view = page.id("changes").all();
  assert.match(page.text("changes"), /TitleNowTitle sendThen<b>Mail<\/b>/);
  assert.deepEqual(view.filter((e) => e.tag === "ins").map((e) => e.textContent), ["<b>Mail</b>", "a letter"]);
  assert.deepEqual(view.filter((e) => e.tag === "del").map((e) => e.textContent), ["Title send"]);
  assert.equal(view.some((e) => e.tag === "b"), false, "words of the model are only text");
  assert.ok(page.has("Take over: Change: Title send (send)") && page.has("Leave it: Change: Title send (send)"));
  assert.deepEqual(page.sessions[0].plan, newPlan());

  await click(page, "Leave it");
  assert.deepEqual(page.sent("POST", "changes"), []);
  assert.equal(page.id("changes").visible, false);
  assert.match(page.text("instruct-state"), /left everything/);
  assert.equal(page.active(), page.id("plan-title"));
});

test("only what is taken over is sent, in one call after the last decision", async () => {
  const page = await open({ plan: newPlan() });
  const all = [changed("send", { title: "Mail" }), outOf("invite", ["Invitations"]), changed("store", { title: "Disk" })];
  await ask(page, all);
  await click(page, "Take over: Change: Title send");
  assert.equal(page.active(), page.control("Take over: Change: Title send"), "the focus stays");
  assert.equal(page.active().getAttribute("aria-pressed"), "true");
  await click(page, "Leave it: Take out: Title invite");
  assert.match(page.text("instruct-state"), /1 change is still to be decided/);
  assert.deepEqual(page.sent("POST", "changes"), []);
  const hash = hashOf(newPlan());
  await click(page, "Take over: Change: Title store");
  assert.deepEqual(page.sent("POST", "changes"), [{ plan_sha256: hash, changes: [all[0], all[2]] }]);
  assert.deepEqual(page.sessions[0].plan.tickets.map(({ title }) => title), ["Mail", "Disk", "Title invite"]);
  assert.equal(page.text("plan-working"), "2 changes are taken over.");
  assert.equal(page.id("changes").visible, false);
  assert.equal(page.id("instruct").value, "");
  page.unfold("Epic: Care");
  assert.ok(page.has("Mail (send)"));
});

test("unsaved edits come before an instruction", async () => {
  const page = await open({ plan: newPlan() });
  await ask(page, [], " ");
  assert.match(page.text("plan-problem"), /first what should be different/);
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Mine");
  await ask(page, [changed("store", { title: "Disk" })]);
  assert.match(page.text("plan-problem"), /Save your changes or drop them first/);
  assert.deepEqual(page.sent("POST", "plan"), []);
  await page.press("plan-save");
  await page.press("instruct-send");
  assert.equal(page.sent("POST", "plan").length, 1);

  // An edit after the question keeps the proposal from being sent, and saving it makes it outdated.
  page.field("Goal").enter("Mine again");
  await click(page, "Take over");
  assert.match(page.text("plan-problem"), /Drop the changes that you did not save/);
  assert.deepEqual(page.sent("POST", "changes"), []);
  await page.press("plan-save");
  assert.equal(page.id("changes").visible, false);
  assert.match(page.text("instruct-state"), /Ask for them again/);
});

test("a failed call keeps the proposal, and a changed plan takes it away", async () => {
  const page = await open({ plan: newPlan() }, { plan: newPlan() });
  await ask(page, [changed("store", { title: "Disk" })]);
  page.down = true;
  await click(page, "Take over");
  assert.match(page.text("plan-problem"), /does not answer/);
  page.down = false;
  await page.go(2);
  assert.equal(page.id("changes").visible, false, "it belongs to its session");
  assert.equal(page.id("instruct").value, "");
  await page.go(1);
  assert.equal(page.id("instruct").value, "Split the store ticket");
  assert.ok(page.has("Take over"));

  const elsewhere = newPlan();
  elsewhere.summary = "From elsewhere";
  page.put(page.sessions[0], elsewhere);
  await click(page, "Take over");
  assert.match(page.text("plan-problem"), /Look at the new plan/);
  assert.equal(page.has("Take over"), false);
  assert.equal(page.sessions[0].plan.tickets[1].title, "Title store");

  page.put(page.sessions[0], newPlan()); // the page still shows the other one
  await ask(page, [changed("store", { title: "Disk" })]);
  await click(page, "Take over");
  assert.equal(page.sessions[0].plan.tickets[1].title, "Disk");
  await ask(page, []);
  assert.match(page.text("instruct-state"), /Nothing would change/);
});

test("without a plan there is nothing to talk about, and every control has a name", async () => {
  const page = await open({}, { plan: newPlan() });
  assert.equal(page.id("instruct").visible, false);
  await page.go(2);
  await ask(page, [outOf("send")]);
  for (const e of page.id("instruct-box").all().filter((e) => e.native)) assert.notEqual(e.name.trim(), "", e.tag);
});
