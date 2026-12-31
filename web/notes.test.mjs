// Runs the real page, index.html with app.mjs and all it loads, against a small document
// and a server written here. They know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { problemWith, problemWithText } from "./notes.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const voidTags = new Set(["meta", "link", "input", "br"]);

class Element {
  constructor(page, tag) {
    Object.assign(this, { page, tagName: tag.toUpperCase(), tag, attributes: new Map(), childNodes: [], parent: null, listeners: {}, dataset: {}, value: "", files: [] });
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
  get visible() {
    if (!this.page.root.contains(this)) return false;
    for (let e = this; e; e = e.parent) if (e.hidden) return false;
    return true;
  }
  focus() { if (this.visible) this.page.focused = this; }
  scrollIntoView() {}
  addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener); }
  // fire returns whether nobody prevented what the browser would do. An event ends at the window.
  fire(type, more = {}) {
    const event = { type, target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...more };
    for (let e = this; e; e = e.parent) for (const listener of e.listeners[type] ?? []) listener(event);
    for (const listener of this.page.window[type] ?? []) listener(event);
    return !event.defaultPrevented;
  }
  click() {
    assert.ok(this.visible, `${this.textContent} cannot be clicked`);
    this.focus();
    this.fire("click");
    if (this.getAttribute("type") !== "submit") return;
    let form = this;
    while (form.tag !== "form") form = form.parent;
    assert.equal(form.fire("submit"), false, "the form would leave the page");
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

const emptyBrief = { problem: "", users: "", outcome: "", in_scope: [], out_of_scope: [], constraints: [], decisions: [], assumptions: [], risks: [], terms: [] };
const idOf = (n) => String(n).padStart(16, "0");
const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(setImmediate); };

let loads = 0;

// open loads the page with one session for each entry and shows the first.
async function open(...entries) {
  const sessions = entries.map((more, i) => ({ id: idOf(i + 1), title: `Idea ${i + 1}`, created: "2026-01-01T00:00:00Z", messages: [], questions: [], brief: emptyBrief, ...more }));
  let hash = `#/s/${idOf(1)}`;
  const page = { focused: null, window: {}, sent: [], error: null, gate: null };
  page.root = parse(page);
  page.id = (id) => page.root.all().find((e) => e.getAttribute("id") === id) ?? null;
  page.button = (name) => {
    const found = page.root.all().find((e) => e.tag === "button" && e.textContent === name && e.visible);
    assert.ok(found, `there is no button ${name}`);
    return found;
  };
  page.start = async () => {
    page.button("Start from the notes").click();
    await settle();
  };
  page.choose = (...files) => {
    const input = page.id("notes-file");
    Object.assign(input, { files, value: files.length ? `C:\\fakepath\\${files[0].name}` : "" });
    input.fire("change");
  };
  page.go = async (n) => {
    hash = `#/s/${idOf(n)}`;
    for (const listener of page.window.hashchange) listener();
    await settle();
  };
  const fetch = async (url, { method, headers, body }) => {
    const reply = (status, answer) => {
      const text = JSON.stringify(answer);
      return { ok: status < 400, status, json: async () => JSON.parse(text) };
    };
    if (url === "api/sessions") return reply(200, sessions);
    const [path, query] = url.split("?");
    const [, id, action] = /^api\/sessions\/([0-9]+)(?:\/([a-z]+))?$/.exec(path) ?? [];
    const session = sessions.find((s) => s.id === id);
    if (!session) return reply(404, { error: "Choose a session from the list." });
    if (!action) return reply(200, session);
    assert.equal(method, "POST");
    const text = await new Response(body).text();
    page.sent.push({ action, id, name: new URLSearchParams(query).get("name"), type: headers["Content-Type"], text });
    if (page.gate) await page.gate;
    if (page.error) return reply(502, { error: page.error });
    session.messages = [...session.messages, { role: "person", text }, { role: "ideamill", text: "Go on." }];
    return reply(200, session);
  };
  const document = {
    title: "",
    getElementById: page.id,
    createElement: (tag) => new Element(page, tag),
    get activeElement() { return page.focused?.visible ? page.focused : null; },
  };
  page.active = () => document.activeElement;
  const window = { addEventListener: (type, listener) => { (page.window[type] ??= []).push(listener); } };
  const location = { pathname: "/", get hash() { return hash; }, set hash(value) { hash = value; } };
  Object.assign(globalThis, { document, window, location, fetch });
  await import(`./app.mjs?notes=${++loads}`);
  await settle();
  return page;
}

const dragged = (...files) => ({ dataTransfer: { types: ["Files"], files }, relatedTarget: null });

test("a file is checked before it is sent", () => {
  for (const name of ["a.txt", "a.md", "a.vtt", "a.srt", "Weekly 1.2.TXT"]) assert.equal(problemWith({ name, size: 1 << 20 }), "");
  assert.match(problemWith({ name: "a.pdf", size: 1 }), /Choose a \.txt/);
  assert.match(problemWith({ name: "txt", size: 1 }), /Choose a \.txt/);
  assert.match(problemWith({ name: "a.txt", size: (1 << 20) + 1 }), /at most 1 MB/);
  assert.match(problemWith({ name: "a.txt", size: 0 }), /empty/);
  assert.equal(problemWithText("a".repeat(1 << 20)), "");
  assert.match(problemWithText("ä".repeat((1 << 19) + 1)), /at most 1 MB/);
  assert.match(problemWithText(" \n"), /paste/);
});

test("a dropped file starts the interview", async () => {
  const page = await open({});
  const form = page.id("notes-form");
  const file = new File([Uint8Array.of(0x4d, 0xc3, 0xbc)], "Weekly & more.vtt");
  assert.equal(form.fire("dragover", dragged(file)), false, "the browser would refuse the drop");
  assert.equal(form.className, "dropping");
  assert.equal(form.fire("drop", dragged(file)), false, "the browser would open the file");
  assert.equal(form.className, "");
  assert.equal(page.id("notes-chosen").textContent, "File: Weekly & more.vtt");
  assert.deepEqual(page.sent, [], "only the button starts");

  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  await page.start();
  await page.start(); // one round at a time
  assert.match(page.id("working").textContent, /is working/);
  release();
  await settle();
  assert.deepEqual(page.sent, [{ action: "notes", id: idOf(1), name: "Weekly & more.vtt", type: "text/plain", text: "Mü" }]);
  assert.equal(page.id("messages").children.length, 2);
  assert.equal(form.visible, false, "the interview has started");
  assert.equal(page.active(), page.id("chat-title"), "the focus does not get lost with the form");
});

test("a chosen file can be removed, and pasted text starts too", async () => {
  const page = await open({});
  await page.start();
  assert.match(page.id("notes-problem").textContent, /Choose a file or paste/);
  assert.equal(page.active(), page.id("notes-text"));

  page.choose(new File(["Hi"], "a.md"));
  assert.equal(page.id("notes-problem").textContent, "");
  page.id("notes-text").value = "Anna: Monday";
  await page.start();
  assert.match(page.id("notes-problem").textContent, /only one of them/);
  page.button("Remove the file").click();
  assert.equal(page.id("notes-chosen").textContent, "");
  assert.equal(page.active(), page.id("notes-file"));
  await page.start();
  assert.deepEqual(page.sent, [{ action: "notes", id: idOf(1), name: null, type: "text/plain", text: "Anna: Monday" }]);
});

test("a wrong file is refused at once", async () => {
  const page = await open({});
  assert.equal(page.id("notes-problem").getAttribute("role"), "alert");
  page.choose(new File(["Hi"], "a.pdf"));
  assert.match(page.id("notes-problem").textContent, /Choose a \.txt/);
  assert.equal(page.id("notes-file").value, "");
  page.id("notes-form").fire("drop", dragged(new File(["1"], "a.txt"), new File(["2"], "b.txt")));
  assert.match(page.id("notes-problem").textContent, /one file only/);
  assert.equal(page.id("notes-chosen").textContent, "");
  assert.equal(page.id("chat-title").fire("drop", dragged(new File(["1"], "a.txt"))), false, "a file beside the form would replace the page");
  assert.equal(page.id("notes-text").fire("drop", { dataTransfer: { types: ["text/plain"], files: [] } }), true, "dragged text goes into the field");
  assert.deepEqual(page.sent, []);
});

test("a failure keeps the notes and offers to try again", async () => {
  const page = await open({}, {});
  page.error = "Try again: the model failed.";
  page.choose(new File(["Hi"], "a.srt"));
  await page.start();
  assert.equal(page.id("failure").textContent, page.error);
  assert.equal(page.id("unsent").textContent, "Your notes: a.srt");
  assert.equal(page.id("notes-chosen").textContent, "File: a.srt");

  await page.go(2);
  assert.equal(page.id("notes-chosen").textContent, "", "another session has its own notes");
  assert.equal(page.id("try-again").visible, false);
  await page.go(1);
  assert.equal(page.id("notes-chosen").textContent, "File: a.srt");

  page.error = null;
  page.button("Try again").click();
  await settle();
  assert.deepEqual(page.sent.map(({ name }) => name), ["a.srt", "a.srt"]);
  assert.equal(page.id("failure").textContent, "");
  assert.equal(page.id("unsent").visible, false);
  assert.equal(page.id("notes-form").visible, false);
});

test("a file that is gone is not a server that is gone", async () => {
  const page = await open({});
  page.choose({ name: "a.txt", size: 2, arrayBuffer: async () => { throw new Error("NotReadableError"); } });
  await page.start();
  assert.match(page.id("failure").textContent, /Choose the file again/);
  assert.deepEqual(page.sent, []);
});

test("the form is there only before the first message", async () => {
  const page = await open({ messages: [{ role: "person", text: "An idea" }, { role: "ideamill", text: "Why?" }] }, {});
  assert.equal(page.id("notes-form").visible, false);
  await page.go(2);
  assert.equal(page.id("notes-form").visible, true);
  for (const control of page.id("notes-form").all().filter((e) => ["input", "textarea"].includes(e.tag))) {
    assert.ok(page.root.all().some((e) => e.tag === "label" && e.getAttribute("for") === control.getAttribute("id")), "a field has no name");
  }
});
