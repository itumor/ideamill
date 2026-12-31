// Runs code.mjs with the controls of index.html against a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { allowText, startCode, whatWasFound } from "./code.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const names = Array.from({ length: 20 }, (_, i) => ({ path: `part${i}.go`, reason: i < 12 ? "It matters" : "At most 12 files are read." }));
const found = {
  commit: "c0ffee1234", private: false, allowed: false, files: names.slice(0, 12), left_out: names.slice(12),
  evidence: [{ id: "E1", file: "part0.go", line: 3, quote: "<b>func</b>", says: "It starts here" }],
};
const refused = { commit: "", private: true, allowed: false, files: [], left_out: [], evidence: [] };

class Element {
  constructor(tag) { Object.assign(this, { tag, attributes: new Map(), children: [], listeners: {}, hidden: false, checked: false, textContent: "" }); }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  get text() { return [this.textContent, ...this.children.map((c) => c.text)].join("\n"); }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open shows a session. page.answer is what the server says to the button; page.session is what it has stored.
async function open(t, more = {}) {
  const page = { sent: [], ids: new Map(), health: { ok: true, llm_sends_to: "Anthropic" }, session: { id, plan: { summary: "Plants" }, repo: "octo/shop", code: {}, ...more } };
  for (const [, tag, name] of html.matchAll(/<([a-z0-9]+) id="(code[a-z-]*)"/g)) page.ids.set(name, new Element(tag));
  page.at = (name) => page.ids.get(name);
  page.store = (code) => { page.session = { ...page.session, code: { "octo/shop": code } }; };
  page.answer = () => {
    page.store(found);
    return Response.json(page.session);
  };
  page.press = async () => {
    page.at("code-send").listeners.click();
    await settle();
  };
  page.tick = (on) => {
    page.at("code-allow").checked = on;
    page.at("code-allow").listeners.change();
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at, createElement: (tag) => new Element(tag) };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    if (url === "api/health") return Response.json(page.health);
    if (method === "GET") return Response.json(page.session);
    page.sent.push([`${method} ${url}`, JSON.parse(body)]);
    return page.answer();
  };
  page.part = startCode((session) => page.part.show(session));
  page.part.show(page.session);
  await settle();
  return page;
}

test("the button stands below the plan and needs a plan and a repo on GitHub", async (t) => {
  assert.match(html, /<button id="code-send" type="button"[^>]*>Read the code<\/button>/);
  assert.ok(html.indexOf('id="plan"') < html.indexOf('id="code"') && html.indexOf('id="code"') < html.indexOf('id="publish"'));
  const page = await open(t);
  assert.equal(page.at("code").hidden, false);
  assert.equal(page.at("code-choice").hidden, true);
  for (const more of [{ plan: undefined }, { repo: "" }, { repo: "gitlab.com/octo/shop" }]) {
    page.part.show({ ...page.session, ...more });
    assert.equal(page.at("code").hidden, true);
  }
  page.part.show(null);
  assert.equal(page.sent.length, 0);
});

test("the page names the files that were left out", async (t) => {
  const page = await open(t);
  await page.press();
  assert.deepEqual(page.sent, [[`POST api/sessions/${id}/evidence`, { repo: "octo/shop" }]]);
  const [read, leftOut, says] = page.at("code-read").children;
  assert.match(read.text, /that were read at commit c0ffee1/);
  assert.match(leftOut.text, /left out/);
  for (const { path } of found.files) assert.ok(read.text.includes(`${path}: `) && !leftOut.text.includes(`${path}: `), path);
  for (const { path } of found.left_out) assert.ok(leftOut.text.includes(`${path}: At most 12 files are read.`), path);
  assert.match(says.text, /E1: It starts here \(part0\.go, line 3\)\n<b>func<\/b>/);
});

test("the tick for a private repo says who gets the code", async (t) => {
  const page = await open(t);
  page.answer = () => {
    page.store(refused);
    return Response.json({ error: "Allow it first: no code was read." }, { status: 403 });
  };
  await page.press();
  assert.match(page.at("code-problem").textContent, /no code was read/);
  assert.match(page.at("code-read").children[0].text, /No code was read/);
  assert.equal(page.at("code-choice").hidden, false);
  assert.equal(page.at("code-allow").checked, false);
  assert.match(page.at("code-allow-label").textContent, /octo\/shop.*Anthropic/);

  page.tick(true);
  page.part.show(page.session); // something else was drawn meanwhile
  assert.equal(page.at("code-allow").checked, true);
  page.answer = () => {
    page.store({ ...found, private: true, allowed: true });
    return Response.json(page.session);
  };
  await page.press();
  assert.deepEqual(page.sent.at(-1)[1], { repo: "octo/shop", allow: true });
  assert.equal(page.at("code-problem").textContent, "");
  assert.equal(page.at("code-allow").checked, true);
  assert.match(allowText("octo/shop", ""), /stays on this machine/);
});

test("a tick for one repo is none for another", async (t) => {
  const page = await open(t, { code: { "octo/shop": refused, "octo/other": refused } });
  page.tick(true);
  page.part.show({ ...page.session, repo: "octo/other" });
  await settle();
  assert.equal(page.at("code-allow").checked, false);
  assert.match(page.at("code-allow-label").textContent, /octo\/other/);
  await page.press();
  assert.deepEqual(page.sent[0][1], { repo: "octo/other" });
});

test("an error is shown and what was found stays", async (t) => {
  const page = await open(t, { code: { "octo/shop": found } });
  page.answer = () => Response.json({ error: "Try again: GitHub took too long." }, { status: 504 });
  await page.press();
  assert.equal(page.at("code-problem").textContent, "Try again: GitHub took too long.");
  assert.equal(page.at("code-read").children.length, 3);
});

test("a session without code shows nothing", () => {
  for (const session of [{}, { repo: "octo/shop" }, { repo: "octo/shop", code: { "octo/other": found } }]) assert.deepEqual(whatWasFound(session), []);
});
