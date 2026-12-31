# Design

## Context

The step that makes the plan gets only the brief. Facts, rules and file names that the interview saw do not reach it, and code is never read. Designs repeat the brief, and tickets ask what the repo answers.

The state of today with its places in the code and the architecture for all four changes are in `docs/specification-quality.md`.

## Goals / Non-Goals

**Goals:**

- The plan knows what was read in the repo (R10)
- Relevant code is read within limits (R11)
- Evidence is checked word for word (R12)
- Private code needs a yes (R13)
- A proposal is complete (R14)
- Success criteria can be measured (R15)
- The depth of the design fits the risk (R16)
- Technical decisions name their reason (R17)
- Technical assumptions are checked against the repo (R18)

**Non-Goals:**

- Reading code.
- New fields in tickets.
- Searching code by words.
- Running code of the repo.
- Copying a repo to the disk.
- Estimating money or time.
- New questions about technical details.
- Checking statements about the market or about people.
- Diagrams as pictures.
- Writing code.

## Decisions

- **The model names files from the list, and Go reads them.** Why: the limits and the rules against secrets stay in Go. Not taken: a copy of the repo on the disk with a search, which reads more than needed and stores foreign code.
- **Evidence is a quote that Go finds in the file.** Why: an invented place in the code is refused without a second model. Not taken: trusting file and line from the answer.
- **Go chooses the depth of the design from size and risk.** Why: small changes stay small, and nobody can talk a risky one down. Not taken: always all twelve topics.
- **Private code needs a permission for each repo.** Why: code is more than a README, and the page has to say who gets it. Not taken: reading everything that the token can see.

## Risks / Trade-offs

- evidence can be outdated when the repo moves on. Each one names its commit.
- Tickets of high risk: [#86](https://github.com/itumor/ideamill/issues/86), [#94](https://github.com/itumor/ideamill/issues/94).

## Migration Plan

Each ticket works alone when it is merged, and old session files open without a step by hand.

The way back: Without evidence a plan is made as today, so a failed or refused reading stops nothing. Older versions ignore the stored evidence and design.
