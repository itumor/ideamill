# Tasks

## 1. Make a requirement from every acceptance criterion ([#82](https://github.com/itumor/ideamill/issues/82); R1, R3, R4)

- [ ] 1.1 In `internal/plan`, in files of their own: `Spec` with `last` (the highest number given) and `requirements`. `plan.Plan` stays as it is.
- [ ] 1.2 `Requirement`: `id` (`R1`, given by Go), `epic`, `name`, `kind` (functional, quality, security, privacy, compatibility or operation), `text` with SHALL or MUST, `critical`, `from` (numbers of statements), `scenarios`.
- [ ] 1.3 `Scenario`: `id` (`R1.1`), `name`, the lists `given`, `when` and `then`, `of` (`{ticket, text}`: the criteria that it carries, word for word), `test` (how it is checked) and `plain` (true if Go wrote it without a model).
- [ ] 1.4 `plan.Complete(plan, spec)` returns the specification with a plain requirement for each criterion that no scenario carries. If the rule of `split` in `internal/openspec` understands the criterion, its condition and its result are the steps. Otherwise the steps are WHEN `the ticket "<title>" is checked` and THEN the criterion. The rule moves to a place that both packages can use, and `split` calls it.
- [ ] 1.5 A text of more than 500 characters becomes `The system SHALL meet the criterion in the scenario below.`, and the whole criterion stands in the scenario. Names are unique within an epic.
- [ ] 1.6 `plan.CheckSpec(plan, spec)` returns problems: a criterion without a scenario, a scenario or a requirement without a source, unknown epics, tickets or criteria, two equal names in one epic, no scenario, no `when` or `then`, more than 500 characters, neither SHALL nor MUST, wrong or doubled numbers.
- [ ] 1.7 The fixture below goes to `internal/plan/testdata/real/`, one file for each plan, word for word. The epic in the test is a short one of your own.
- [ ] 1.8 Test: When `Complete` runs on the two plans of the fixture, all 15 and all 10 criteria stand word for word in `of` of a scenario, and `CheckSpec` finds nothing.
- [ ] 1.9 Test: When a criterion has 700 characters, no text of a requirement is longer than 500 and the whole criterion stands in its scenario.
- [ ] 1.10 Test: When a criterion has one condition and one result, they are the steps of its scenario.
- [ ] 1.11 Test: When `Complete` runs a second time, it changes nothing.
- [ ] 1.12 Test: When the requirement with the highest number is removed and another one added, the number is not used again.
- [ ] 1.13 Test: When a requirement names a criterion that does not exist, `CheckSpec` names it.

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

## 3. Store the requirements and approve them with the plan ([#85](https://github.com/itumor/ideamill/issues/85); R4, R6)

- [ ] 3.1 `session.Session` gets `Specs` (JSON `specs`), a map from the `plan_sha256` of a plan to its `plan.Spec`. Only the entry of the present plan counts. `plan.Plan` and its hash stay as they are.
- [ ] 3.2 `GET /api/sessions/{id}/spec` returns `{plan_sha256, spec_sha256, spec, problems}`; 404 if the plan has no specification. The problems are those of `plan.CheckSpec`; they do not block the approval.
- [ ] 3.3 `PUT /api/sessions/{id}/spec` takes `{plan_sha256, spec_sha256, spec}`, completes it with `plan.Complete` and returns the same as `GET`. `spec_sha256` is the one that the page showed, empty if there was none. 409 if the plan or the stored specification is another one.
- [ ] 3.4 When a plan with a specification is changed, the specification moves to the new plan: references to criteria that are gone go away, requirements without any criterion too, and `Complete` adds what is new. Numbers stay.
- [ ] 3.5 One approval: a changed specification takes back the approval of its plan, and the stage changes as it does for a changed plan. `POST /api/sessions/{id}/approve` accepts `spec_sha256`. If the plan has a specification, it is needed and has to be the stored one, otherwise 409. The page sends it then.
- [ ] 3.6 Test: When a session has no specification, approving and publishing work as before.
- [ ] 3.7 Test: When a requirement changes after the approval, publishing is refused until the plan is approved again.
- [ ] 3.8 Test: When an approval names another `spec_sha256` than the stored one, the answer is 409 and nothing is approved.
- [ ] 3.9 Test: When one criterion of a plan is reworded, a scenario carries the new words and all other requirements keep their numbers.
- [ ] 3.10 Test: When the session is opened again, the specification is the same.

## 4. Turn criteria into requirements with scenarios ([#89](https://github.com/itumor/ideamill/issues/89); R1, R2, R3)

- [ ] 4.1 `POST /api/sessions/{id}/spec` with `{plan_sha256}` writes the specification, in a package of its own. `internal/plan/make` and its calls stay as they are. There is one call for each epic: it gets the tickets of the epic, the statements with their numbers, the evidence if there is any, and the requirements that exist, and returns requirements without numbers. Go gives the numbers.
- [ ] 4.2 The page has a button "Write the specification" below the plan, in a module of its own. It runs a list of steps one after the other and says which one runs. This ticket has the steps "read the code", if #86 is there, and "requirements"; later tickets add steps to the list. Tests of the button use their own list.
- [ ] 4.3 The instructions, in a file of their own: one behavior for each requirement, one SHALL, observable from outside, no names of code. One step for each condition and each result. A fact that always holds gets the moment at which somebody can see it as its condition. Several criteria may share a requirement as scenarios.
- [ ] 4.4 Go refuses an answer once, with the reasons of `plan.CheckSpec`, when a criterion is missing or a source does not exist.
- [ ] 4.5 What is still missing after the second answer gets a plain requirement from `plan.Complete`. A failed step stores the plain ones and never loses the plan.
- [ ] 4.6 A second run asks only for criteria whose scenario is missing or plain. Everything else keeps its words and its number.
- [ ] 4.7 A requirement is `critical` if a confirmed decision, security, privacy or the outcome depends on it.
- [ ] 4.8 Test: When the model leaves out a criterion twice, the plan has a plain scenario with this criterion.
- [ ] 4.9 Test: When a criterion names two conditions and two results, a scenario with four steps passes the check.
- [ ] 4.10 Test: When an answer names a criterion that does not exist, it is refused with its text.
- [ ] 4.11 Test: When the step fails, the stored specification has plain scenarios for all criteria and the page says so.
- [ ] 4.12 Test: When the specification is written again, no number of a removed requirement comes back.

## 5. Export requirements with several conditions and results ([#90](https://github.com/itumor/ideamill/issues/90); R1, R2)

- [ ] 5.1 If the plan has a specification, `spec.md` is written from it, completed by `plan.Complete`, and the download works for every criterion. A plan without one gives the same files as now, and `openspec.Files` keeps its signature.
- [ ] 5.2 Each requirement has all its scenarios. Steps are `GIVEN`, `WHEN` and `THEN`; each further one of a kind is `- **AND** ...`.
- [ ] 5.3 The number stands in a line `<!-- R1 -->` below the text of the requirement. Names stay free of numbers, because OpenSpec finds requirements by their name.
- [ ] 5.4 `tasks.md` names in each group the requirements that it builds, such as `(R1, R4)`, and the groups that it waits for.
- [ ] 5.5 A new file `traceability.md` in the folder of the change: a table with statement, requirement, scenario, ticket and test.
- [ ] 5.6 `Check` keeps its rules for files without a specification. The files of a specification have a check of their own beside it, with the same limits, that also allows several scenarios, `GIVEN`, `AND`, comments with numbers and `traceability.md`. More than 10 requirements in one change are a sentence in `design.md` and not an error.
- [ ] 5.7 `docs/reference/openspec-format.md` names the steps GIVEN and AND, and that further files in the folder are ignored by the program.
- [ ] 5.8 Test: When the two plans in `internal/plan/testdata/real` get a plain specification and are exported, all 25 criteria stand word for word in a `spec.md`.
- [ ] 5.9 Test: When a scenario has two conditions and two results, its four steps stand in the file in the right order.
- [ ] 5.10 Test: When the program `openspec` is installed, its strict check accepts the example with numbers, AND steps and `traceability.md`.
- [ ] 5.11 Test: When a plan without `spec` is exported, the files are the same as before.
- [ ] 5.12 Test: When a requirement has a number, the same number stands in `spec.md`, `tasks.md` and `traceability.md`.

## 6. Find requirements that are missing, double or left alone ([#92](https://github.com/itumor/ideamill/issues/92); R7)

- [ ] 6.1 `internal/trace`: `Of(session)` returns the links from statement to requirement, scenario, ticket, test and issue, and a list of gaps. No model.
- [ ] 6.2 Kinds of gaps: `not_specified` (a confirmed statement without a requirement), `not_built` (a requirement without a ticket), `not_tested` (a scenario without a test), `without_source`, `unknown` (a link to nothing), `double` (two requirements with the same words, or one criterion in two requirements) and `not_published` (a ticket without an issue, only after publishing).
- [ ] 6.3 Each gap has the kind, the numbers, a sentence that says what to do, and whether it is critical. Statements out of scope, terms and the problem need no requirement.
- [ ] 6.4 `GET /api/sessions/{id}/trace` returns links and gaps for the saved plan and its specification with both hashes; 404 if there is no specification.
- [ ] 6.5 The page shows below the plan how many statements are covered, and the gaps.
- [ ] 6.6 Test: When a confirmed scope item has no requirement, the answer has one gap `not_specified` with its number.
- [ ] 6.7 Test: When no ticket builds a requirement, the answer has one gap `not_built`.
- [ ] 6.8 Test: When everything is linked, the list of gaps is empty and each confirmed statement leads to a ticket and a test.
- [ ] 6.9 Test: When two requirements differ only in capital letters and spaces, they are named as double.

## 7. Write changed, removed and renamed requirements ([#93](https://github.com/itumor/ideamill/issues/93); R9)

- [ ] 7.1 Reading the code (`POST /api/sessions/{id}/evidence`) also reads `openspec/specs/*/spec.md` from the same commit, within the limits, and keeps them in `Code`. `internal/openspec` parses purpose, requirements and scenarios.
- [ ] 7.2 `Requirement` gets `change` (added, modified, removed or renamed; empty means added), `spec` (the folder of the capability), `was` (the old name), `reason` and `migration`.
- [ ] 7.3 The step that makes requirements gets the existing ones that fit the epic and says which of them change. Go checks that each target exists by its exact name.
- [ ] 7.4 Export: `MODIFIED` has the whole requirement with every scenario that stays; a scenario that goes away is named in `reason`. `REMOVED` has Reason and Migration. `RENAMED` has FROM and TO. A renamed requirement that also changes stands below `MODIFIED` with its new name.
- [ ] 7.5 `proposal.md` lists changed capabilities below `### Modified Capabilities`. An existing capability gets no `## Purpose`.
- [ ] 7.6 The check for the files of a specification allows the four kinds and refuses: a name in two of the parts, an unknown target, an added name that exists, a changed requirement that silently loses a scenario.
- [ ] 7.7 `docs/reference/openspec-format.md` describes the four kinds with an example.
- [ ] 7.8 Test: When the plan changes one of two scenarios of a requirement, both stand below `MODIFIED`.
- [ ] 7.9 Test: When the target of a change does not exist, the export refuses it and names it.
- [ ] 7.10 Test: When a requirement is renamed and changed, the files pass the strict check of the program `openspec`, if it is installed.
- [ ] 7.11 Test: When the repo has no specifications, the files are the same as before.

## 8. See and correct requirements in the page ([#95](https://github.com/itumor/ideamill/issues/95); R8)

- [ ] 8.1 Each epic in the plan shows its requirements: number, name, text, kind, whether it is critical, scenarios with steps, and the statement and the criteria from which they come.
- [ ] 8.2 Name, text and steps can be edited, steps added and taken out. Taking out a requirement needs a reason and names the criteria that would lose their place.
- [ ] 8.3 A corrected requirement gets the mark `edited` in the specification. Writing the specification again leaves it alone.
- [ ] 8.4 Problems of `plan.CheckSpec` stand beside the requirement that they concern.
- [ ] 8.5 The logic has its own module with tests. Everything works with the keyboard.
- [ ] 8.6 Test: When a person changes a step and saves, the downloaded files have the new step.
- [ ] 8.7 Test: When requirements are made again, a corrected one keeps its text.
- [ ] 8.8 Test: When a requirement is taken out, its criteria stand in plain scenarios and are not lost.
- [ ] 8.9 Test: When a text has HTML in it, the page shows it as text.
