# Tasks

## 1. Measure specifications with a fixed set of ideas ([#88](https://github.com/itumor/ideamill/issues/88); R29, R30, R31)

- [ ] 1.1 `internal/bench` and `ideamill bench`. A case is one JSON file: name, kind, a brief or messages of the person, optional content of a repo, `expect` (groups of words of which one requirement must have all), `forbid`, `must_ask`, and recorded answers for `fake`.
- [ ] 1.2 The first cases are the two briefs below, word for word, of the kind `real`. They start from the brief and need no interview.
- [ ] 1.3 Measures, all in Go: criteria kept, requirements with a ticket and a test, expected and forbidden contents, questions that had to be asked, the check of the OpenSpec files, model calls and time. A measure that a version cannot compute yet is `null` and not 0.
- [ ] 1.4 `ideamill bench --out FILE` writes a report as JSON and prints a table. It takes `--llm` and `--model` as `serve` does. With `--llm fake` it needs no network. `--case` runs one.
- [ ] 1.5 `ideamill bench --compare OLD NEW` prints each measure that changed and ends with 1 if one got worse.
- [ ] 1.6 `docs/benchmark.md` says how to run it, what each measure means, and that runs with a real model differ, so that three runs are compared by their middle value.
- [ ] 1.7 Test: When the benchmark runs twice with recorded answers, both reports are equal apart from times.
- [ ] 1.8 Test: When a newer report keeps one criterion fewer, `--compare` names the case and ends with 1.
- [ ] 1.9 Test: When a case expects something that no requirement has, the report names the group of words.
- [ ] 1.10 Test: When `go test ./...` runs, all cases run with recorded answers in less than 20 seconds.

## 2. Cover all kinds of ideas and plant defects ([#101](https://github.com/itumor/ideamill/issues/101); R29, R32)

- [ ] 2.1 At least one case for each kind: small feature, bug fix, change of the architecture, incomplete idea, contradicting wishes, several components, a feature that depends on the repo, one that touches security, and criteria with several conditions and results. A test fails when a kind has no case.
- [ ] 2.2 All repos, names and texts in the cases are invented. Each case has expected contents that a person can read and argue about.
- [ ] 2.3 Planted defects, made in Go from a good specification: a requirement removed, a criterion changed, two that contradict each other, a scenario without a result, a double, a ticket without a requirement, evidence with a wrong quote, an invented scope item, a vague criterion, a missing way back.
- [ ] 2.4 The report has for each kind of defect how many were found, by Go and by the reviewer, and how many findings a good specification gets without a reason.
- [ ] 2.5 Defects that Go can find must be found by Go, without a model. `go test` checks that.
- [ ] 2.6 Test: When the last case of a kind is removed, a test fails and names the kind.
- [ ] 2.7 Test: When a requirement is removed from a good specification, Go finds it without a model.
- [ ] 2.8 Test: When a good specification is reviewed with its recorded answer, no blocker is reported.
- [ ] 2.9 Test: When the reviewer misses a planted contradiction, the report counts it as missed.

## 3. Prove the way from an idea to a ready specification ([#103](https://github.com/itumor/ideamill/issues/103); R33)

- [ ] 3.1 A test in `internal/bench` runs each case through interview or brief, reading, plan, requirements, design, review, improvement, trace, score, gate, files and issue texts, with recorded answers and a GitHub in memory.
- [ ] 3.2 Targets for good cases: all confirmed criteria kept, all requirements traced to a ticket and a test, no blocking question, the OpenSpec check passes, at least 90 points.
- [ ] 3.3 Cases that must not pass: the incomplete idea and the contradicting wishes stop at the gate with a question; the case with a high score and one failed check is refused.
- [ ] 3.4 The two real cases show each criterion that was left out on 2026-12-31 with its requirement and its number.
- [ ] 3.5 `docs/specification.md` explains in simple words the way, the score, the gate and the numbers. `docs/architecture.md` has a short overview of the new parts, and `docs/benchmark.md` how to repeat the proof with a real model.
- [ ] 3.6 Test: When a good case loses one criterion on the way, the test fails and names it.
- [ ] 3.7 Test: When the incomplete idea runs through, it does not pass the gate and has a question for the person.
- [ ] 3.8 Test: When the two real cases run through, all 25 criteria have a number and stand in the files.
- [ ] 3.9 Test: When the whole test runs, it takes less than 30 seconds without a network.
