# Design

## Context

In the two plans that were exported on 2026-12-31, 2 of 25 acceptance criteria became requirements; the others stand in a list in design.md. A round of the interview can also drop a confirmed decision without anybody noticing.

The state of today with its places in the code and the architecture for all four changes are in `docs/specification-quality.md`.

## Goals / Non-Goals

**Goals:**

- Every acceptance criterion becomes a requirement (R1)
- Criteria with several conditions and results are normalized (R2)
- Nothing is invented while normalizing (R3)
- Identifiers are lasting (R4)
- Confirmed statements do not vanish (R5)
- One approval covers plan and requirements (R6)
- Gaps in the trace are found (R7)
- A person can correct requirements (R8)
- Existing requirements are changed and not doubled (R9)

**Non-Goals:**

- Storing requirements, showing them or writing them to files.
- Asking a model.
- Changing what `internal/openspec` writes.
- Showing the numbers in the page.
- Requirements.
- Writing the files from the stored requirements.
- Showing them in the page.
- Showing and correcting requirements in the page.
- Requirements that exist in the target repo already.
- Changed, removed and renamed requirements.
- New parts of `proposal.md` and `design.md`.
- Contradictions, which need a reviewer.
- A score.
- Moving finished changes to the archive of OpenSpec.
- Writing into the repo; that is a ticket of its own.
- Changing requirements by talking.

## Decisions

- **The requirements stand beside the plan, under its hash.** Why: old plans, their hashes and their files stay exactly the same, and one approval still covers both, because a changed specification takes it back. Not taken: fields inside the plan, which existing tests and stored plans rule out.
- **A criterion counts as kept only if a scenario names it word for word.** Why: Go can check that without a model; scope and open points work the same way already. Not taken: asking a model whether everything is there.
- **Go writes a plain scenario for what the model leaves out.** Why: nothing can get lost, and the score shows how many there are. Not taken: refusing the whole plan.
- **Numbers stand in comments and in traceability.md, not in names.** Why: OpenSpec finds requirements by their name, so names must stay the same in the lasting specification. Not taken: names such as "R1 Daily limit".

## Risks / Trade-offs

- a stricter interview can refuse answers that it accepted before. The refusal goes back to the model once, as with other rules.
- Tickets of high risk: [#83](https://github.com/itumor/ideamill/issues/83), [#89](https://github.com/itumor/ideamill/issues/89), [#93](https://github.com/itumor/ideamill/issues/93).

## Migration Plan

Each ticket works alone when it is merged, and old session files open without a step by hand.

The way back: A session without `specs` works as before. Taking a ticket back leaves the entry unread, and the export falls back to the criteria.
