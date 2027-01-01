// Runs quality.mjs with the places of index.html while the last review is for an older text: the notice, and the button
// that reviews again.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { outdatedText, startQuality } from "./quality.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const api = `api/sessions/${id}`;
const session = { id, plan: { tickets: [] }, specs: { h: { requirements: [] } }, reviews: { old: { plan_sha256: "h", findings: [] } } };
const reviewed = { ...session, reviews: { ...session.reviews, now: { plan_sha256: "h", findings: [] } } };
const sentence = "The last review was for an older text. Review it again before you trust these points.";

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], hidden: false, className: "", attributes: {}, focused: 0 }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  setAttribute(name, value) { this.attributes[name] = value; }
  removeAttribute(name) { delete this.attributes[name]; }
  focus() { this.focused++; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open shows the session with an outdated review. page.review answers the review; the server then has page.stored.
async function open(t) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(quality[a-z-]*)"/g)) ids.set(name, new Element(tag));
  const page = { calls: [], changed: [], stored: session, at: (name) => ids.get(name) };
  page.outdated = () => page.stored === session;
  page.report = () => Response.json({
    plan_sha256: "h", score: 100, threshold: 90, failed: [], findings: [], categories: [], checks: [], review_outdated: page.outdated(),
  });
  page.review = () => {
    page.stored = reviewed;
    return page.report();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag), activeElement: null };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    page.calls.push(body ? [`${method} ${url}`, JSON.parse(body)] : [`${method} ${url}`]);
    if (method === "POST") return page.review();
    return url.endsWith("/quality") ? page.report() : Response.json(page.stored);
  };
  page.part = startQuality((next) => {
    page.changed.push(next);
    page.part.show(next);
  });
  page.press = () => page.at("quality-review").onclick();
  page.part.show(session);
  await settle();
  page.calls.length = 0;
  return page;
}

function wantNotice(page, on) {
  assert.equal(page.at("quality-outdated").textContent, on ? sentence : "");
  assert.equal(page.at("quality-review").hidden, !on);
  assert.equal(page.at("quality-approval").textContent, on ? sentence : "");
  assert.equal(page.at("quality-approval").hidden, !on);
}

test("the notice stands beside the score and beside the approval", async (t) => {
  assert.equal(outdatedText, sentence);
  assert.match(html, /<button id="quality-review" type="button"[^>]*>Review again<\/button>/);
  const order = ["plan-approve", "quality-approval", "instruct-box", "quality-state", "quality-outdated", "quality-review", "quality-checks"];
  const places = order.map((name) => html.indexOf(`id="${name}"`));
  assert.ok(places.every((place, i) => place > (places[i - 1] ?? 0)), places.join());
  wantNotice(await open(t), true);
});

test("a press runs one review and nothing else, and the notice goes away", async (t) => {
  const page = await open(t);
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const review = page.review;
  page.review = async () => {
    await gate;
    return review();
  };
  const button = page.at("quality-review");
  globalThis.document.activeElement = button;
  page.press();
  page.press(); // while it runs
  await settle();
  assert.deepEqual(page.calls, [[`POST ${api}/review`, { plan_sha256: "h" }]]);
  assert.equal(button.attributes["aria-disabled"], "true");
  assert.notEqual(page.at("quality-reviewing").textContent, "");
  release();
  await settle();
  assert.deepEqual(page.calls.map(([name]) => name), [`POST ${api}/review`, `GET ${api}`, `GET ${api}/quality`]);
  assert.deepEqual(page.changed, [reviewed]);
  wantNotice(page, false);
  assert.equal(page.at("quality-reviewing").textContent, "");
  assert.equal(page.at("quality-title").focused, 1); // the button is gone
});

test("a review that fails says why, and the next press tries again", async (t) => {
  const page = await open(t);
  const review = page.review;
  page.review = () => Response.json({ error: "Start Ideamill with a model." }, { status: 503 });
  page.press();
  await settle();
  assert.equal(page.at("quality-problem").textContent, "Start Ideamill with a model.");
  assert.equal(page.at("quality-review").attributes["aria-disabled"], undefined);
  assert.equal(page.changed.length, 0);
  wantNotice(page, true);
  page.review = review;
  page.press();
  await settle();
  assert.equal(page.at("quality-problem").textContent, "");
  wantNotice(page, false);
});

test("a review of a session that is no longer shown changes nothing", async (t) => {
  const page = await open(t);
  page.press();
  page.part.show(null);
  await settle();
  assert.equal(page.changed.length, 0);
  assert.equal(page.at("quality").hidden, true);
  wantNotice(page, false);
});

test("the notice goes away without a review when the change is taken back", async (t) => {
  const page = await open(t);
  page.outdated = () => false;
  page.part.show({ ...session, specs: { h: { requirements: [], last: 1 } } });
  await settle();
  assert.deepEqual(page.calls, [[`GET ${api}/quality`]]);
  wantNotice(page, false);
});
