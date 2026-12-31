# Better specifications: assessment, gaps and plan

Made on 2026-12-31 from the code at `2d03ebd`, the two plans that were exported that day, and OpenSpec 2.5.0. The requirements, designs and tasks are in [four OpenSpec changes](../openspec/changes); the tickets are the sub-issues of [#78](https://github.com/itumor/ideamill/issues/78), [#79](https://github.com/itumor/ideamill/issues/79), [#80](https://github.com/itumor/ideamill/issues/80), [#81](https://github.com/itumor/ideamill/issues/81).

## Where Ideamill stands

Interview, plan, score, publishing and OpenSpec files work. On the way from the talk to the files these things get lost or stay unchecked:

| What | Where in the code | Tickets |
|---|---|---|
| 2 of 25 real acceptance criteria became requirements (1 of 15 and 1 of 10); the others are a list in `design.md` | `internal/openspec/openspec.go`, `sortCriteria` | [#82](https://github.com/itumor/ideamill/issues/82), [#89](https://github.com/itumor/ideamill/issues/89), [#90](https://github.com/itumor/ideamill/issues/90) |
| Each round replaces the whole brief. A confirmed decision that the model forgets is gone | `internal/interview/interview.go`, `newBrief` | [#83](https://github.com/itumor/ideamill/issues/83) |
| The words that prove a decision are checked and then dropped | same place | [#84](https://github.com/itumor/ideamill/issues/84) |
| The plan gets only the brief: no facts, rules or file names of the repo | `internal/server/plans.go` | [#84](https://github.com/itumor/ideamill/issues/84) |
| Code is never read, so designs and tickets guess about it | `internal/tracker/github/context.go` | [#86](https://github.com/itumor/ideamill/issues/86), [#91](https://github.com/itumor/ideamill/issues/91) |
| Success is one free sentence. Needs, impact, dependencies and alternatives are not asked | `internal/session/session.go`, `Brief` | [#87](https://github.com/itumor/ideamill/issues/87) |
| `design.md` repeats the brief and has no technical design | `internal/openspec/openspec.go`, `design` | [#94](https://github.com/itumor/ideamill/issues/94) |
| Milestones and what a ticket covers are missing in the files | `internal/openspec/openspec.go` | [#90](https://github.com/itumor/ideamill/issues/90) |
| The look at the whole plan belongs to the step that wrote it, and nothing checks its answer | `internal/plan/make/make.go` | [#98](https://github.com/itumor/ideamill/issues/98), [#100](https://github.com/itumor/ideamill/issues/100) |
| The score judges the form of single tickets and blocks nothing | `internal/readiness`, `internal/server/plans.go` | [#96](https://github.com/itumor/ideamill/issues/96), [#99](https://github.com/itumor/ideamill/issues/99) |
| An issue has no open questions, scope, risk or context, and lists the assumptions of the whole session | `internal/tracker/text.go` | [#97](https://github.com/itumor/ideamill/issues/97) |
| Nobody can measure whether a change makes specifications better | missing | [#88](https://github.com/itumor/ideamill/issues/88), [#101](https://github.com/itumor/ideamill/issues/101), [#103](https://github.com/itumor/ideamill/issues/103) |

What is good and stays: answers in a fixed form that Go checks, word-for-word references as proof, exact approval by hash, two approvals before a factory starts, no dependencies.

## Compared with OpenSpec

| OpenSpec | Ideamill today | Tickets |
|---|---|---|
| One behavior for each requirement, observable from outside | The words of the ticket, with "SHALL meet this criterion" in front | [#89](https://github.com/itumor/ideamill/issues/89) |
| Several scenarios, steps GIVEN and AND, failures and limits | Exactly one WHEN and one THEN | [#90](https://github.com/itumor/ideamill/issues/90) |
| ADDED, MODIFIED, REMOVED, RENAMED | Only ADDED | [#93](https://github.com/itumor/ideamill/issues/93) |
| Capabilities are lasting behavior, looked up in `openspec/specs/` | One new capability for each epic; existing ones are not read | [#93](https://github.com/itumor/ideamill/issues/93) |
| Design only as deep as needed, with a migration plan and open questions | Always the same four headings | [#94](https://github.com/itumor/ideamill/issues/94) |
| Tasks name how they are checked | Tests stand there, without a link to a requirement | [#90](https://github.com/itumor/ideamill/issues/90) |
| At most 10 changes of requirements in one change | No limit | [#90](https://github.com/itumor/ideamill/issues/90) |
| No numbers and no trace; requirements are found by name | The same; numbers are added as comments and as `traceability.md` | [#92](https://github.com/itumor/ideamill/issues/92), [#90](https://github.com/itumor/ideamill/issues/90) |

## Architecture

New parts have a thick border. Models propose, Go checks and decides.

```mermaid
flowchart LR
  talk[Interview] --> st[Statements S1..]:::new --> plan[Plan]
  repo[Repo] --> facts[Facts] --> plan
  repo --> code[Code and evidence E1..]:::new --> plan
  plan --> req[Requirements R1..]:::new --> des[Design]:::new
  code --> des
  des --> files[OpenSpec files]
  files --> tr[Trace and checks]:::new --> sc[Score]:::new
  files --> rev[Independent review]:::new --> sc
  sc -->|below the threshold| imp[Improve, at most 3 rounds]:::new --> req
  sc --> ok{Approval of a person} --> iss[Issues] --> gate{Gate}:::new --> fac[Factory]
  classDef new stroke-width:3px
```

- **`plan.Spec`** holds requirements, scenarios and design. It is stored beside the plan, under the hash of the plan. One approval covers both, because a changed specification takes it back. Old plans keep their hash and their files.
- **Steps of their own** after the plan, behind one button: read the code, requirements, assumptions, design, review, improve. What exists keeps its calls.
- **`session.Statements`** holds what was said and settled, with lasting numbers.
- **`internal/trace`** follows statement, requirement, scenario, ticket, test and issue, and names the gaps. No model.
- **`internal/quality`** computes the score from findings, runs review and improvement, and says whether a release may start.
- **`internal/bench`** measures all of it with fixed cases.

Rules that hold everywhere: a model never gives a score or a number. Everything that it claims needs a quote that Go finds. What a person confirmed is changed only with words of the person. What fails is visible and never lost. The reasons and the alternatives are in the `design.md` of each change.

## Score and gate

| Category | Points | What costs points, for example |
|---|---:|---|
| User intent and understanding | 15 | a confirmed statement without a requirement, a success criterion that nobody can measure |
| Scope and non-goals | 10 | a scope item without a ticket, an invented one |
| Repository awareness and evidence | 10 | a statement about code without evidence, an unchecked assumption |
| Technical design and decisions | 15 | a missing topic for this depth, a decision without an alternative |
| Formal specification | 20 | a plain scenario, a double, a failed OpenSpec check |
| Acceptance criteria and tests | 15 | a vague criterion, a scenario without a test |
| Implementation tasks | 10 | a ticket below 85, one that is too large |
| Traceability | 5 | a link that is missing or points to nothing |

A release needs at least 90 points **and** no failed mandatory check. The list of these checks is in [#99](https://github.com/itumor/ideamill/issues/99). A draft can always be downloaded and says that it is one.

## Tickets in their order

Tickets of one step can be built at the same time. The step is also the priority.

| Step | Ticket | What it does | Requirements | Risk | Waits for |
|---:|---|---|---|---|---|
| 1 | [#82](https://github.com/itumor/ideamill/issues/82) | Make a requirement from every acceptance criterion | R1, R3, R4 | low | nothing |
| 1 | [#83](https://github.com/itumor/ideamill/issues/83) | Give confirmed statements lasting numbers and never lose one | R4, R5 | high | nothing |
| 1 | [#84](https://github.com/itumor/ideamill/issues/84) | Give the plan what was read in the repo | R10 | medium | nothing |
| 2 | [#85](https://github.com/itumor/ideamill/issues/85) | Store the requirements and approve them with the plan | R4, R6 | medium | [#82](https://github.com/itumor/ideamill/issues/82) |
| 2 | [#86](https://github.com/itumor/ideamill/issues/86) | Read the code that an idea touches | R11, R12, R13 | high | [#84](https://github.com/itumor/ideamill/issues/84) |
| 2 | [#88](https://github.com/itumor/ideamill/issues/88) | Measure specifications with a fixed set of ideas | R29, R30, R31 | medium | [#82](https://github.com/itumor/ideamill/issues/82) |
| 3 | [#89](https://github.com/itumor/ideamill/issues/89) | Turn criteria into requirements with scenarios | R1, R2, R3 | high | [#85](https://github.com/itumor/ideamill/issues/85), [#83](https://github.com/itumor/ideamill/issues/83) |
| 3 | [#90](https://github.com/itumor/ideamill/issues/90) | Export requirements with several conditions and results | R1, R2 | medium | [#85](https://github.com/itumor/ideamill/issues/85) |
| 4 | [#92](https://github.com/itumor/ideamill/issues/92) | Find requirements that are missing, double or left alone | R7 | medium | [#89](https://github.com/itumor/ideamill/issues/89) |
| 4 | [#93](https://github.com/itumor/ideamill/issues/93) | Write changed, removed and renamed requirements | R9 | high | [#90](https://github.com/itumor/ideamill/issues/90), [#89](https://github.com/itumor/ideamill/issues/89), [#86](https://github.com/itumor/ideamill/issues/86) |
| 4 | [#87](https://github.com/itumor/ideamill/issues/87) | Settle needs, success, impact and alternatives in the interview | R14, R15 | medium | [#83](https://github.com/itumor/ideamill/issues/83), [#90](https://github.com/itumor/ideamill/issues/90) |
| 4 | [#91](https://github.com/itumor/ideamill/issues/91) | Check technical assumptions against the repo | R12, R18 | medium | [#83](https://github.com/itumor/ideamill/issues/83), [#86](https://github.com/itumor/ideamill/issues/86), [#90](https://github.com/itumor/ideamill/issues/90) |
| 4 | [#94](https://github.com/itumor/ideamill/issues/94) | Write a technical design as deep as the risk | R12, R16, R17 | high | [#86](https://github.com/itumor/ideamill/issues/86), [#89](https://github.com/itumor/ideamill/issues/89), [#90](https://github.com/itumor/ideamill/issues/90) |
| 5 | [#95](https://github.com/itumor/ideamill/issues/95) | See and correct requirements in the page | R8 | medium | [#92](https://github.com/itumor/ideamill/issues/92) |
| 5 | [#96](https://github.com/itumor/ideamill/issues/96) | Score a specification with reasons | R19, R20, R21 | medium | [#92](https://github.com/itumor/ideamill/issues/92), [#94](https://github.com/itumor/ideamill/issues/94), [#87](https://github.com/itumor/ideamill/issues/87), [#91](https://github.com/itumor/ideamill/issues/91) |
| 5 | [#97](https://github.com/itumor/ideamill/issues/97) | Write issues that can be built alone | R28 | medium | [#92](https://github.com/itumor/ideamill/issues/92), [#94](https://github.com/itumor/ideamill/issues/94), [#91](https://github.com/itumor/ideamill/issues/91) |
| 6 | [#98](https://github.com/itumor/ideamill/issues/98) | Let an independent reviewer look for gaps | R22 | medium | [#96](https://github.com/itumor/ideamill/issues/96) |
| 6 | [#99](https://github.com/itumor/ideamill/issues/99) | Release only specifications that are ready | R26, R27 | high | [#96](https://github.com/itumor/ideamill/issues/96), [#32](https://github.com/itumor/ideamill/issues/32) |
| 7 | [#100](https://github.com/itumor/ideamill/issues/100) | Improve a specification until it is good enough | R23, R24 | high | [#98](https://github.com/itumor/ideamill/issues/98) |
| 7 | [#101](https://github.com/itumor/ideamill/issues/101) | Cover all kinds of ideas and plant defects | R29, R32 | medium | [#88](https://github.com/itumor/ideamill/issues/88), [#98](https://github.com/itumor/ideamill/issues/98) |
| 8 | [#102](https://github.com/itumor/ideamill/issues/102) | Compare revisions of a specification | R25 | low | [#100](https://github.com/itumor/ideamill/issues/100) |
| 9 | [#103](https://github.com/itumor/ideamill/issues/103) | Prove the way from an idea to a ready specification | R33 | medium | [#100](https://github.com/itumor/ideamill/issues/100), [#99](https://github.com/itumor/ideamill/issues/99), [#97](https://github.com/itumor/ideamill/issues/97), [#101](https://github.com/itumor/ideamill/issues/101), [#93](https://github.com/itumor/ideamill/issues/93), [#95](https://github.com/itumor/ideamill/issues/95), [#102](https://github.com/itumor/ideamill/issues/102) |

```mermaid
flowchart LR
  n82["#35;82 Make a requirement from every acceptance criterion"]
  n83["#35;83 Give confirmed statements lasting numbers and never lose one"]
  n85["#35;85 Store the requirements and approve them with the plan"]
  n89["#35;89 Turn criteria into requirements with scenarios"]
  n90["#35;90 Export requirements with several conditions and results"]
  n92["#35;92 Find requirements that are missing, double or left alone"]
  n95["#35;95 See and correct requirements in the page"]
  n93["#35;93 Write changed, removed and renamed requirements"]
  n84["#35;84 Give the plan what was read in the repo"]
  n86["#35;86 Read the code that an idea touches"]
  n87["#35;87 Settle needs, success, impact and alternatives in the interview"]
  n91["#35;91 Check technical assumptions against the repo"]
  n94["#35;94 Write a technical design as deep as the risk"]
  n96["#35;96 Score a specification with reasons"]
  n98["#35;98 Let an independent reviewer look for gaps"]
  n100["#35;100 Improve a specification until it is good enough"]
  n102["#35;102 Compare revisions of a specification"]
  n99["#35;99 Release only specifications that are ready"]
  n97["#35;97 Write issues that can be built alone"]
  n88["#35;88 Measure specifications with a fixed set of ideas"]
  n101["#35;101 Cover all kinds of ideas and plant defects"]
  n103["#35;103 Prove the way from an idea to a ready specification"]
  n32["#35;32 Give ready tickets to Proofmill"]
  n82 --> n85
  n85 --> n89
  n83 --> n89
  n85 --> n90
  n89 --> n92
  n92 --> n95
  n90 --> n93
  n89 --> n93
  n86 --> n93
  n84 --> n86
  n83 --> n87
  n90 --> n87
  n83 --> n91
  n86 --> n91
  n90 --> n91
  n86 --> n94
  n89 --> n94
  n90 --> n94
  n92 --> n96
  n94 --> n96
  n87 --> n96
  n91 --> n96
  n96 --> n98
  n98 --> n100
  n100 --> n102
  n96 --> n99
  n32 --> n99
  n92 --> n97
  n94 --> n97
  n91 --> n97
  n82 --> n88
  n88 --> n101
  n98 --> n101
  n100 --> n103
  n99 --> n103
  n97 --> n103
  n101 --> n103
  n93 --> n103
  n95 --> n103
  n102 --> n103
```

## Tests and measures

- **Each ticket** has criteria that name a condition and a result, and a test for each. All run without network, model or GitHub.
- **The two real exports** stay in the repo as test data, so that the 23 criteria that were left out can never get lost again.
- **The benchmark** has nine kinds of ideas and planted defects. Its measures are computed in Go.
- **A real model** is measured by hand: three runs before and three after, compared by their middle value. The first runs after [#88](https://github.com/itumor/ideamill/issues/88), so that there is a number from before.

| Target | Measured by |
|---|---|
| Every confirmed criterion is kept | benchmark, [#82](https://github.com/itumor/ideamill/issues/82) |
| Every requirement in scope has a ticket and a test | [#92](https://github.com/itumor/ideamill/issues/92) |
| No blocking question and no silent loss at the release | [#99](https://github.com/itumor/ideamill/issues/99) |
| The OpenSpec check passes | every export |
| At least 90 points for a release | [#96](https://github.com/itumor/ideamill/issues/96), [#99](https://github.com/itumor/ideamill/issues/99) |
| Better numbers than before | `ideamill bench --compare` |

## From the request to the tickets

| Part of the request | Requirements | Tickets |
|---|---|---|
| 1 Investigate | this page | none |
| 2 Proposal quality | R14, R15 | [#87](https://github.com/itumor/ideamill/issues/87) |
| 3 OpenSpec generation | R1, R2, R3, R6, R8, R9 | [#82](https://github.com/itumor/ideamill/issues/82), [#89](https://github.com/itumor/ideamill/issues/89), [#90](https://github.com/itumor/ideamill/issues/90), [#85](https://github.com/itumor/ideamill/issues/85), [#95](https://github.com/itumor/ideamill/issues/95), [#93](https://github.com/itumor/ideamill/issues/93) |
| 4 Technical design | R10, R11, R12, R13, R16, R17, R18 | [#84](https://github.com/itumor/ideamill/issues/84), [#86](https://github.com/itumor/ideamill/issues/86), [#91](https://github.com/itumor/ideamill/issues/91), [#94](https://github.com/itumor/ideamill/issues/94) |
| 5 Traceability | R4, R5, R7 | [#83](https://github.com/itumor/ideamill/issues/83), [#82](https://github.com/itumor/ideamill/issues/82), [#85](https://github.com/itumor/ideamill/issues/85), [#92](https://github.com/itumor/ideamill/issues/92) |
| 6 Score | R19, R20, R21, R25 | [#96](https://github.com/itumor/ideamill/issues/96), [#102](https://github.com/itumor/ideamill/issues/102) |
| 7 Review and improvement | R22, R23, R24 | [#98](https://github.com/itumor/ideamill/issues/98), [#100](https://github.com/itumor/ideamill/issues/100) |
| 8 Gate | R26, R27 | [#99](https://github.com/itumor/ideamill/issues/99) |
| 9 Tickets | R28 | [#97](https://github.com/itumor/ideamill/issues/97) |
| 10 Tests and evaluation | R29, R30, R31, R32, R33 | [#88](https://github.com/itumor/ideamill/issues/88), [#101](https://github.com/itumor/ideamill/issues/101), [#103](https://github.com/itumor/ideamill/issues/103) |

## Decided here, and open to change

- The score of a single ticket stays beside the new one.
- Without a repo the category repository does not count, and the others are scaled to 100.
- The gate has no switch to go around it. The threshold can be changed in the rubric.
- Code of private repos is read only after a permission for each repo.
- [#35](https://github.com/itumor/ideamill/issues/35) brings the files into the repo and stays as it is; it then also carries `traceability.md`.
- Existing tests are never changed, because Proofmill puts them back before it judges. So everything new hangs on new data, and plans without a specification behave as before. Only the gate asks for a specification from every plan.
- [roadmap.md](roadmap.md) stays as it is; this page holds the plan for M6.
