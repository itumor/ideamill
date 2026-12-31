// A project on GitLab in the page: its name, its links, who can read it, and no offer to build with Proofmill.
// The controls run against a small document and a server written here, which know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { doublesOf } from "./doubles.mjs";
import { isGitLab, issueAddress, takeOutQuestion, trackerOf } from "./plan.mjs";
import { partsOf, readersOf, startPublish } from "./publish.mjs";
import { startRelease } from "./release.mjs";
import { repoIn, startRepo, whatWasRead } from "./repo.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const project = "gitlab.com/group/subgroup/project";

class Element {
  constructor() { Object.assign(this, { nodes: [], attributes: new Map(), listeners: {}, dataset: {}, value: "", hidden: false }); }
  get textContent() { return this.nodes.map((n) => (n instanceof Element ? n.textContent : n)).join("\n"); }
  set textContent(text) { this.nodes = text === "" ? [] : [String(text)]; }
  append(...nodes) { this.nodes.push(...nodes); }
  replaceChildren(...nodes) { this.nodes = nodes; }
  contains() { return false; }
  getAttribute(name) { return this.attributes.get(name) ?? null; }
  setAttribute(name, value) { this.attributes.set(name, String(value)); }
  removeAttribute(name) { this.attributes.delete(name); }
  addEventListener(type, listener) { this.listeners[type] = listener; }
  all() { return [this, ...this.nodes.filter((n) => n instanceof Element).flatMap((n) => n.all())]; }
}

const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(setImmediate); };

// open makes the document. answers has the answer for the end of each address.
function open(answers = {}) {
  const elements = new Map();
  const page = { calls: [] };
  page.id = (id) => {
    assert.ok(html.includes(`id="${id}"`), `index.html has no ${id}`);
    if (!elements.has(id)) elements.set(id, new Element());
    return elements.get(id);
  };
  page.links = (id) => page.id(id).all().map((e) => e.getAttribute("href")).filter(Boolean);
  globalThis.document = { getElementById: page.id, createElement: () => new Element(), activeElement: null };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    page.calls.push([method, url, body && JSON.parse(body)]);
    const answer = answers[url.split("/").at(-1)];
    assert.ok(answer, `an unexpected call of ${url}`);
    return { ok: true, status: 200, json: async () => structuredClone(answer) };
  };
  return page;
}

const plan = {
  summary: "", milestones: [], epics: [{ key: "care", title: "Care", goal: "", milestone: "" }],
  tickets: [{ key: "store", epic: "care", title: "Store", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: [], covers: [] }],
};
const report = {
  repo: project, public: false, dry_run: true, labels: ["epic", "ideamill-ticket"], created: [{ key: "care", title: "Care", number: 0, url: "" }], updated: [], edited: [],
  closed: [], missing: [], dropped: [], sub_issues: [], blocked_by: [], not_linked: [], doubles: [],
};

test("the address of a project is as good as its name", () => {
  for (const text of [
    project, ` ${project} `, `${project}/`, `https://${project}`, `https://${project}.git`, `https://GitLab.com/group/subgroup/project/`,
    `https://${project}/-/issues`, `https://${project}/-/issues/3#note_1`, `https://${project}?ref=x`, `${project}/-/tree/main`,
  ]) assert.equal(repoIn(text), project, text);
  assert.equal(repoIn("https://git.example.org:8443/a/b"), "git.example.org:8443/a/b");
  assert.equal(repoIn("https://github.com/octo/shop.git"), "octo/shop");
  assert.equal(repoIn("octo/shop"), "octo/shop");
});

test("the name tells GitHub and GitLab apart", () => {
  assert.equal(isGitLab(project), true);
  for (const repo of ["octo/shop", "", undefined, null]) assert.equal(isGitLab(repo), false);
  assert.equal(trackerOf(project), "GitLab");
  assert.equal(trackerOf("octo/shop"), "GitHub");
});

test("links lead to the issue on GitLab", () => {
  assert.equal(issueAddress({ repo: project, number: 7 }), `https://${project}/-/issues/7`);
  assert.equal(issueAddress({ repo: "git.example.org:8443/a/b", number: 7 }), "https://git.example.org:8443/a/b/-/issues/7");
  assert.equal(issueAddress({ repo: "localhost:8080/a/b", number: 7 }), "http://localhost:8080/a/b/-/issues/7");
  assert.equal(issueAddress({ repo: "octo/shop", number: 7 }), "https://github.com/octo/shop/issues/7");
  for (const repo of ["octo/shop/issues", "gitlab.com/a/..", "gitlab.com/a/b?c", "gitlab.com/-/b", "me@evil.com/a/b", "javascript:x/a/b", "gitlab.com//b", 'gitlab.com/a/"b'])
    assert.equal(issueAddress({ repo, number: 7 }), "", repo);
  assert.equal(issueAddress({ repo: project, number: 0 }), "");
  const [double] = doublesOf({ repo: project, doubles: [{ key: "store", number: 3, title: "Old", choice: "create" }] }, plan);
  assert.equal(double.address, `https://${project}/-/issues/3`);
});

test("the words name GitLab", () => {
  assert.match(takeOutQuestion(plan, plan.tickets[0], true, "GitLab"), /issue on GitLab stays/);
  assert.match(takeOutQuestion(plan, plan.tickets[0], true), /issue on GitHub stays/);
  const [part] = partsOf({ ...report, created: [], labels: [], edited: [{ key: "store", title: "Store" }] }, plan);
  assert.match(part.title, /on GitLab$/);
  assert.match(readersOf({ repo: project, public: true }), /is public: everybody/);
  assert.match(readersOf({ repo: project, public: false }), /is not public.*internal/);
  assert.doesNotMatch(readersOf({ repo: "octo/shop", public: false }), /internal/);
});

test("a project is chosen, and the page says that its files are not read", async () => {
  const page = open({ repo: { id: "1", repo: project, repos: {} } });
  const repo = startRepo((session) => repo.show(session));
  repo.show({ id: "1" });
  page.id("repo-name").value = `https://${project}/-/issues`;
  page.id("repo-form").listeners.submit({ preventDefault() {} });
  assert.match(page.id("repo-working").textContent, /choosing the project/);
  await settle();
  assert.deepEqual(page.calls, [["POST", "api/sessions/1/repo", { repo: project }]]);
  assert.equal(page.id("repo-name").value, project);
  assert.match(page.id("repo-working").textContent, /not read/);
  assert.match(page.id("repo-read").textContent, /does not read its files/);
  assert.match(whatWasRead({ repo: "octo/shop", repos: {} })[0].text, /Nothing yet/);
});

test("publishing shows the dry run and links to the issues", async () => {
  const page = open({ readiness: { plan, plan_sha256: "h" }, publish: report });
  const publish = startPublish(() => {});
  const session = { id: "1", repo: project, stage: "approved", plan, issues: {}, doubles: {} };
  publish.show(session);
  assert.equal(page.id("publish-send").textContent, "Create the issues on GitLab");
  page.id("publish-look").listeners.click();
  assert.match(page.id("publish-working").textContent, /asking GitLab/);
  await settle();
  assert.deepEqual(page.calls.at(-1), ["POST", "api/sessions/1/publish", { dry_run: true, plan_sha256: "h", repo: project }]);
  assert.match(page.id("publish-public").textContent, /not public/);
  publish.show({ ...session, issues: { care: { repo: project, number: 4 } } });
  assert.deepEqual(page.links("publish-view"), [`https://${project}/-/issues/4`]);
});

test("the release to Proofmill is hidden", async () => {
  const page = open({ readiness: { plan, plan_sha256: "h", scores: [] } });
  const release = startRelease(() => {});
  const session = { id: "1", repo: project, stage: "published", plan, issues: {} };
  release.show(session);
  await settle();
  assert.equal(page.id("release").hidden, true);
  assert.equal(page.calls.length, 0);
  release.show({ ...session, id: "2", repo: "octo/shop" });
  await settle();
  assert.equal(page.id("release").hidden, false);
});
