# Proposal

## Why

The step that makes the plan gets only the brief. Facts, rules and file names that the interview saw do not reach it, and code is never read. Designs repeat the brief, and tickets ask what the repo answers.

Outcome: Proposals say what success is, and designs rest on code that was really read, as deep as the risk asks for.

## What Changes

- Give the plan what was read in the repo ([#84](https://github.com/itumor/ideamill/issues/84)): Tickets fit the repo that they are for, because the plan sees the same facts as the interview.
- Read the code that an idea touches ([#86](https://github.com/itumor/ideamill/issues/86)): Before the specification is written, Ideamill reads the few files that matter for the plan and can prove each statement about them.
- Settle needs, success, impact and alternatives in the interview ([#87](https://github.com/itumor/ideamill/issues/87)): A specification says who needs it and why, how success is measured, what it depends on and what was decided against.
- Check technical assumptions against the repo ([#91](https://github.com/itumor/ideamill/issues/91)): A plan says which of its technical assumptions the code confirms, which it refutes, and which nobody knows.
- Write a technical design as deep as the risk ([#94](https://github.com/itumor/ideamill/issues/94)): A plan has a technical design with reasons, alternatives and places in the code, short for small changes and complete for risky ones.

## Capabilities

### New Capabilities

- `repo-evidence`: Statements about a repo rest on files that were really read, within limits that protect secrets and private code.
- `proposal-content`: A proposal says who needs it, how success is measured, what it touches and what was decided against.
- `technical-design`: A technical design is as deep as the risk asks for, and gives a reason for each decision.

## Impact

- Users: people with an idea for a product that exists already.
- Code goes to the provider of the model. For a private repo this needs a permission first.
- At most 12 files and 120,000 bytes more for each plan, and up to four more model calls.
- Risk: evidence can be outdated when the repo moves on. Each one names its commit.
- No new dependencies.
