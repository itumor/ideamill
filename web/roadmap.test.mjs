import { test } from "node:test";
import assert from "node:assert/strict";
import { assumptionsOf, buttonText, leftAlone, markOf, openPointsOf, readyText, roadmapOf, stateText, surpriseOf, targetText } from "./roadmap.mjs";

const ticket = (key, epic, more = {}) => ({ key, epic, title: `Ticket ${key}`, open: [], ...more });
const plan = {
  milestones: [{ key: "m1", title: "First", goal: "One team" }, { key: "m2", title: "Second" }],
  epics: [{ key: "later", title: "Later", milestone: "m2" }, { key: "now", title: "Now", milestone: "m1" }, { key: "lost", title: "Lost", milestone: "" }],
  tickets: [ticket("b", "now"), ticket("a", "now"), ticket("c", "later")],
};
const issue = (number) => ({ repo: "octo/shop", number });

test("the roadmap has the milestones in order and the tickets in the order of the work", () => {
  const groups = roadmapOf(plan, [["a"], ["b", "c"]]);
  assert.deepEqual(groups.map(({ title }) => title), ["First", "Second", ""]);
  assert.deepEqual(groups[0].epics[0].tickets.map(({ key }) => key), ["a", "b"]);
  assert.deepEqual(groups[2].epics.map(({ key }) => key), ["lost"]);
  assert.deepEqual(roadmapOf(plan, [])[0].epics[0].tickets.map(({ key }) => key), ["b", "a"], "without an order that of the plan");
  assert.deepEqual(roadmapOf({}, undefined), []);
});

test("only the result ready counts", () => {
  const scores = [{ key: "a", result: "ready" }, { key: "b", result: "review" }, { key: "c", result: "ready" }];
  assert.match(readyText({ plan, scores }), /^2 of 3 tickets are ready/);
  assert.equal(readyText({ plan }), "");
});

test("an assumption comes apart into text and reason", () => {
  assert.deepEqual(assumptionsOf({ assumptions: ["needs: Water Why: Plants die", "No reason", " "] }), [
    { text: "What it needs: Water", why: "Plants die" }, { text: "No reason", why: "" },
  ]);
  assert.deepEqual(assumptionsOf(undefined), []);
});

test("open points come from the brief and the tickets, each once", () => {
  const tickets = [ticket("a", "now", { open: ["Who pays?"] }), ticket("b", "now", { open: ["who pays", "Who may see it?"] })];
  const points = openPointsOf({ risks: ["Open point: Who pays?", "It can rain"] }, { ...plan, tickets });
  assert.deepEqual(points.map(({ text }) => text), ["Who pays?", "Who may see it?"]);
  assert.equal(points[0].tickets.length, 2);
});

test("the target says who can read the repo, or that nobody knows", () => {
  assert.match(targetText({ repo: "octo/shop", public: true }), /octo\/shop.*everybody can read/);
  assert.match(targetText({ repo: "octo/shop", public: false }), /not public/);
  assert.match(targetText({ repo: "octo/shop" }), /could not find out/);
  assert.match(targetText({ repo: "" }), /No repo/);
});

test("the button names what it does, or is not there", () => {
  const report = { plan, plan_sha256: "p1", problems: [] };
  const target = { repo: "octo/shop" };
  const text = (session = {}, more = {}) => buttonText({ session, report, target, ...more });
  assert.equal(text(), "Create 6 issues in octo/shop");
  assert.equal(text({ issues: { now: issue(1), a: { repo: "octo/shop", number: 0 } } }), "Create the other 5 issues in octo/shop");
  assert.equal(text({ doubles: { a: { ...issue(7), choice: "leave" } } }), "Create 5 issues in octo/shop");
  const all = Object.fromEntries(["later", "now", "lost", "a", "b", "c"].map((key, i) => [key, issue(i + 1)]));
  assert.match(text({ issues: all }), /up to date/);
  assert.equal(text({ issues: all, stage: "published" }), "");
  assert.equal(text({}, { target: { repo: "" } }), "");
  assert.equal(text({}, { target: { repo: "octo/shop", problem: "Set the token." } }), "");
  assert.equal(text({}, { report: { ...report, problems: [{ text: "a circle" }] } }), "");
  assert.equal(text({}, { report: { plan } }), "");
  assert.match(stateText({ session: { issues: { a: issue(1) } }, report, working: "send" }), /1 of 6 issues exist/);
});

test("only what the card did not show is a surprise", () => {
  const dry = { public: true, doubles: [{ key: "a", number: 7, choice: "create" }] };
  const session = { doubles: { a: { ...issue(7), choice: "create" } } };
  assert.equal(surpriseOf(dry, { public: true }, session), null);
  assert.equal(surpriseOf(dry, { public: false }, session).open, true);
  assert.equal(surpriseOf(dry, {}, session).open, true, "nobody knew it when the card was drawn");
  assert.equal(surpriseOf(dry, { public: true }, {}).doubles.length, 1);
  assert.equal(surpriseOf({ ...dry, doubles: [{ key: "a", number: 8 }] }, { public: true }, session).doubles.length, 1, "another old issue");
  assert.equal(surpriseOf({ public: false }, {}, {}), null);
});

test("a ticket leads to its issue, or to the old one", () => {
  assert.deepEqual(markOf("a", { issues: { a: issue(3) } }), { text: "issue #3", address: "https://github.com/octo/shop/issues/3" });
  assert.match(markOf("a", { doubles: { a: { ...issue(7), choice: "leave" } } }).text, /left out.*#7/);
  assert.equal(markOf("a", { issues: { a: issue(0) }, doubles: {} }), null);
});

test("what publishing left alone is named", () => {
  assert.equal(leftAlone({ not_linked: [], missing: [] }), "");
  assert.match(leftAlone({ not_linked: [{}], missing: [{}, {}] }), /1 link was .*2 issues are/);
});
