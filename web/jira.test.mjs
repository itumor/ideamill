// A project in Jira in the page: its name, its links, who can read it, and no offer that needs GitHub.
// The controls run against a small document and a server written here, which know only what these tests use.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { startCode } from "./code.mjs";
import { doublesOf } from "./doubles.mjs";
import { isGitLab, isJira, issueAddress, issueName, trackerOf } from "./plan.mjs";
import { startProgress } from "./progress.mjs";
import { readersOf, startPublish } from "./publish.mjs";
import { startRelease } from "./release.mjs";
import { repoIn, startRepo } from "./repo.mjs";

const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
const project = "jira:example.atlassian.net/SHOP";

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

// open makes the document. answers has the answer for the end of each address: {status, body}, or the body of a 200.
function open(answers = {}) {
  const elements = new Map();
  const page = { calls: [] };
  page.id = (id) => {
    assert.ok(html.includes(`id="${id}"`), `index.html has no ${id}`);
    if (!elements.has(id)) elements.set(id, new Element());
    return elements.get(id);
  };
  globalThis.document = { getElementById: page.id, createElement: () => new Element(), activeElement: null };
  globalThis.location = { pathname: "/" };
  globalThis.fetch = async (url, { method, body }) => {
    page.calls.push([method, url, body && JSON.parse(body)]);
    const answer = answers[url.split("/").at(-1)];
    assert.ok(answer, `an unexpected call of ${url}`);
    const { status, body: said } = answer.status ? answer : { status: 200, body: answer };
    return { ok: status === 200, status, json: async () => structuredClone(said) };
  };
  return page;
}

const plan = {
  summary: "", milestones: [], epics: [{ key: "care", title: "Care", goal: "", milestone: "" }],
  tickets: [{ key: "store", epic: "care", title: "Store", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "low", open: [], covers: [] }],
};
const report = {
  repo: project, public: false, dry_run: true, labels: ["ideamill-epic", "ideamill-ticket"], created: [{ key: "care", title: "Care", number: 0, url: "" }], updated: [], edited: [],
  closed: [], missing: [], dropped: [], sub_issues: [], blocked_by: [], not_linked: [], doubles: [],
};

test("the name tells the three trackers apart", () => {
  for (const repo of [project, "jira:git.example.org:8443/tools/jira/SHOP", "jira:localhost:8080/SHOP"]) {
    assert.equal(isJira(repo), true, repo);
    assert.equal(isGitLab(repo), false, repo);
    assert.equal(trackerOf(repo), "Jira", repo);
  }
  for (const repo of ["octo/shop", "jira/shop", "", undefined, null]) assert.equal(trackerOf(repo), "GitHub", repo);
  for (const repo of ["gitlab.com/group/project", "jira:8080/group/project"]) assert.equal(trackerOf(repo), "GitLab", repo);
});

test("the address of a project is as good as its name", () => {
  for (const text of [
    project, ` ${project}/ `, "https://example.atlassian.net/browse/SHOP-12", "https://Example.atlassian.net/browse/SHOP?x=1", "example.atlassian.net/SHOP",
    "https://example.atlassian.net/jira/software/projects/SHOP/boards/1", "https://example.atlassian.net/jira/software/c/projects/SHOP/issues", "jira:example.atlassian.net/shop",
  ]) assert.equal(repoIn(text), project, text);
  assert.equal(repoIn("jira:https://jira.example.org:8443/tools/browse/A_1-3"), "jira:jira.example.org:8443/tools/A_1");
  // Names on GitHub and GitLab keep their meaning.
  for (const repo of ["octo/shop", "jira/shop", "gitlab.com/browse/SHOP", "gitlab.com/projects/SHOP", "jira:8080/group/project"]) assert.equal(repoIn(repo), repo);
});

test("links lead to the issue in Jira", () => {
  assert.equal(issueAddress({ repo: project, number: 7 }), "https://example.atlassian.net/browse/SHOP-7");
  assert.equal(issueAddress({ repo: "jira:jira.example.org:8443/tools/A_1", number: 7 }), "https://jira.example.org:8443/tools/browse/A_1-7");
  assert.equal(issueAddress({ repo: "jira:127.0.0.1:8080/SHOP", number: 7 }), "http://127.0.0.1:8080/browse/SHOP-7");
  for (const repo of ["jira:example.org", "jira:example.org/shop", "jira:me@evil.com/SHOP", "jira:example.org/../SHOP", 'jira:example.org/"/SHOP', "jira:javascript:x/SHOP", "jira:/SHOP"])
    assert.equal(issueAddress({ repo, number: 7 }), "", repo);
  assert.equal(issueAddress({ repo: project, number: 0 }), "");
  assert.equal(issueName({ repo: project, number: 7 }), "SHOP-7");
  assert.equal(issueName({ repo: "octo/shop", number: 7 }), "#7");
  const [double] = doublesOf({ repo: project, doubles: [{ key: "store", number: 3, title: "Old", choice: "create" }] }, plan);
  assert.equal(double.like, "looks like SHOP-3");
  assert.equal(double.address, "https://example.atlassian.net/browse/SHOP-3");
  assert.match(readersOf({ repo: project, public: false }), /is not public.*In Jira/);
});

test("a project is chosen, and the page says that its files are not read", async () => {
  const page = open({ repo: { id: "1", repo: project, repos: {} } });
  const repo = startRepo((session) => repo.show(session));
  repo.show({ id: "1" });
  page.id("repo-name").value = "https://example.atlassian.net/browse/SHOP-1";
  page.id("repo-form").listeners.submit({ preventDefault() {} });
  assert.match(page.id("repo-working").textContent, /choosing the project/);
  await settle();
  assert.deepEqual(page.calls, [["POST", "api/sessions/1/repo", { repo: project }]]);
  assert.match(page.id("repo-working").textContent, /not read/);
  assert.match(page.id("repo-read").textContent, /on Jira.*does not read its files/);
});

test("publishing shows the dry run and links to the issues", async () => {
  const page = open({ readiness: { plan, plan_sha256: "h" }, publish: report });
  const publish = startPublish(() => {});
  const session = { id: "1", repo: project, stage: "approved", plan, issues: {}, doubles: {} };
  publish.show(session);
  assert.equal(page.id("publish-send").textContent, "Create the issues on Jira");
  page.id("publish-look").listeners.click();
  assert.match(page.id("publish-working").textContent, /asking Jira/);
  await settle();
  assert.deepEqual(page.calls.at(-1), ["POST", "api/sessions/1/publish", { dry_run: true, plan_sha256: "h", repo: project }]);
  publish.show({ ...session, issues: { care: { repo: project, number: 4 } } });
  const view = page.id("publish-view");
  assert.deepEqual(view.all().map((e) => e.getAttribute("href")).filter(Boolean), ["https://example.atlassian.net/browse/SHOP-4"]);
  assert.match(view.textContent, /issue SHOP-4/);
});

test("a field that Ideamill cannot fill is named in the page", async () => {
  const error = 'Ideamill cannot fill them: "Cost centre" is required for the type "Task".';
  const session = { id: "1", repo: project, stage: "approved", plan, issues: {}, doubles: {} };
  const page = open({ readiness: { plan, plan_sha256: "h" }, publish: { status: 422, body: { error } }, 1: session });
  const publish = startPublish(() => {});
  publish.show(session);
  page.id("publish-look").listeners.click();
  await settle();
  assert.equal(page.id("publish-problem").textContent, error);
  assert.equal(page.id("publish-send").getAttribute("aria-disabled"), "true");
});

test("what needs GitHub is hidden", async () => {
  const page = open();
  const session = { id: "1", repo: project, stage: "published", plan, issues: { store: { repo: project, number: 4 } } };
  for (const [start, id] of [[startRelease, "release"], [startCode, "code"], [startProgress, "progress"]]) {
    start(() => {}).show(session);
    await settle();
    assert.equal(page.id(id).hidden, true, id);
  }
  assert.equal(page.calls.length, 0);
});
