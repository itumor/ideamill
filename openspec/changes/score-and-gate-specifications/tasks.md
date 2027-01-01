# Tasks

## 1. Score a specification with reasons ([#96](https://github.com/itumor/ideamill/issues/96); R19, R20, R21)

- [ ] 1.1 `internal/quality`: `Check(input, rubric, findings)` returns the score, the points of each category, findings and the failed mandatory checks. No model.
- [ ] 1.2 The rubric is an embedded JSON file: intent 15, scope 10, repository 10, design 15, specification 20, acceptance 15, tasks 10, trace 5; the threshold 90; deductions `blocker` all points of the category, `major` 4, `minor` 1. `--rubric` and `IDEAMILL_RUBRIC` name another file; empty, the default, means the embedded one. Points that do not add up to 100, an unknown category or a negative number stop the start.
- [ ] 1.3 A finding has category, severity, place (number or file), evidence, what is wrong and what to write. Categories never go below 0. The lost points of all findings add up to 100 minus the score.
- [ ] 1.4 Findings from Go: gaps of the trace, problems of `plan.CheckSpec` and `openspec.Check`, plain scenarios, vague criteria, missing parts of the brief, missing topics of the design, statements about code without evidence, assumptions that are unknown or refuted, tickets below 85, open questions.
- [ ] 1.5 Text alone earns nothing: an unknown assumption costs points in the category where it is used, and a topic that is not needed neither earns nor costs.
- [ ] 1.6 Without a repo the category repository does not count, and the others are scaled to 100. If the idea names a repo that was not read, it counts and has 0 points.
- [ ] 1.7 `GET /api/sessions/{id}/quality` returns the report for the saved plan and its specification with both hashes; 404 if there is no specification. The page shows score, categories and findings, the worst first.
- [ ] 1.8 Test: When a specification has no finding, its score is 100.
- [ ] 1.9 Test: When it scores 87, the points of its findings add up to 13.
- [ ] 1.10 Test: When a rubric adds up to 95, `ideamill serve` does not start and names the sum.
- [ ] 1.11 Test: When an idea has no repo, the category repository is marked as not counted and the best score is still 100.
- [ ] 1.12 Test: When the two plans in `internal/plan/testdata/real` are scored with a plain specification, both stay below 90, and each lost point has a reason.

## 2. Write issues that can be built alone ([#97](https://github.com/itumor/ideamill/issues/97); R28)

- [ ] 2.1 For a plan with a specification the text of a ticket gets new parts, each only if it has content: Requirements (number, text and scenarios), Context (evidence with file, line and commit), Guidance (the decisions and parts of the design that concern it), Security, Open questions, and Definition of done. Without a specification the texts of tickets and epics are the same as now.
- [ ] 2.2 Assumptions: only those that this ticket rests on, with their state.
- [ ] 2.3 Definition of done is the same for all: all criteria hold, the named tests pass, documents that became wrong are corrected, and nothing outside the scope changed.
- [ ] 2.4 `plan.Spec` gets `sizes`, a map from the key of a ticket to small, medium or large, which the step that makes requirements fills. `large` is a finding for the score and says how to split. Which requirements a ticket builds follows from its criteria. `plan.Ticket` stays as it is.
- [ ] 2.5 Epics name their requirements and what they leave out.
- [ ] 2.6 Texts of models are escaped as now. When a text would be longer than GitHub allows, Guidance is cut first, then Context, and the issue says so. Requirements and criteria are never cut.
- [ ] 2.7 Publishing again updates issues that nobody edited, as now.
- [ ] 2.8 Test: When two tickets rest on different assumptions, each issue names only its own.
- [ ] 2.9 Test: When a ticket has open questions, they stand in its issue.
- [ ] 2.10 Test: When the text is too long, all requirements and criteria are still there and the issue says what was cut.
- [ ] 2.11 Test: When evidence contains `@name` or `#1`, nobody is notified and nothing is linked.
- [ ] 2.12 Test: When a plan was made before this change, its issues are published as before.

## 3. Let an independent reviewer look for gaps ([#98](https://github.com/itumor/ideamill/issues/98); R22)

- [ ] 3.1 `internal/quality/review`: one model call of its own with its own rules. It gets the messages of the person, the statements, the evidence and the finished OpenSpec files. It does not get prompts, earlier answers, the score or the rubric.
- [ ] 3.2 It returns at most 20 findings: category, severity, place, `quote`, `against` (a second quote for a contradiction), what is wrong, what to write, and `asks` when only the person can decide.
- [ ] 3.3 It looks for: wishes of the person that no requirement has, contradictions, doubles in other words, scenarios that do not test their requirement, missing failures and limits, designs that do not fit the evidence, and tasks that are too large.
- [ ] 3.4 Go drops a finding whose quotes do not stand word for word in what the reviewer got, whose place does not exist, or that repeats a finding of Go. A `blocker` needs a quote of the person or of a critical requirement; otherwise it counts as `major`.
- [ ] 3.5 `--review-model` and `IDEAMILL_REVIEW_MODEL` name another model of the same provider. Empty means the same model.
- [ ] 3.6 `POST /api/sessions/{id}/review` runs the review for the saved specification, as a step of the list behind "Write the specification", and returns the report. `session.Session` gets `Reviews` (JSON `reviews`), a map from `spec_sha256` to its findings. Findings of another specification do not count.
- [ ] 3.7 Test: When a finding quotes words that stand nowhere, it is dropped and costs nothing.
- [ ] 3.8 Test: When the answer contains a score, the score of the specification does not change.
- [ ] 3.9 Test: When two requirements contradict each other, a finding with both quotes is stored.
- [ ] 3.10 Test: When the plan changes, the old findings do not count any more.
- [ ] 3.11 Test: When the call is made, its request contains neither the rubric nor an instruction of the steps that made the plan.

## 4. Release only specifications that are ready ([#99](https://github.com/itumor/ideamill/issues/99); R26, R27)

- [ ] 4.1 `quality.Ready(session)` returns the reasons against a release. The mandatory checks: the plan has a specification; score at least the threshold; every critical requirement and every confirmed statement is specified; every critical scenario has conditions, a result and a test, and is not plain; success criteria are there; no open question or open point in the tickets; no critical assumption that is refuted or unknown; no critical gap in the trace; `plan.Check` without problems, so that the order is known; the check of the OpenSpec files passes.
- [ ] 4.2 `POST /api/sessions/{id}/release` asks it first, under the same lock, for exactly the approved plan. With reasons nothing is written, and the answer is 409 with all of them. `server.Run`, which `ideamill serve` uses, always turns this on. A server that a test makes without `Run` is without it, because existing tests release plans without a specification; a comment says so.
- [ ] 4.3 The score never outweighs a failed check, and there is no switch to go around it. The approval, the choice of tickets, `after:KEY` and `factory` as the last write stay as they are.
- [ ] 4.4 Publishing issues without the factory label stays possible, with a warning.
- [ ] 4.5 The download of a specification that is not ready works. `proposal.md` then starts below its title with a line that says DRAFT and the failed checks. Files of plans without a specification stay the same.
- [ ] 4.6 The page shows the checks as a list with yes and no and a link to the place.
- [ ] 4.7 Test: When `server.Run` serves and a plan without a specification is released, no issue gets a label and the answer says what to do.
- [ ] 4.8 Test: When a specification has 97 points and one open question, no issue gets a label and the answer names the question.
- [ ] 4.9 Test: When it has 90 points and no failed check, the release works as before.
- [ ] 4.10 Test: When it has 89 points and nothing else is wrong, the release is refused with the score as the reason.
- [ ] 4.11 Test: When a draft is downloaded, its proposal names the failed checks, and the files pass the strict check of `openspec`, if it is installed.
- [ ] 4.12 Test: When the plan changes after the check, the release is refused.

## 5. Improve a specification until it is good enough ([#100](https://github.com/itumor/ideamill/issues/100); R23, R24)

- [ ] 5.1 A loop in `internal/quality`, behind `POST /api/sessions/{id}/improve`: check, review, stop or improve, check again. It is the last step of the list behind "Write the specification", and has a button "Improve the specification".
- [ ] 5.2 It stops when the threshold is reached and no mandatory check fails, after `--spec-rounds` improvements, when a round gains nothing, or when only questions for the person are left. The page says which of them it was. Without the flag there are at most 3 rounds, and 0 turns it off; the field in `server.Config` is empty when the flag was not given.
- [ ] 5.3 An improvement gets the findings and returns only changed requirements, parts of the design, tickets and tasks. Go refuses one that changes a confirmed statement, a text that a person corrected, or a number, or that loses a criterion.
- [ ] 5.4 The best revision is kept: fewer failed mandatory checks first, then the higher score, then the older one.
- [ ] 5.5 What only the person can decide becomes a question with a recommendation, at most as many as the mode allows; in `autonomous` an open point. The same question is never asked twice. An answer starts at most one more round.
- [ ] 5.6 `session.Session` gets `Revisions` (JSON `revisions`), a map from `spec_sha256` to time, specification, report and the reason of the stop; the newest 20 stay.
- [ ] 5.7 The page shows the round and the number of model calls so far, and can stop the loop. The stage goes back to `planned` if anything changed.
- [ ] 5.8 Test: When a round brings 84 after 88 points, the revision with 88 points is kept.
- [ ] 5.9 Test: When an improvement changes a confirmed decision, it is refused and the decision stays word for word.
- [ ] 5.10 Test: When the limit is 3, there are never more than 3 improvements.
- [ ] 5.11 Test: When a finding needs a decision about access rights, the person gets one question and the specification has no invented answer.
- [ ] 5.12 Test: When the person stops the loop, the best revision so far is there.

## 6. Compare revisions of a specification ([#102](https://github.com/itumor/ideamill/issues/102); R25)

- [ ] 6.1 `GET /api/sessions/{id}/revisions` returns the reports, and with `?a=HASH&b=HASH` the difference of two.
- [ ] 6.2 The difference has the points of each category, findings that are gone, new and still there, and requirements that were added, changed and removed.
- [ ] 6.3 The page shows the scores of all revisions as a table, and the difference to the one before when one is opened.
- [ ] 6.4 The difference is computed in Go, by numbers and not by equal text.
- [ ] 6.5 Test: When a specification was improved once, the page shows both scores and the findings that are gone.
- [ ] 6.6 Test: When a requirement was only reworded, it is listed as changed and not as removed and added.
- [ ] 6.7 Test: When a session has only one revision, the page says that there is nothing to compare.
