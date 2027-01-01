# Design

## Context

Whether specifications become better is a matter of taste now, and a score from a model about its own work proves nothing.

The state of today with its places in the code and the architecture for all four changes are in `docs/specification-quality.md`.

## Goals / Non-Goals

**Goals:**

- The benchmark covers the usual kinds of ideas (R29)
- Results do not rest on the word of a model (R30)
- Two runs can be compared (R31)
- Planted defects are found (R32)
- The whole way meets the targets (R33)

**Non-Goals:**

- Cases of all kinds.
- Running a real model in CI.
- Training or changing models.
- Texts from real customers.
- Numbers of a real model as a condition for a merge.

## Decisions

- **Expected contents are groups of words.** Why: anybody can read them, and Go can check them. Not taken: a model as the judge.
- **Defects are planted by Go.** Why: it is known what must be found. Not taken: counting how many findings a reviewer has.
- **Real models run only by hand.** Why: tests need no network and cost nothing. Not taken: a model in every build.

## Risks / Trade-offs

- runs with a real model differ. Three runs are compared by their middle value, and tests use recorded answers.
- Tickets of high risk: none.

## Migration Plan

Each ticket works alone when it is merged, and old session files open without a step by hand.

The way back: The benchmark is a package and a command of its own. Taking it away changes nothing else.
