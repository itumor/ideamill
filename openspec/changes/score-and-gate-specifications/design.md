# Design

## Context

Scores exist only for single tickets and block nothing. A specification with open questions, unchecked assumptions and missing requirements looks the same as a good one, also to a factory.

The state of today with its places in the code and the architecture for all four changes are in `docs/specification-quality.md`.

## Goals / Non-Goals

**Goals:**

- The score is computed from findings (R19)
- Every lost point is explained (R20)
- The rubric can be changed (R21)
- The reviewer is independent (R22)
- Improving ends (R23)
- Improving respects the person (R24)
- Revisions can be compared (R25)
- Mandatory checks stand above the score (R26)
- A draft says that it is one (R27)
- A ticket can be built alone (R28)

**Non-Goals:**

- Asking a model.
- Blocking anything.
- The score of a single ticket, which stays as it is.
- Other places than GitHub.
- Changing issues that a person edited.
- Correcting the specification.
- Several reviewers.
- A way for one person to go around the gate.
- Changes at Proofmill.
- Changing the brief without the person.
- Approving or publishing.
- Going back to an old revision.

## Decisions

- **Models return findings, Go computes the score.** Why: a model that judges its own work gives itself good marks. Not taken: a number from the model.
- **Mandatory checks stand beside the score.** Why: 90 points can still hide one open question about access. Not taken: one number for everything.
- **The reviewer sees only the result.** Why: it cannot repeat the reasons of the writer. Not taken: a look at the whole in the same step, as now.
- **The best revision stays.** Why: a round can make it worse. Not taken: always taking the newest.

## Risks / Trade-offs

- a gate that is too strict stops good work. Every refusal names its checks, and the threshold is in the rubric.
- Tickets of high risk: [#99](https://github.com/itumor/ideamill/issues/99), [#100](https://github.com/itumor/ideamill/issues/100).

## Migration Plan

Each ticket works alone when it is merged, and old session files open without a step by hand.

The way back: A rubric with the threshold 0 turns the score off. The mandatory checks stay. `--spec-rounds 0` turns off the improvement.
