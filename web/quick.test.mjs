import { test } from "node:test";
import assert from "node:assert/strict";
import { canGoOn, chatsOf, endingOf, isAtEnd, quickHash, quickID, stepLines, textOf, titleOf } from "./quick.mjs";

const at = "2027-01-01T10:00:00Z";
const step = (name, says) => ({ name, began: at, ...(says ? { ended: at } : {}), says: says ?? "" });

test("the address names a chat, a new one or none", () => {
  assert.equal(quickID("#/quick"), "");
  assert.equal(quickID("#/quick/"), "");
  assert.equal(quickID(quickHash("0123456789abcdef")), "0123456789abcdef");
  for (const other of ["", "#/", "#/quicker", "#/s/0123456789abcdef", "#/backlog"]) assert.equal(quickID(other), null, other);
});

test("the title is the first line with words, and not too long", () => {
  assert.equal(titleOf("\n  \n  A shop \r\nwith plants"), "A shop");
  assert.equal([...titleOf("🌱".repeat(300))].length, 200);
  assert.equal(titleOf(" \n "), "");
});

test("the text is found in sessions of every version", () => {
  const messages = [{ role: "ideamill", text: "Hello" }, { role: "person", text: "third" }];
  const quick_inputs = { latest: { text: "second" } };
  assert.equal(textOf({ quick_text: { latest: "first" }, quick_inputs, messages }), "first");
  assert.equal(textOf({ quick_text: {}, quick_inputs, messages }), "second");
  assert.equal(textOf({ messages }), "third");
  assert.equal(textOf({}), "");
});

test("a step is a line from its beginning, and a problem only if the run ended at it", () => {
  const steps = [step("repo", "The repo cannot be read."), step("interview"), { name: "plan", says: "" }];
  const states = (run) => stepLines(run).map(({ state }) => state);
  assert.deepEqual(states({ state: "running", steps }), ["done", "working"]);
  const ended = [steps[0], step("interview", "No answer."), steps[2]];
  for (const state of ["dropped", "failed", "stopped"]) assert.deepEqual(states({ state, steps: ended }), ["done", "problem"], state);
  assert.deepEqual(states({ state: "ready", steps: ended }), ["done", "done"]);
  assert.equal(stepLines({ state: "ready", steps: ended })[0].text, "The repo cannot be read.");
  assert.deepEqual(stepLines(null), []);
});

test("the ending has the numbers, the reason or the sentence", () => {
  assert.match(endingOf({ state: "ready" }, { epics: [{}], tickets: [{}, {}] }), /1 epic and 2 tickets/);
  assert.match(endingOf({ state: "dropped", reason: "It exists." }), /It exists\./);
  assert.equal(endingOf({ state: "failed", reason: "The model is gone." }), "The model is gone.");
  assert.equal(endingOf({ state: "running" }), "");
  assert.equal(endingOf(null), "");
  assert.deepEqual(["running", "ready", "dropped", "failed", "stopped", ""].filter((state) => canGoOn({ state })), ["failed", "stopped"]);
});

test("the chats are the Quick starts, newest first, without the archived ones", () => {
  const list = [
    { id: "old", created: "2026-01-01T00:00:00Z", quick_state: "ready" },
    { id: "by hand", created: "2026-01-04T00:00:00Z" },
    { id: "new", created: "2026-01-03T00:00:00Z", quick_state: "running" },
    { id: "away", created: "2026-01-02T00:00:00Z", quick_state: "ready", archived: true },
  ];
  assert.deepEqual(chatsOf(list).map(({ id }) => id), ["new", "old"]);
  assert.equal(list[0].id, "old", "the list itself stays as it is");
});

test("the view is at the end if at most one line is missing", () => {
  assert.equal(isAtEnd({ scrollHeight: 1000, scrollTop: 590, clientHeight: 400 }), true);
  assert.equal(isAtEnd({ scrollHeight: 1000, scrollTop: 300, clientHeight: 400 }), false);
});
