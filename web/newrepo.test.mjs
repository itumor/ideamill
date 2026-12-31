// Runs newrepo.mjs with its controls of index.html, a small document and a server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { canCreate, nameProblem, question, startNewRepo, unfinishedOf, wantedOf } from "./newrepo.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const id = "0123456789abcdef";
const plan = { summary: "", milestones: [], epics: [], tickets: [] };

class Element {
  constructor(page, name, attributes) {
    Object.assign(this, { page, name, attributes: new Map(), listeners: {}, textContent: "", value: "", hidden: / hidden/.test(attributes) });
  }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, value); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  focus() { this.page.focused = this.name; }
}

const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };

// open shows a session. page.answer is what the server says to a creation; page.session is what it has stored.
async function open(t, more = {}) {
  const page = { sent: [], gate: null, ids: new Map(), focused: "", session: { id, plan, stage: "approved", issues: {}, new_repos: {}, ...more } };
  for (const [, name, attributes] of html.matchAll(/<[a-z0-9]+ id="(newrepo[a-z-]*|publish-look)"([^>]*)>/g)) page.ids.set(name, new Element(page, name, attributes));
  page.at = (name) => page.ids.get(name);
  page.text = (name) => page.at(name).textContent;
  page.answer = ({ owner, name, private: closed }) => {
    page.session = { ...page.session, repo: `${owner}/${name}`, new_repos: {} };
    return Response.json({ repo: `${owner}/${name}`, private: closed, commit: "c" });
  };
  page.click = async (name) => {
    page.at(name).listeners.click();
    await settle();
  };
  page.fill = (values) => {
    for (const [field, value] of Object.entries(values)) {
      page.at(`newrepo-${field}`).value = value;
      page.at(`newrepo-${field}`).listeners.input();
    }
  };
  page.ask = () => {
    let stays = false;
    page.at("newrepo-form").listeners.submit({ preventDefault() { stays = true; } });
    assert.ok(stays, "the form would leave the page");
  };
  const old = { document: globalThis.document, location: globalThis.location, fetch: globalThis.fetch };
  t.after(() => Object.assign(globalThis, old));
  globalThis.document = { getElementById: page.at };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    if (url.endsWith("/readiness")) return Response.json({ plan: page.session.plan, plan_sha256: "h" });
    if (method === "GET") return Response.json(page.session);
    page.sent.push([`${method} ${url}`, JSON.parse(body)]);
    if (page.gate) await page.gate;
    return page.answer(JSON.parse(body));
  };
  page.part = startNewRepo((session) => page.part.show(session));
  page.part.show(page.session);
  return page;
}

test("shows name and visibility and creates only after a confirmation", async (t) => {
  const page = await open(t);
  assert.equal(page.at("newrepo").hidden, false);
  assert.equal(page.at("newrepo-confirm").hidden, true);
  await page.click("newrepo-create"); // nothing was asked yet
  page.fill({ owner: " octo ", name: "shop", visibility: "public", license: "mit" });
  page.ask();
  await settle();
  assert.equal(page.sent.length, 0);
  assert.equal(page.at("newrepo-confirm").hidden, false);
  assert.match(page.text("newrepo-question"), /public repo octo\/shop on GitHub\?.*everybody can read it.*MIT License.*README.*docs\/roadmap\.md.*OpenSpec/);
  assert.equal(page.focused, "newrepo-question");

  page.fill({ visibility: "private" }); // the question was about something else
  assert.equal(page.at("newrepo-confirm").hidden, true);
  await page.click("newrepo-create");
  assert.equal(page.sent.length, 0);
  page.ask();
  assert.match(page.text("newrepo-question"), /private repo octo\/shop on GitHub\?.*only people with access/);

  let release;
  page.gate = new Promise((resolve) => { release = resolve; });
  page.at("newrepo-create").listeners.click();
  await page.click("newrepo-create"); // a double click
  assert.equal(page.at("newrepo-create").getAttribute("aria-disabled"), "true");
  release();
  await settle();
  assert.deepEqual(page.sent, [[`POST api/sessions/${id}/newrepo`, { plan_sha256: "h", owner: "octo", name: "shop", private: true, license: "mit", confirmed: true }]]);
  assert.equal(page.at("newrepo").hidden, true);
  assert.match(page.text("newrepo-done"), /octo\/shop was created/);
  assert.equal(page.focused, "publish-look");
});

test("a name that exists gives a clear sentence and changes nothing", async (t) => {
  const page = await open(t);
  const sentence = "Choose another name: octo/shop exists already on GitHub. Nothing was created, and that repo was not changed.";
  page.answer = () => Response.json({ error: sentence }, { status: 409 });
  page.fill({ owner: "octo", name: "shop" });
  page.ask();
  await page.click("newrepo-create");
  assert.equal(page.text("newrepo-problem"), sentence);
  assert.equal(page.text("newrepo-done"), "");
  assert.equal(page.at("newrepo-form").hidden, false);
  assert.equal(page.at("newrepo-confirm").hidden, true);
  assert.equal(page.at("newrepo-begun").hidden, true);
  assert.equal(page.at("newrepo-name").value, "shop", "the person has to type it again");
  assert.equal(page.focused, "newrepo-ask");
});

test("private is the default", async (t) => {
  assert.match(html, /<select id="newrepo-visibility">\s*<option value="private" selected>/);
  const page = await open(t);
  assert.equal(page.at("newrepo-visibility").value, "private");
  page.fill({ owner: "octo", name: "shop" });
  page.ask();
  await page.click("newrepo-create");
  assert.equal(page.sent[0][1].private, true);
  for (const visibility of ["", "private", "x"]) assert.equal(wantedOf({ owner: "", name: "", visibility, license: "" }).private, true);
});

test("goes on after a break", async (t) => {
  const page = await open(t);
  page.answer = () => {
    page.session = { ...page.session, new_repos: { "octo/shop": { private: false, license: "mit", id: 70 } } };
    return Response.json({ error: "Try again: GitHub took too long." }, { status: 504 });
  };
  page.fill({ owner: "octo", name: "shop", visibility: "public", license: "mit" });
  page.ask();
  await page.click("newrepo-create");
  assert.match(page.text("newrepo-problem"), /took too long/);
  assert.equal(page.focused, "newrepo-go");

  // Also in a page that was loaded again.
  for (const again of [page, await open(t, page.session)]) {
    assert.equal(again.at("newrepo-form").hidden, true);
    assert.equal(again.at("newrepo-begun").hidden, false);
    assert.match(again.text("newrepo-state"), /public repo octo\/shop was begun and is not finished: everybody can read it/);
  }
  const loaded = await open(t, page.session);
  await loaded.click("newrepo-go");
  assert.deepEqual(loaded.sent[0][1], { plan_sha256: "h", owner: "octo", name: "shop", private: false, license: "mit", confirmed: true });
  assert.equal(loaded.session.repo, "octo/shop");
  assert.equal(loaded.at("newrepo").hidden, true);
});

test("only an approved plan without a repo can get a new one", async (t) => {
  assert.equal(canCreate({ plan, stage: "approved" }), true);
  for (const more of [{ plan: undefined }, { stage: "planned" }, { repo: "octo/old" }, { issues: { a: { repo: "octo/old", number: 1 } } }]) {
    assert.equal(canCreate({ plan, stage: "approved", ...more }), false);
    assert.equal((await open(t, more)).at("newrepo").hidden, true);
  }
});

test("another plan takes the question away", async (t) => {
  const page = await open(t);
  page.fill({ owner: "octo", name: "shop" });
  page.ask();
  page.session = { ...page.session, plan: { ...plan, summary: "New" } }; // changed elsewhere
  await page.click("newrepo-create");
  assert.equal(page.sent.length, 0);
  assert.match(page.text("newrepo-problem"), /changed meanwhile/);
  assert.equal(page.at("newrepo-confirm").hidden, true);
});

test("each session keeps what was typed", async (t) => {
  const page = await open(t);
  page.fill({ owner: "octo", visibility: "public" });
  page.part.show({ ...page.session, id: "2" });
  assert.equal(page.at("newrepo-owner").value, "");
  assert.equal(page.at("newrepo-visibility").value, "private");
  page.part.show(page.session);
  assert.equal(page.at("newrepo-owner").value, "octo");
  assert.equal(page.at("newrepo-visibility").value, "public");
});

test("names and controls", () => {
  assert.equal(nameProblem({ owner: "octo", name: "my.shop_1" }), "");
  for (const bad of [{ owner: "", name: "a" }, { owner: "a/b", name: "a" }, { owner: "octo", name: "" }, { owner: "octo", name: ".." }, { owner: "octo", name: "a b" }]) assert.notEqual(nameProblem(bad), "");
  assert.match(question({ owner: "o", name: "n", private: true, license: "" }), /no licence/);
  assert.equal(unfinishedOf({}), null);
  for (const field of ["owner", "name", "visibility", "license"]) assert.match(html, new RegExp(`<label for="newrepo-${field}">[^<]+</label>`));
});
