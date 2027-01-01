// Runs the real page, index.html with app.mjs, while a step runs that this page or another one started. Document, clock and
// server are written here and know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { timeText } from "./step.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tag, tagName: tag.toUpperCase(), attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "", writes: 0 });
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
    this.writes++;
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
  scrollIntoView() {}
  setPointerCapture() {}
  requestSubmit() { this.fire("submit"); }
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  fire(type, more = {}) {
    const event = { type, target: this, preventDefault() {}, stopPropagation() {}, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
  }
  // click does what a person can do: only visible buttons.
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click", { detail: 0 });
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
      element.checked = element.attributes.has("checked");
      at.append(element);
      if (!voidTags.has(tag)) at = element;
    }
  }
  return root;
}

const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };

const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const start = Date.UTC(2026, 0, 1, 12);
const plan = {
  summary: "", milestones: [{ key: "m1", title: "First", goal: "" }], epics: [{ key: "care", title: "Care", goal: "", milestone: "m1" }],
  tickets: [{ key: "send", epic: "care", title: "Send", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: [], covers: [] }],
};
const spec = { last: 0, requirements: [] };
const nothing = { running: false, name: "" };
const running = (name, more = {}) => ({ running: true, name, began: new Date(start - 65_000).toISOString(), ...more });

let loads = 0;

// open loads the page with one session. step is what GET step says, and answers has more answers, by the call: an array
// with status and body, or a function that returns one.
async function open(t, { step = nothing, answers = {}, visibilityState = "visible", ...more } = {}) {
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval", "Date"], now: start });
  const page = { focused: null, step, answers, calls: [], listeners: {}, visibilityState };
  page.session = { id, title: "Plants", stage: "interview", created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: { in_scope: ["Reminders"] }, approvals: {}, issues: {}, ...more };
  page.root = parse(page);
  const ids = new Map(page.root.all().map((e) => [e.getAttribute("id"), e]));
  page.id = (name) => ids.get(name) ?? null;
  page.text = (name) => page.id(name).textContent;
  page.off = (name) => page.id(name).getAttribute("aria-disabled") === "true";
  page.count = (call) => page.calls.filter((one) => one === call).length;
  page.asked = () => page.count(`GET ${api}/step`);
  page.tick = async (ms) => { t.mock.timers.tick(ms); await settle(); };
  page.press = async (name) => { page.id(name).click(); await settle(); };
  page.write = async (text) => { page.id("message").value = text; page.id("message").fire("input"); await page.press("send"); };
  page.turn = async (state) => { page.visibilityState = state; for (const listener of page.listeners.visibilitychange) listener(); await settle(); };
  const answer = async (call) => {
    if (page.answers[call]) return typeof page.answers[call] === "function" ? page.answers[call]() : page.answers[call];
    switch (call) {
      case "GET api/sessions": return [200, [page.session]];
      case `GET ${api}`: return [200, page.session];
      case `GET ${api}/step`: return [200, page.step];
      case `GET ${api}/readiness`: return [200, { plan, plan_sha256: "h", approved: false, problems: [], scores: [{ key: "send", score: 100, result: "ready", problems: [] }], waves: [["send"]] }];
      default: return [404, { error: "There is none." }];
    }
  };
  globalThis.fetch = async (url, { method }) => {
    page.calls.push(`${method} ${url}`);
    const [status, value] = await answer(`${method} ${url}`);
    return Response.json(value, { status });
  };
  globalThis.document = {
    title: "", getElementById: page.id, createElement: (tag) => new Element(page, tag),
    addEventListener: (type, listener) => (page.listeners[type] ??= []).push(listener),
    get visibilityState() { return page.visibilityState; },
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  globalThis.window = { addEventListener() {}, confirm: () => true };
  globalThis.location = { pathname: "/", hash: `#/s/${id}` };
  await import(`./app.mjs?step=${++loads}`);
  await settle();
  return page;
}

// later returns an answer that waits, and the function that gives it.
function later() {
  let give;
  const wait = new Promise((resolve) => { give = resolve; });
  return [() => wait, async (...answer) => { give(answer); await settle(); }];
}

test("a plan that is being made is shown and the plan appears when it is done", async (t) => {
  const page = await open(t, { step: running("plan") });
  assert.equal(page.id("step").visible, true);
  assert.equal(page.text("step-name"), "Ideamill is making the plan.");
  assert.match(page.text("step-time"), /1 min 5 s/);
  assert.equal(page.id("step-stop").visible, true);
  await page.tick(2000);
  assert.match(page.text("step-time"), /1 min 7 s/);
  assert.equal(page.asked(), 2);
  assert.equal(page.id("plan-view").visible, false);

  page.step = nothing;
  page.session = { ...page.session, plan, stage: "planned" };
  await page.tick(2000);
  assert.equal(page.id("step").visible, false);
  assert.equal(page.text("step-news"), "Making the plan has ended.");
  assert.equal(page.id("plan-view").visible, true);
  assert.match(page.text("plan-view"), /Send/);
  const asked = page.asked();
  await page.tick(20_000);
  assert.equal(page.asked(), asked, "nothing runs any more");
});

test("stop ends the running step and the page says so", async (t) => {
  const page = await open(t, { step: running("plan"), answers: { [`POST ${api}/step/stop`]: () => [200, page.step] } });
  await page.press("step-stop"); // the server needs a moment
  assert.equal(page.count(`POST ${api}/step/stop`), 1);
  assert.match(page.text("step-name"), /stopping/);
  page.step = nothing;
  await page.tick(2000);
  assert.equal(page.id("step").visible, false);
  assert.match(page.text("step-news"), /^Making the plan was stopped\./);
  assert.notEqual(page.id("step-news").className, "spoken", "everybody sees it");
  assert.equal(page.focused, page.id("session-title"), "the focus is not lost with the button");
});

test("a stop that is answered when nothing runs any more is still a stop", async (t) => {
  const page = await open(t, { step: running("plan") });
  page.answers[`POST ${api}/step/stop`] = () => { page.step = nothing; return [200, nothing]; };
  await page.press("step-stop");
  assert.equal(page.id("step").visible, false);
  assert.match(page.text("step-news"), /^Making the plan was stopped\./);

  t.mock.timers.reset();
  const other = await open(t, { step: running("improve"), plan, specs: { h: spec }, revisions: {}, stage: "planned" });
  other.answers[`POST ${api}/improve/stop`] = () => {
    other.step = nothing;
    other.session = { ...other.session, revisions: { one: { plan_sha256: "h", spec, stop: "stopped", rounds: 1 } } };
    return [200, { running: false, round: 0, limit: 0, calls: 0 }];
  };
  await other.press("writespec-stop");
  assert.match(other.text("step-news"), /^Improving the specification was stopped\./);
});

test("a step that was done before the stop is not called stopped", async (t) => {
  const page = await open(t, { step: running("plan") });
  page.answers[`POST ${api}/step/stop`] = () => {
    page.step = nothing;
    page.session = { ...page.session, plan, stage: "planned" };
    return [200, nothing];
  };
  await page.press("step-stop");
  assert.equal(page.text("step-news"), "Making the plan has ended.");
  assert.equal(page.id("plan-view").visible, true);

  t.mock.timers.reset();
  const other = await open(t, { step: running("improve"), plan, specs: { h: spec }, revisions: {}, stage: "planned" });
  other.answers[`POST ${api}/improve/stop`] = () => {
    other.step = nothing;
    other.session = { ...other.session, revisions: { one: { plan_sha256: "h", spec, stop: "passed", rounds: 1 } } };
    return [200, { running: false, round: 0, limit: 0, calls: 0 }];
  };
  await other.press("writespec-stop");
  assert.equal(other.text("step-news"), "Improving the specification has ended.");
});

test("a run of Quick start is stopped by its own route, and feedback of another page has no stop", async (t) => {
  const page = await open(t, { step: running("quick"), answers: { [`POST ${api}/quick/stop`]: [200, { state: "running" }] } });
  await page.press("step-stop");
  assert.equal(page.count(`POST ${api}/quick/stop`), 1);
  assert.equal(page.count(`POST ${api}/step/stop`), 0);
  page.step = running("feedback");
  await page.tick(2000);
  assert.equal(page.text("step-name"), "Ideamill is reading your feedback.");
  assert.equal(page.id("step-stop").visible, false);
});

test("an improvement of another page shows its round and can be stopped", async (t) => {
  const revisions = { one: { plan_sha256: "h", spec, stop: "stopped", rounds: 2, time: "2026-01-01T00:00:00Z" } };
  const page = await open(t, {
    step: running("improve"), plan, specs: { h: spec }, revisions: {}, stage: "planned",
    answers: {
      [`GET ${api}/improve`]: [200, { running: true, round: 1, limit: 3, calls: 4 }],
      [`POST ${api}/improve/stop`]: [200, { running: true, round: 2, limit: 3, calls: 5 }],
    },
  });
  assert.match(page.text("step-name"), /improving the specification/);
  assert.match(page.text("writespec-working"), /Round 1 of at most 3, 4 calls/);
  page.answers[`GET ${api}/improve`] = [200, { running: true, round: 2, limit: 3, calls: 5 }];
  await page.tick(2000);
  assert.match(page.text("writespec-working"), /Round 2 of at most 3/);
  assert.equal(page.id("writespec-stop").visible, true);
  await page.press("writespec-stop");
  assert.equal(page.count(`POST ${api}/improve/stop`), 1);

  page.step = nothing;
  page.session = { ...page.session, revisions };
  await page.tick(2000);
  assert.match(page.text("step-news"), /was stopped\. The best specification so far was kept/);
  assert.equal(page.id("writespec-stop").visible, false);
  assert.equal(page.text("writespec-working"), "");
  assert.match(page.text("writespec-ended"), /you stopped it/);
});

test("nothing is asked again when nothing runs", async (t) => {
  for (const answer of [[200, nothing], [404, { error: "There is none." }], [200, { id, title: "Plants" }]]) {
    t.mock.timers.reset();
    const page = await open(t, { answers: { [`GET ${api}/step`]: answer } });
    assert.equal(page.asked(), 1);
    await page.tick(60_000);
    assert.equal(page.asked(), 1);
    assert.equal(page.id("step").visible, false);
    assert.equal(page.text("step-news"), "");
  }
});

test("a step of this page shows its time and only its begin and end are announced", async (t) => {
  const [wait, give] = later();
  const page = await open(t, { answers: { [`POST ${api}/plan`]: wait } });
  await page.press("plan-make");
  assert.equal(page.text("step-name"), "Ideamill is making the plan.");
  assert.equal(page.id("plan-working").visible, false, "the line takes the place of the sentence");
  const news = page.id("step-news");
  assert.equal(news.getAttribute("role"), "status");
  assert.equal(news.textContent, "Ideamill is making the plan.");
  const live = (e) => { for (let at = e; at; at = at.parent) if (["status", "alert"].includes(at.getAttribute("role"))) return true; return false; };
  assert.equal(live(page.id("step-time")), false);
  const writes = news.writes;
  for (let i = 0; i < 61; i++) await page.tick(1000);
  assert.match(page.text("step-time"), /1 min 1 s/);
  assert.equal(news.writes, writes, "no second is announced");
  assert.equal(page.asked(), 1, "the answer of the step says when it ends");

  page.session = { ...page.session, plan, stage: "planned" };
  await give(200, page.session);
  assert.equal(news.textContent, "Making the plan has ended.");
  assert.equal(page.id("step").visible, false);
  assert.equal(page.id("plan-working").visible, true);
  assert.equal(page.text("plan-working"), "The plan is made.");
});

test("stop ends a whole list of steps that this page started", async (t) => {
  const [wait, give] = later();
  const page = await open(t, {
    plan, stage: "planned", specs: {}, revisions: {}, reviews: {},
    answers: { [`POST ${api}/spec`]: wait, [`POST ${api}/step/stop`]: [200, running("requirements")] },
  });
  await page.press("writespec-send");
  assert.equal(page.text("step-name"), "Ideamill is writing the specification.");
  await page.press("step-stop");
  assert.equal(page.count(`POST ${api}/step/stop`), 1);
  page.session = { ...page.session, specs: { h: spec } }; // even if the step was faster, the next one does not begin
  await give(200, { spec, plan_sha256: "h" });
  assert.equal(page.count(`POST ${api}/design`), 0);
  assert.equal(page.count(`POST ${api}/review`), 0);
  assert.match(page.text("step-news"), /^Writing the specification was stopped\./);
});

test("stop between two steps of the list says that it was stopped", async (t) => {
  const [wait, give] = later();
  const page = await open(t, {
    plan, stage: "planned", specs: {}, revisions: {}, reviews: {},
    answers: { [`GET ${api}/readiness`]: wait, [`POST ${api}/step/stop`]: [200, nothing] },
  });
  await page.press("writespec-send");
  await page.press("step-stop");
  await give(200, { plan, plan_sha256: "h", approved: false, problems: [], scores: [], waves: [] });
  assert.equal(page.count(`POST ${api}/spec`), 0);
  assert.match(page.text("step-news"), /^Writing the specification was stopped\./);
});

test("stop gives up proposals for changes of the plan", async (t) => {
  const page = await open(t, { plan, stage: "planned" });
  const fetch = globalThis.fetch;
  globalThis.fetch = (url, more) => (more.method === "POST" && url === `${api}/plan`
    ? new Promise((_, reject) => { more.signal.addEventListener("abort", () => reject(more.signal.reason)); }) : fetch(url, more));
  page.id("instruct").value = "Split the ticket";
  await page.press("instruct-send");
  await page.press("step-stop");
  assert.equal(page.id("step").visible, false);
  assert.match(page.text("plan-problem"), /You stopped this/);
  assert.equal(page.id("instruct").value, "Split the ticket");
});

test("a hidden page does not ask and asks again when it is visible", async (t) => {
  const page = await open(t, { step: running("plan") });
  await page.turn("hidden");
  await page.tick(20_000);
  assert.equal(page.asked(), 1);
  await page.turn("visible");
  assert.equal(page.asked(), 2);
  await page.tick(2000);
  assert.equal(page.asked(), 3);

  // A page that is opened in the background asks when somebody looks at it.
  t.mock.timers.reset();
  const other = await open(t, { visibilityState: "hidden" });
  await other.tick(20_000);
  assert.equal(other.asked(), 0);
  other.session = { ...other.session, plan, stage: "planned" };
  await other.turn("visible");
  assert.equal(other.asked(), 1);
  assert.equal(other.id("plan-view").visible, true, "what ended meanwhile is there");
  await other.tick(20_000);
  assert.equal(other.asked(), 1);
});

test("buttons that would be refused are marked while a step runs", async (t) => {
  const page = await open(t, {
    step: running("code"), plan, stage: "published", specs: { h: spec }, revisions: {}, repo: "a/b",
    answers: { [`GET ${api}/quality`]: [200, { plan_sha256: "h", score: 90, threshold: 90, categories: [], findings: [], failed: [], checks: [], review_outdated: true }] },
  });
  const refused = ["send", "plan-make", "instruct-send", "code-send", "writespec-send", "writespec-improve", "quality-review", "feedback-send"];
  for (const name of refused) assert.equal(page.off(name), true, name);
  assert.equal(page.off("plan-save"), false, "saving works meanwhile");
  page.id("feedback-text").value = page.id("instruct").value = "Good";
  await page.write("Hello");
  for (const name of refused.slice(1)) await page.press(name);
  assert.deepEqual(page.calls.filter((call) => call.startsWith("POST") && !call.endsWith("/progress")), []);
  assert.equal(page.id("message").value, "Hello");
  page.step = nothing;
  await page.tick(2000);
  for (const name of refused) assert.equal(page.off(name), false, name);
});

test("the problem of a step that ended is shown", async (t) => {
  const page = await open(t, { step: running("plan") });
  page.step = { ...nothing, problem: "Try again: the model gave no usable answer." };
  await page.tick(2000);
  assert.equal(page.text("step-problem"), "Try again: the model gave no usable answer.");
  assert.equal(page.id("step-problem").getAttribute("role"), "alert");
  assert.equal(page.id("step").visible, false);

  // The same when it ended before the page was loaded again.
  t.mock.timers.reset();
  const other = await open(t, { step: { ...nothing, problem: "It failed." } });
  assert.equal(other.text("step-problem"), "It failed.");
});

test("a message refused because of a running step loses its error when the step ends", async (t) => {
  const refusal = "Wait until the plan is made, then send this again.";
  const page = await open(t, { answers: { [`POST ${api}/messages`]: [409, { error: refusal }] } });
  page.step = running("plan"); // another page started it
  await page.write("Also for the office");
  assert.equal(page.text("failure"), refusal);
  assert.equal(page.text("step-name"), "Ideamill is making the plan.");
  await page.tick(2000);
  assert.equal(page.text("failure"), refusal);
  page.step = nothing;
  await page.tick(2000);
  assert.equal(page.text("failure"), "");
  assert.equal(page.id("message").value, "Also for the office");

  // An error of another kind stays.
  page.answers[`POST ${api}/messages`] = [502, { error: "The model failed." }];
  await page.press("send");
  await page.tick(20_000);
  assert.equal(page.text("failure"), "The model failed.");
});

test("a server that is away for a moment does not end the asking", async (t) => {
  const page = await open(t, { step: running("plan") });
  page.answers[`GET ${api}/step`] = () => { throw new TypeError("Failed to fetch"); };
  await page.tick(2000);
  assert.equal(page.id("step").visible, true);
  delete page.answers[`GET ${api}/step`];
  page.step = nothing;
  page.session = { ...page.session, plan, stage: "planned" };
  await page.tick(2000);
  assert.equal(page.id("plan-view").visible, true);
});

test("the time is written in words that fit its length", () => {
  assert.deepEqual([-5000, 0, 59_999, 60_000, 3_720_000].map(timeText), ["0 s", "0 s", "59 s", "1 min 0 s", "1 h 2 min"]);
});
