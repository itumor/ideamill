# Tasks

## 1. Keep every acceptance criterion in the specification ([#82](https://github.com/itumor/ideamill/issues/82); R1)

- [ ] 1.1 `sortCriteria` keeps what `split` understands as it is now. Every other criterion becomes a requirement too, with the scenario `- **WHEN** the ticket "<title>" is checked` and `- **THEN** <criterion>`.
- [ ] 1.2 A criterion that makes a requirement of more than 500 characters gets the text `The system SHALL meet the criterion in the scenario below.`, and stands whole below THEN.
- [ ] 1.3 The list of criteria that are no requirements goes away in `design.md`. In its place one sentence says how many scenarios were written without a condition, if there are any.
- [ ] 1.4 `ErrNoRequirement` stays for a plan without any criterion. The page and `docs/architecture.md` say what is true now.
- [ ] 1.5 The fixture below goes to `internal/openspec/testdata/real/`, one file for each plan, word for word. The brief and the epic in the test are short ones of your own.
- [ ] 1.6 Test: When the two plans of the fixture are exported, all 15 and all 10 criteria stand word for word in a THEN step or as a pair of WHEN and THEN.
- [ ] 1.7 Test: When a criterion has 700 characters, `openspec.Check` accepts the files and the whole criterion stands in them.
- [ ] 1.8 Test: When a plan has no criterion that names a condition, the download works.
- [ ] 1.9 Test: When a criterion has a condition and a result, its requirement is the same as before.

## 2. Give confirmed statements lasting numbers and never lose one ([#83](https://github.com/itumor/ideamill/issues/83); R4, R5)

- [ ] 2.1 `session.Session` gets `Statements`: `{id, kind, text, message, confirmed, gone}`. `kind` is problem, users, outcome, in_scope, out_of_scope, constraint, decision, assumption, risk or term. `id` is `S1`, `S2` and so on. `message` is the index of the message of the person in whose round it appeared.
- [ ] 2.2 Go compares the old and the new brief after each round. An equal text keeps its number, a new one gets the next, and a removed one is marked `gone`. A number is never used again.
- [ ] 2.3 The answer of the interview gets `replaced`: `{old, new, quote}`, with an empty `new` for something that goes away. A reworded statement keeps its number.
- [ ] 2.4 An answer is refused, as other rules do it, when a confirmed statement is missing or changed without an entry in `replaced` whose quote stands word for word in the new message of the person. Confirmed are decisions, scope, constraints and the outcome. Assumptions and risks may change freely; the rules for open points stay.
- [ ] 2.5 Dropping a scope item in the plan (`dropScope`) marks its statement too.
- [ ] 2.6 A session without `statements` gets them from its brief when it is read. `docs/architecture.md` describes the field and the rule.
- [ ] 2.7 Test: When an answer leaves out a decision without a quote, it is refused and the stored brief stays as it was.
- [ ] 2.8 Test: When the person takes a decision back in their own words, its statement is marked as gone and keeps its number.
- [ ] 2.9 Test: When a statement is reworded with a quote, it keeps its number.
- [ ] 2.10 Test: When the newest statement goes away and another one is added, the new one gets the next number and not the old one.
- [ ] 2.11 Test: When an old session file without the field is opened, every entry of its brief has a number.

## 3. Store requirements and scenarios in the plan ([#85](https://github.com/itumor/ideamill/issues/85); R3, R4, R6)

- [ ] 3.1 In `internal/plan`: `Plan` gets `Spec *Spec` with the JSON name `spec` and `omitempty`. `Spec` has `last` (the highest number given) and `requirements`.
- [ ] 3.2 `Requirement`: `id` (`R1`, given by Go), `epic`, `name`, `kind` (functional, quality, security, privacy, compatibility or operation), `text` with SHALL or MUST, `critical`, `from` (numbers of statements), `scenarios`.
- [ ] 3.3 `Scenario`: `id` (`R1.1`), `name`, the lists `given`, `when` and `then`, `of` (`{ticket, text}`: the criteria that it carries, word for word), `test` (how it is checked) and `plain` (true if Go wrote it without a model).
- [ ] 3.4 `plan.Complete(plan)` adds a plain scenario, as the export writes it now, for each criterion that no scenario carries. It changes nothing else, and a second call changes nothing.
- [ ] 3.5 `plan.CheckSpec(plan)` returns problems: a criterion without a scenario, a scenario or a requirement without a source, unknown epics, tickets or criteria, two equal names in one epic, no scenario, no `when` or `then`, more than 500 characters, neither SHALL nor MUST, wrong or doubled numbers.
- [ ] 3.6 These problems do not block the approval. The hash of the plan covers `spec`, so one approval counts for both.
- [ ] 3.7 Test: When a plan without `spec` is encoded, its hash is the same as before; a test has a fixed hash for it.
- [ ] 3.8 Test: When a requirement changes after the approval, the plan needs a new approval.
- [ ] 3.9 Test: When `Complete` runs on the two plans in `internal/openspec/testdata/real`, `CheckSpec` finds no criterion without a scenario.
- [ ] 3.10 Test: When the requirement with the highest number is removed and another one added, the number is not used again.
- [ ] 3.11 Test: When the page saves a plan with `spec`, nothing of it is lost.

## 4. Turn criteria into requirements with scenarios ([#89](https://github.com/itumor/ideamill/issues/89); R1, R2, R3)

- [ ] 4.1 A step in `internal/plan/make` after the repairs, one call for each epic: it gets the tickets of the epic, the statements with their numbers and the requirements that exist, and returns requirements without numbers. Go gives the numbers.
- [ ] 4.2 The instructions, in a file of their own: one behavior for each requirement, one SHALL, observable from outside, no names of code. One step for each condition and each result. A fact that always holds gets the moment at which somebody can see it as its condition. Several criteria may share a requirement as scenarios.
- [ ] 4.3 Go refuses an answer once, with the reasons of `plan.CheckSpec`, when a criterion is missing or a source does not exist.
- [ ] 4.4 What is still missing after the second answer gets a plain scenario from `plan.Complete`. A failed step never loses the plan.
- [ ] 4.5 After a change by hand or by an instruction only criteria that lost their scenario are asked again, with a button. Until then `Complete` fills them.
- [ ] 4.6 A requirement is `critical` if a confirmed decision, security, privacy or the outcome depends on it.
- [ ] 4.7 Test: When the model leaves out a criterion twice, the plan has a plain scenario with this criterion.
- [ ] 4.8 Test: When a criterion names two conditions and two results, a scenario with four steps passes the check.
- [ ] 4.9 Test: When an answer names a criterion that does not exist, it is refused with its text.
- [ ] 4.10 Test: When the step fails, the plan is stored with plain scenarios and the page says so.
- [ ] 4.11 Test: When the plan is made again, no number of a removed requirement comes back.

## 5. Export requirements with several conditions and results ([#90](https://github.com/itumor/ideamill/issues/90); R1, R2)

- [ ] 5.1 `spec.md` comes from `plan.Spec`, completed by `plan.Complete`. A plan without `spec` gives the same files as now.
- [ ] 5.2 Each requirement has all its scenarios. Steps are `GIVEN`, `WHEN` and `THEN`; each further one of a kind is `- **AND** ...`.
- [ ] 5.3 The number stands in a line `<!-- R1 -->` below the text of the requirement. Names stay free of numbers, because OpenSpec finds requirements by their name.
- [ ] 5.4 `tasks.md` names in each group the requirements that it builds, such as `(R1, R4)`, and the groups that it waits for.
- [ ] 5.5 A new file `traceability.md` in the folder of the change: a table with statement, requirement, scenario, ticket and test. `fileName` and `Check` know it.
- [ ] 5.6 `Check` allows the new steps and a comment, and refuses more than 10 requirements in one change with a warning in `design.md` and not with an error.
- [ ] 5.7 `docs/reference/openspec-format.md` names the steps GIVEN and AND, and that further files in the folder are ignored by the program.
- [ ] 5.8 Test: When a scenario has two conditions and two results, its four steps stand in the file in the right order.
- [ ] 5.9 Test: When the program `openspec` is installed, its strict check accepts the example with numbers, AND steps and `traceability.md`.
- [ ] 5.10 Test: When a plan without `spec` is exported, the files are the same as before.
- [ ] 5.11 Test: When a requirement has a number, the same number stands in `spec.md`, `tasks.md` and `traceability.md`.

## 6. Find requirements that are missing, double or left alone ([#92](https://github.com/itumor/ideamill/issues/92); R7)

- [ ] 6.1 `internal/trace`: `Of(session)` returns the links from statement to requirement, scenario, ticket, test and issue, and a list of gaps. No model.
- [ ] 6.2 Kinds of gaps: `not_specified` (a confirmed statement without a requirement), `not_built` (a requirement without a ticket), `not_tested` (a scenario without a test), `without_source`, `unknown` (a link to nothing), `double` (two requirements with the same words, or one criterion in two requirements) and `not_published` (a ticket without an issue, only after publishing).
- [ ] 6.3 Each gap has the kind, the numbers, a sentence that says what to do, and whether it is critical. Statements out of scope, terms and the problem need no requirement.
- [ ] 6.4 `GET /api/sessions/{id}/trace` returns links and gaps for the saved plan with its hash.
- [ ] 6.5 The page shows below the plan how many statements are covered, and the gaps.
- [ ] 6.6 Test: When a confirmed scope item has no requirement, the answer has one gap `not_specified` with its number.
- [ ] 6.7 Test: When no ticket builds a requirement, the answer has one gap `not_built`.
- [ ] 6.8 Test: When everything is linked, the list of gaps is empty and each confirmed statement leads to a ticket and a test.
- [ ] 6.9 Test: When two requirements differ only in capital letters and spaces, they are named as double.

## 7. Write changed, removed and renamed requirements ([#93](https://github.com/itumor/ideamill/issues/93); R9)

- [ ] 7.1 Reading a repo also reads `openspec/specs/*/spec.md` from the same commit, within the limits for files. `internal/openspec` parses purpose, requirements and scenarios.
- [ ] 7.2 `Requirement` gets `change` (added, modified, removed or renamed; empty means added), `spec` (the folder of the capability), `was` (the old name), `reason` and `migration`.
- [ ] 7.3 The step that makes requirements gets the existing ones that fit the epic and says which of them change. Go checks that each target exists by its exact name.
- [ ] 7.4 Export: `MODIFIED` has the whole requirement with every scenario that stays; a scenario that goes away is named in `reason`. `REMOVED` has Reason and Migration. `RENAMED` has FROM and TO. A renamed requirement that also changes stands below `MODIFIED` with its new name.
- [ ] 7.5 `proposal.md` lists changed capabilities below `### Modified Capabilities`. An existing capability gets no `## Purpose`.
- [ ] 7.6 `Check` refuses: a name in two of the parts, an unknown target, an added name that exists, a changed requirement that silently loses a scenario.
- [ ] 7.7 `docs/reference/openspec-format.md` describes the four kinds with an example.
- [ ] 7.8 Test: When the plan changes one of two scenarios of a requirement, both stand below `MODIFIED`.
- [ ] 7.9 Test: When the target of a change does not exist, the export refuses it and names it.
- [ ] 7.10 Test: When a requirement is renamed and changed, the files pass the strict check of the program `openspec`, if it is installed.
- [ ] 7.11 Test: When the repo has no specifications, the files are the same as before.

## 8. See and correct requirements in the page ([#95](https://github.com/itumor/ideamill/issues/95); R8)

- [ ] 8.1 Each epic in the plan shows its requirements: number, name, text, kind, whether it is critical, scenarios with steps, and the statement and the criteria from which they come.
- [ ] 8.2 Name, text and steps can be edited, steps added and taken out. Taking out a requirement needs a reason and names the criteria that would lose their place.
- [ ] 8.3 A corrected requirement is marked like a ticket that was edited by hand. Making requirements again leaves it alone.
- [ ] 8.4 Problems of `plan.CheckSpec` stand beside the requirement that they concern.
- [ ] 8.5 The logic has its own module with tests. Everything works with the keyboard.
- [ ] 8.6 Test: When a person changes a step and saves, the downloaded files have the new step.
- [ ] 8.7 Test: When requirements are made again, a corrected one keeps its text.
- [ ] 8.8 Test: When a requirement is taken out, its criteria stand in plain scenarios and are not lost.
- [ ] 8.9 Test: When a text has HTML in it, the page shows it as text.
