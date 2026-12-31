// Runs the real page, index.html with app.mjs and plan.mjs, against a small document and a
// server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { addTicket, keyProblem, linesOf, renameTicket, takeOut } from "./plan.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const css = readFileSync(new URL("app.css", import.meta.url), "utf8");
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
  const page = { focused: null, sessions, calls: [], asked: [], yes: true, down: false, gate: null, problems: [], warnings: {}, made: newPlan() };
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
    const [, id, , what, query] = /^api\/sessions\/([0-9]+)(\/([a-z]+))?(?:\?(.*))?$/.exec(url);
    const session = sessions.find((s) => s.id === id);
    const approved = ["approved", "published"].includes(session.stage) && hashOf(session.plan) in session.approvals;
    switch (`${method} ${what ?? ""}`) {
      case "PATCH ": Object.assign(session, body); break;
      case "POST plan": page.put(session, page.made); break;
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
  await import(`./app.mjs?plan=${++loads}`);
  await settle();
  page.sent = (method, what) => page.calls.filter(([m, url]) => m === method && url.endsWith(what)).map(([, , body]) => body);
  return page;
}

test("a session without a plan asks nothing and offers to make one", async () => {
  const page = await open({});
  assert.deepEqual(page.sent("GET", "readiness"), []);
  assert.equal(page.id("plan-none").visible, true);
  assert.equal(page.has("Approve"), false);

  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  page.id("plan-make").click();
  page.id("plan-make").click(); // a double click makes one plan
  await settle();
  assert.match(page.text("plan-working"), /making the plan/);
  page.gate = null;
  release();
  await settle();
  assert.deepEqual(page.sent("POST", "plan"), [{}]);
  assert.deepEqual(page.asked, [], "there is nothing to replace");
  assert.equal(page.text("plan-working"), "The plan is made.");
  assert.equal(page.id("plan-none").visible, false);

  page.yes = false;
  await page.press("plan-make");
  assert.match(page.asked[0], /replaces the present plan/);
  assert.equal(page.sent("POST", "plan").length, 1);
});

test("the steps, epics and tickets show the score and what is missing", async () => {
  const plan = newPlan();
  plan.tickets[0].title = "<script>alert(1)</script>";
  const page = await open({ plan });
  const scripts = page.root.all().filter((e) => e.tag === "script").length;
  page.warnings = { send: [{ part: "tests", lost: 10, text: "the tests are missing" }] };
  await page.go(1);
  page.sessions[0].stage = "approved"; // something changed, so the page asks again
  await page.go(1);
  const headings = page.id("plan-view").all().filter((e) => e.tag === "h5").map((e) => e.textContent);
  assert.deepEqual(headings.slice(0, 2), ["Step 1: First", "Step 2: Second"]);
  assert.equal(page.has("<script>"), false, "epics are folded at first");
  page.unfold("Epic: Care – 2 tickets", "<script>alert(1)</script> (send) – score 90 of 100, review");
  assert.match(page.text("plan-view"), /What is missingthe tests are missing \(10 points lost\)/);
  assert.match(page.control("Title store").name, /score 100 of 100, ready/);
  assert.equal(page.root.all().filter((e) => e.tag === "script").length, scripts);
  // Without this the microphone would open in voice.mjs.
  assert.equal(page.control("Epic: Care").fire("keydown", { key: " " }), true);
  assert.equal(page.control("Epic: Care").fire("keydown", { key: "a" }), false);
});

test("tickets and epics of a broken plan are shown too", async () => {
  const plan = newPlan();
  plan.epics[1].milestone = "gone";
  plan.epics.push({ ...plan.epics[0] }); // the same key twice
  plan.tickets[1].epic = "nowhere";
  const page = await open({ plan });
  const text = page.text("plan-view");
  assert.match(text, /Epics without a step.*Tickets without an epic/);
  for (const name of ["Title send", "Title store", "Title invite"]) {
    assert.equal(page.id("plan-view").all().filter((e) => e.tag === "summary" && e.textContent.startsWith(name)).length, 1, name);
  }
});

test("the order can be read without a mouse and without colours", async () => {
  const page = await open({ plan: newPlan() });
  const view = page.id("plan-view").all();
  const waves = view.filter((e) => e.tag === "h5" && e.textContent.startsWith("Wave"));
  assert.deepEqual(waves.map((e) => e.textContent), ["Wave 1 of 3: start with these", "Wave 2 of 3: when wave 1 is finished", "Wave 3 of 3: when wave 2 is finished"]);
  const lists = waves.map((e) => e.parent.children[e.parent.children.indexOf(e) + 1]);
  assert.deepEqual(lists.map((e) => e.tag), ["ol", "ol", "ol"]);
  assert.ok(lists.every((e) => e.visible), "nothing has to be unfolded or pointed at");
  assert.deepEqual(lists.map((e) => e.children.map((li) => li.textContent)), [
    ["Title store (store). Waits for nothing."],
    ["Title send (send). Waits for: Title store (store)."],
    ["Title invite (invite). Waits for: Title store (store); Title send (send)."],
  ]);

  // Everything that can be used is a native control with a name, so the Tab key reaches it.
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  for (const e of page.id("plan").all()) {
    if (Object.keys(e.listeners).some((type) => type !== "toggle")) assert.ok(e.native, `${e.tag} listens and is no control`);
    if (e.native) assert.notEqual(e.name.trim(), "", `a ${e.tag} has no name`);
    assert.ok(!e.attributes.has("tabindex") || e.getAttribute("tabindex") === "-1");
  }
  // No rule for the view has a colour of its own, apart from the common lines.
  const rules = css.match(/#plan-view[^{]*\{[^}]*\}/g).join("");
  assert.doesNotMatch(rules, /[^-]color:|background/);
});

test("every field of a ticket can be edited", async () => {
  const page = await open({ plan: newPlan() });
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  assert.equal(page.active().value, "Title send", "the focus goes to the first field to write in");
  const lines = { "What to build": "b1\n\n b2 ", "Acceptance criteria": "c1\nc2", Tests: "t1\nt2", "Not in this ticket": "n1", "Open questions": "o1" };
  for (const [name, text] of Object.entries(lines)) page.field(name).enter(text);
  page.field("Title").enter("New title");
  page.field("Goal").enter("New goal");
  page.field("Risk").enter("high");
  page.field("Title store (store)").enter(false); // waits for
  page.field("Invitations").enter(true);
  page.field("Reminders").enter(false);
  page.field("Key").enter("mail");
  page.field("Epic").enter("share");
  assert.match(page.text("plan-state"), /not saved/);
  assert.match(page.text("plan-view"), /order of the saved plan/);
  assert.match(page.control("New title (mail)").name, /the score comes with saving/);
  await page.press("plan-save");

  const [saved] = page.sent("PUT", "plan");
  assert.deepEqual(saved.tickets[0], {
    key: "mail", epic: "share", title: "New title", goal: "New goal", build: ["b1", " b2 "], acceptance: ["c1", "c2"], tests: ["t1", "t2"],
    not_in: ["n1"], after: [], risk: "high", open: ["o1"], covers: ["Invitations"],
  });
  assert.deepEqual(Object.keys(saved.tickets[0]), Object.keys(newPlan().tickets[0]));
  assert.deepEqual(saved.tickets[2].after, ["store", "mail"], "a new key counts for the others too");
  assert.equal(page.text("plan-working"), "The plan is saved.");
  assert.doesNotMatch(page.text("plan-state"), /not saved/);
  assert.match(page.control("New title (mail)").name, /score 100/);
});

test("a bad key is refused, and one with an issue is fixed", async () => {
  const page = await open({ plan: newPlan(), issues: { store: { number: 7 }, gone: { number: 8 } } });
  page.unfold("Epic: Care", "Title send", "Title store");
  page.control("Edit: Title send").click();
  for (const [key, why] of [["store", /in use/], ["care", /in use/], ["gone", /in use/], ["Big Key", /small letters/], ["", /small letters/]]) {
    page.field("Key").enter(key);
    assert.match(page.text("plan-problem"), why, key);
    assert.equal(page.field("Key").value, "send");
  }
  await page.press("plan-save"); // the reason does not get lost by it
  assert.match(page.text("plan-problem"), /small letters/);
  assert.deepEqual(page.sent("PUT", "plan"), []);
  page.control("Finish editing").click();
  page.control("Edit: Title store").click();
  assert.equal(page.field("Key").getAttribute("readonly"), "");
});

test("tickets can be added, moved to another epic and linked with waits for", async () => {
  const page = await open({ plan: newPlan(), issues: { "ticket-4": { number: 9 } } });
  page.unfold("Epic: Care");
  page.control("Add a ticket: Care").click();
  assert.equal(page.active(), page.field("Title"));
  page.field("Title").enter("Water it");
  page.field("Title invite (invite)").enter(true); // waits for
  page.field("Epic").enter("share");
  assert.equal(page.active(), page.field("Epic"), "the focus moves along");
  assert.equal(page.has("Epic: Share – 2 tickets"), true);
  assert.equal(page.has("Epic: Care – 2 tickets"), true);
  await page.press("plan-save");
  const [{ tickets }] = page.sent("PUT", "plan");
  assert.equal(tickets.length, 4);
  assert.deepEqual([tickets[3].key, tickets[3].epic, tickets[3].title, tickets[3].after], ["ticket-5", "share", "Water it", ["invite"]]);
  assert.match(page.text("plan-view"), /Wave 4 of 4.*Water it \(ticket-5\)\. Waits for: Title invite/);
});

test("taking a ticket out asks first and then takes it out of after of the others", async () => {
  const page = await open({ plan: newPlan() });
  page.unfold("Epic: Care", "Title store");
  page.yes = false;
  page.control("Take out: Title store").click();
  assert.match(page.asked[0], /Title store \(store\).*\n2 tickets wait for it.*Title send \(send\), Title invite \(invite\)/);
  assert.doesNotMatch(page.text("plan-state"), /not saved/, "no changes nothing");
  assert.ok(page.has("Title store"));

  page.yes = true;
  page.control("Take out: Title store").click();
  assert.equal(page.has("Title store"), false);
  assert.equal(page.active(), page.control("Epic: Care"), "the focus stays near");
  await page.press("plan-save");
  const [{ tickets }] = page.sent("PUT", "plan");
  assert.deepEqual(tickets.map(({ key, after }) => [key, after]), [["send", []], ["invite", ["send"]]]);
});

test("only the saved plan without errors is approved, and warnings do not matter", async () => {
  const page = await open({ plan: newPlan() });
  page.warnings = { send: [{ part: "tests", lost: 10, text: "the tests are missing" }] };
  page.problems = [{ key: "send", text: "the ticket has no goal" }];
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Another goal");
  await page.press("plan-approve");
  assert.match(page.text("plan-problem"), /Save your changes first/);
  await page.press("plan-save");
  assert.match(page.text("plan-view"), /Errors to correctsend: the ticket has no goal/);
  assert.match(page.text("plan-state"), /1 error has to be corrected/);
  await page.press("plan-approve");
  assert.match(page.text("plan-problem"), /Correct the errors/);
  assert.deepEqual(page.sent("POST", "approve"), []);

  page.problems = [];
  page.field("Goal").enter("A third goal");
  await page.press("plan-save");
  await page.press("plan-approve");
  assert.deepEqual(page.sent("POST", "approve"), [{ plan_sha256: hashOf(page.sessions[0].plan) }]);
  assert.match(page.text("plan-state"), /This plan is approved/);
});

test("a change after the approval takes it back and the page says so", async () => {
  const page = await open({ plan: newPlan() });
  await page.press("plan-approve");
  assert.match(page.text("plan-state"), /This plan is approved/);
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Another goal");
  assert.match(page.text("plan-state"), /not saved.*Saving a change takes the approval back/);
  await page.press("plan-save");
  assert.match(page.text("plan-state"), /the approval is taken back\. You can approve it\./);
  assert.equal(page.id("plan-state").getAttribute("role"), "status");
  assert.equal(page.sessions[0].stage, "planned");
});

test("a plan that changed elsewhere is shown before it can be approved", async () => {
  const page = await open({ plan: newPlan() });
  const elsewhere = newPlan();
  elsewhere.tickets[1].title = "From elsewhere";
  page.put(page.sessions[0], elsewhere);
  await page.press("plan-approve");
  assert.match(page.text("plan-problem"), /Look at the new plan/);
  assert.equal(page.sessions[0].stage, "planned");
  page.unfold("Epic: Care");
  assert.ok(page.has("From elsewhere"));

  // With edits of one's own nothing is thrown away before the person says so.
  page.unfold("Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Mine");
  page.put(page.sessions[0], newPlan());
  await page.press("plan-save");
  assert.match(page.text("plan-state"), /changed elsewhere/);
  assert.equal(page.field("Goal").value, "Mine");
  await page.press("plan-save"); // a second try does not win either
  assert.equal(page.sessions[0].plan.tickets[0].goal, "Goal send");
  page.yes = false;
  await page.press("plan-drop");
  assert.equal(page.field("Goal").value, "Mine");
  page.yes = true;
  await page.press("plan-drop");
  assert.equal(page.active(), page.id("plan-title"));
  assert.doesNotMatch(page.text("plan-state"), /elsewhere|not saved/);
  page.unfold("Epic: Care");
  assert.ok(page.has("Title store"));
});

test("unsaved edits survive a rename, another session and typing during a save", async () => {
  const page = await open({ plan: newPlan() }, {});
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Mine");
  const before = page.sent("GET", "readiness").length;
  page.id("rename-name").value = "Renamed";
  page.id("rename-form").fire("submit");
  await settle();
  assert.equal(page.text("session-title"), "Renamed");
  assert.equal(page.field("Goal").value, "Mine");
  assert.equal(page.sent("GET", "readiness").length, before, "a rename does not ask for the plan again");
  await page.go(2);
  assert.equal(page.id("plan-none").visible, true);
  assert.equal(page.id("plan-view").visible, false);
  await page.go(1);
  assert.equal(page.field("Goal").value, "Mine");

  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  page.id("plan-save").click();
  await settle();
  page.field("Goal").enter("Mine and more");
  page.gate = null;
  release();
  await settle();
  assert.equal(page.sessions[0].plan.tickets[0].goal, "Mine");
  assert.equal(page.field("Goal").value, "Mine and more");
  assert.equal(page.active(), page.field("Goal"));
  assert.match(page.text("plan-state"), /^Your changes are not saved/);
  await page.press("plan-save");
  assert.equal(page.sessions[0].plan.tickets[0].goal, "Mine and more");
});

test("a failed call keeps the edits and can be repeated", async () => {
  const page = await open({ plan: newPlan() });
  page.unfold("Epic: Care", "Title send");
  page.control("Edit: Title send").click();
  page.field("Goal").enter("Mine");
  page.down = true;
  await page.press("plan-save");
  assert.match(page.text("plan-problem"), /does not answer/);
  assert.equal(page.id("plan-save").getAttribute("aria-disabled"), null);
  page.sessions[0].stage = "approved"; // makes the page ask for the plan, which fails
  page.down = false;
  await page.press("plan-save");
  assert.equal(page.sessions[0].plan.tickets[0].goal, "Mine");
  assert.equal(page.text("plan-problem"), "");

  const other = await open({}, { plan: newPlan() });
  const real = globalThis.fetch;
  globalThis.fetch = async (url, more) => (url.endsWith("readiness") ? { ok: false, status: 500, json: async () => ({ error: "Broken." }) } : real(url, more));
  await other.go(2);
  assert.equal(other.text("plan-problem"), "Broken.");
  globalThis.fetch = real;
  await other.press("plan-load");
  assert.equal(other.text("plan-problem"), "");
  assert.ok(other.has("Epic: Care"));
  assert.equal(other.id("plan-load").visible, false);
});

test("a double key and blank lines do no harm", () => {
  const plan = newPlan();
  plan.tickets.push(ticket("store"));
  const [send, store] = plan.tickets;
  renameTicket(plan, store, "disk");
  assert.deepEqual(send.after, ["store"], "the other one still has the key");
  takeOut(plan, store);
  assert.deepEqual(send.after, ["store"]);
  assert.equal(keyProblem(plan, send, "send"), "");
  assert.deepEqual(linesOf(" a \n\n \nb"), [" a ", "b"]);
  assert.equal(addTicket(plan, "care", []).key, "ticket-4");
});
