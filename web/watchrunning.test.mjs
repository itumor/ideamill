// Checks the end of the line of a look that runs and of one that has ended.
import { test } from "node:test";
import assert from "node:assert/strict";
import { summaryOf } from "./watch.mjs";

const look = (more) => ({ repo: "ann/plants", started: "2026-01-01T09:00:00Z", calls: 0, found: [], ...more });

test("a look that runs does not say that nothing is new", () => {
  assert.match(summaryOf(look({ result: "working" })), /ann\/plants · Looking now · 0 calls to the model$/);
  assert.match(summaryOf(look({ result: "working", calls: 1, found: [{}] })), /Looking now · 1 call to the model · 1 proposal$/);
  assert.match(summaryOf(look({ result: "working", calls: 2, found: [{}, {}] })), /Looking now · 2 calls to the model · 2 proposals$/);
});

test("a look that ended without a proposal says that nothing is new", () => {
  for (const result of ["done", "full", "failed", "stopped", "interrupted"]) {
    assert.match(summaryOf(look({ result, ended: "2026-01-01T09:01:00Z" })), /0 calls to the model · nothing new$/, result);
  }
  assert.match(summaryOf(look({ result: "done" })), /Done · 0 calls to the model · nothing new$/); // also without the time of its end
});
