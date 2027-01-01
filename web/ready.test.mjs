// Runs quality.mjs and publish.mjs with the places of index.html: the mandatory checks with their links, and the warning
// when something is published that is not ready.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startPublish } from "./publish.mjs";
import { sectionOf, startQuality } from "./quality.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const plan = { summary: "", milestones: [], epics: [], tickets: [] };
const session = { id, stage: "approved", repo: "octo/shop", plan, specs: { h: { last: 1, requirements: [] } }, brief: {}, statements: {}, issues: {} };
const question = "Who waters <b>them</b>?";
const checks = [
  { name: "score", text: "The score reaches the threshold", ok: true, reasons: [] },
  { name: "open", text: "No question is left", ok: false, reasons: [{ place: "Interview", text: question }, { place: "send", text: "Which server?" }] },
  { name: "scenarios", text: "Every critical scenario is complete", ok: false, reasons: [{ place: "R1.1", text: "It has no test." }] },
];

class Element {
  constructor(tag) { Object.assign(this, { tag, nodes: [], hidden: false, className: "", attributes: {}, listeners: {}, dataset: {}, calls: [] }); }
  get textContent() { return this.nodes.map((node) => node.textContent ?? node).join(""); }
  set textContent(text) { this.nodes = text ? [text] : []; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  setAttribute(name, value) { this.attributes[name] = value; }
  removeAttribute(name) { delete this.attributes[name]; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  contains() { return false; }
  scrollIntoView() { this.calls.push("scroll"); }
  focus() { this.calls.push("focus"); }
  all(tag) { return this.nodes.flatMap((node) => (node instanceof Element ? [...(node.tag === tag ? [node] : []), ...node.all(tag)] : [])); }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open makes the page. answers has what the server says for the end of an address.
function open(t, answers) {
  const ids = new Map();
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="([a-z-]+)"/g)) ids.set(name, new Element(tag));
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: (name) => ids.get(name), createElement: (tag) => new Element(tag), activeElement: null };
  globalThis.location = { pathname: "/", hash: `#/s/${id}` };
  globalThis.fetch = async (url) => Response.json(answers[url.split("/").at(-1)]);
  return (name) => ids.get(name);
}

const quality = (more) => ({ quality: { score: 97, threshold: 90, categories: [], findings: [], failed: [], ...more } });

test("the page lists each check with yes or no and every reason as text", async (t) => {
  const at = open(t, quality({ checks }));
  startQuality().show(session);
  await settle();
  const list = at("quality-checks");
  assert.equal(list.hidden, false);
  assert.deepEqual(list.nodes.map((node) => node.textContent.slice(0, 4).replace(/:.*/, "")), ["Yes", "No", "No"]);
  assert.ok(list.textContent.includes(question));
  assert.ok(list.textContent.includes("Which server?"));
  assert.equal(list.all("b").length, 0);
});

test("a link scrolls to the place, moves the focus and keeps the address", async (t) => {
  const at = open(t, quality({ checks }));
  startQuality().show(session);
  await settle();
  const links = at("quality-checks").all("a");
  const targets = ["quality-title", "chat-title", "plan-title", "requirements-title"];
  assert.equal(links.length, targets.length);
  links.forEach((link, i) => {
    let stopped = false;
    link.listeners.click({ preventDefault() { stopped = true; } });
    assert.ok(stopped, link.textContent);
    assert.deepEqual(at(targets[i]).calls, ["scroll", "focus"], targets[i]);
    assert.equal(link.attributes.href, `#/s/${id}`); // in a new tab it opens this session
  });
  assert.equal(globalThis.location.hash, `#/s/${id}`);
});

test("each place can get the focus", () => {
  const places = ["specification", "score", "requirements", "scenarios", "success", "open", "assumptions", "trace", "plan", "files", "a_new_one"];
  const titles = [...places.map((name) => sectionOf(name)), sectionOf("open", "Interview"), sectionOf("open", "Brief")];
  for (const title of titles) assert.match(html, new RegExp(`id="${title}" tabindex="-1"`), title);
});

test("without checks there is no empty list", async (t) => {
  const at = open(t, quality());
  startQuality().show(session);
  await settle();
  assert.equal(at("quality-checks").hidden, true);
});

test("publishing shows the warning and stays possible", async (t) => {
  const warning = `The specification is not ready: ${question}`;
  const report = {
    dry_run: true, repo: "octo/shop", public: false, labels: ["ideamill-ticket"], created: [{ key: "send", title: "Send" }], updated: [], edited: [],
    closed: [], missing: [], dropped: [], sub_issues: [], blocked_by: [], not_linked: [], doubles: [],
  };
  const answers = { readiness: { plan, plan_sha256: "h" }, publish: { ...report, warning } };
  const at = open(t, answers);
  const publish = startPublish(() => {});
  publish.show(session);
  assert.equal(at("publish-warning").textContent, "");
  at("publish-look").listeners.click();
  await settle();
  assert.equal(at("publish-problem").textContent, "");
  assert.equal(at("publish-warning").textContent, warning);
  assert.equal(at("publish-send").attributes["aria-disabled"], undefined);

  answers.publish = report;
  at("publish-look").listeners.click();
  await settle();
  assert.equal(at("publish-warning").textContent, "");
});
