// Runs repo.mjs against the controls of index.html, with a small document and a server
// written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { repoIn, startRepo, whatWasRead } from "./repo.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");

class Element {
  constructor() { Object.assign(this, { nodes: [], attributes: new Map(), listeners: {}, value: "" }); }
  get textContent() { return this.nodes.map((n) => (n instanceof Element ? n.textContent : n)).join("\n"); }
  set textContent(text) { this.nodes = text === "" ? [] : [String(text)]; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
}

const content = {
  files: [{ path: "README.md", text: "x", cut: true }, { path: "AGENTS.md", text: "y", cut: false }],
  names: ["README.md", "AGENTS.md", "go.mod"], languages: ["Go", "CSS"], issues: [],
  open_issues: 2, more_issues: false, left_out: true,
  facts: [{ what: "It is a <b>shop</b>", file: "README.md" }],
};
const empty = { files: [], names: [], languages: [], issues: [], open_issues: 0, more_issues: false, left_out: false, facts: [] };

const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(setImmediate); };

function open(session) {
  const elements = new Map();
  const page = { calls: [], reply: null, gate: null, shown: [] };
  page.id = (id) => {
    assert.ok(html.includes(`id="${id}"`), `index.html has no ${id}`);
    if (!elements.has(id)) elements.set(id, new Element());
    return elements.get(id);
  };
  page.submit = (name) => {
    page.id("repo-name").value = name;
    let prevented = false;
    page.id("repo-form").listeners.submit({ preventDefault() { prevented = true; } });
    assert.ok(prevented, "the form would leave the page");
  };
  globalThis.document = { getElementById: page.id, createElement: () => new Element() };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    page.calls.push([method, url, JSON.parse(body)]);
    const { status = 200, answer } = page.reply;
    if (page.gate) await page.gate;
    return { ok: status < 400, status, json: async () => answer };
  };
  page.repo = startRepo((next) => { page.shown.push(next); page.repo.show(next); });
  page.repo.show(session);
  return page;
}

test("the field has a name and stands in the page", () => {
  assert.match(html, /<label for="repo-name">[^<]*Repo[^<]*<\/label>/);
  assert.match(html, /<input id="repo-name"/);
});

test("the address of a repo is as good as its name", () => {
  for (const text of ["octo/shop", " octo/shop ", "https://github.com/octo/shop", "https://github.com/octo/shop.git", "github.com/octo/shop/"]) assert.equal(repoIn(text), "octo/shop");
  assert.equal(repoIn("  "), "");
});

test("the page shows what was read and the facts with their files", async () => {
  const page = open({ id: "1" });
  assert.equal(page.id("repo-read").textContent, "");
  page.reply = { answer: { id: "1", repo: "octo/shop", repos: { "octo/shop": content, "octo/old": { ...empty, languages: ["Perl"] } } } };
  page.submit("https://github.com/octo/shop");
  assert.match(page.id("repo-working").textContent, /reading/);
  page.id("repo-form").listeners.submit({ preventDefault() {} }); // a double click reads once
  await settle();
  assert.deepEqual(page.calls, [["POST", "api/sessions/1/repo", { repo: "octo/shop" }]]);
  assert.equal(page.id("repo-name").value, "octo/shop");
  assert.equal(page.id("repo-send").getAttribute("aria-disabled"), null);
  const text = page.id("repo-read").textContent;
  for (const part of ["octo/shop", "README.md (only the beginning)", "AGENTS.md", "3 names of files", "Languages: Go, CSS", "Open issues: 2", "left out", "It is a <b>shop</b> (README.md)"]) assert.ok(text.includes(part), `${part} is missing in ${text}`);
  assert.ok(!text.includes("Perl"), "another repo is shown");
});

test("an empty repo says that there is nothing to read yet", () => {
  const [part, ...more] = whatWasRead({ repo: "octo/new", repos: { "octo/new": empty } });
  assert.match(part.text, /nothing to read .* yet.*interview goes on/);
  assert.equal(more.length, 0);
  assert.match(whatWasRead({ repo: "octo/new" })[0].text, /Nothing yet/); // chosen and never read, or an older file
});

test("an error stays with its session and changes nothing", async () => {
  const page = open({ id: "1", repo: "octo/shop", repos: { "octo/shop": content } });
  page.reply = { status: 404, answer: { error: "Check the name, or set IDEAMILL_GITHUB_TOKEN." } };
  page.submit("octo/private");
  await settle();
  assert.equal(page.id("repo-problem").textContent, "Check the name, or set IDEAMILL_GITHUB_TOKEN.");
  assert.match(page.id("repo-read").textContent, /README/);
  page.repo.show({ id: "2" });
  assert.equal(page.id("repo-problem").textContent, "");
  assert.equal(page.id("repo-name").value, "");
  page.repo.show({ id: "1", repo: "octo/shop", repos: {} });
  assert.equal(page.id("repo-name").value, "octo/private", "typed text is kept");
});

test("a slow answer does not replace another session", async () => {
  const page = open({ id: "1" });
  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  const read = { id: "1", repo: "octo/shop", repos: { "octo/shop": content } };
  page.reply = { answer: read };
  page.submit("octo/shop");
  page.repo.show({ id: "2" });
  release();
  await settle();
  assert.equal(page.shown.length, 0);
  assert.equal(page.id("repo-read").textContent, "");
  page.repo.show(read);
  assert.equal(page.id("repo-working").textContent, "");
  assert.match(page.id("repo-read").textContent, /README/);
});

test("an empty field takes the repo out of the session", async () => {
  const page = open({ id: "1", repo: "octo/shop", repos: { "octo/shop": content } });
  page.reply = { answer: { id: "1", repos: { "octo/shop": content } } };
  page.submit("");
  await settle();
  assert.deepEqual(page.calls, [["PATCH", "api/sessions/1", { repo: "" }]]);
  assert.equal(page.id("repo-read").textContent, "");
});
