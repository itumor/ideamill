# OpenSpec files

Format of [OpenSpec](https://github.com/Fission-AI/OpenSpec) 2.5.0, MIT. `openspec validate <id> --strict --json --no-interactive` checks it,
when the program is installed (Node 22.20 or newer). It prints one JSON document and ends with 1 on failure.

```text
openspec/changes/<id>/proposal.md
openspec/changes/<id>/design.md
openspec/changes/<id>/tasks.md
openspec/changes/<id>/specs/<capability>/spec.md
```

`<id>` and `<capability>` are small letters, digits and hyphens.
The program ignores further files in the folder of the change. Ideamill writes `traceability.md` there if the plan has a specification.

**proposal.md:** `# Proposal`, `## Why`, `## What Changes`, `## Capabilities` with `### New Capabilities` as a list of
``- `<capability>`: description``, `## Impact`.
**design.md:** `# Design`, `## Context`, `## Goals / Non-Goals`, `## Decisions`, `## Risks / Trade-offs`,
and if there is something to say `## Migration Plan` and `## Open Questions`, in this order. Headings of the third level can stand below each.
**tasks.md:** `# Tasks`, groups `## 1. Name`, items `- [ ] 1.1 Text`.

**spec.md of a new capability:**

```markdown
# Spec Delta

## Purpose
At least 50 characters that say what this capability is for.

## ADDED Requirements

### Requirement: Daily limit
The system SHALL refuse a new job when the limit of the day is reached.

#### Scenario: Limit reached
- **WHEN** the cost of today equals the limit
- **THEN** no new job starts
```

What is true today stands in `openspec/specs/<capability>/spec.md`, with `## Purpose` and `## Requirements`. The `spec.md` of a change for
such a capability has no `## Purpose`, and one or more of four parts:

- **ADDED**: a new requirement. Its name does not exist yet.
- **MODIFIED**: an existing requirement with its exact name. It is written as a whole, with every scenario that stays, because it replaces the old
  one: a scenario that is not there is gone.
- **REMOVED**: only the name, with `**Reason**` and `**Migration**`.
- **RENAMED**: the old name behind FROM and the new one behind TO. If the text or a scenario changes too, the requirement also stands below
  MODIFIED, with its new name.

```markdown
# Spec Delta

## ADDED Requirements

### Requirement: Weekly limit
The system SHALL refuse a new job when the limit of the week is reached.

#### Scenario: Week is used up
- **WHEN** the cost of this week equals the limit
- **THEN** no new job starts

## MODIFIED Requirements

### Requirement: Limit of the day
The system SHALL refuse a new job when the limit of the day is reached, and name the limit.

#### Scenario: Limit reached
- **WHEN** the cost of today equals the limit
- **THEN** no new job starts
- **AND** the page names the limit

#### Scenario: New day
- **WHEN** a day begins
- **THEN** the cost of today is 0

## REMOVED Requirements

### Requirement: List of old jobs

**Reason**: Nobody opens the list.

**Migration**: Search for the job by its name.

## RENAMED Requirements

- FROM: `### Requirement: Daily limit`
- TO: `### Requirement: Limit of the day`
```

Apart from the new name of a renamed requirement below MODIFIED, a name stands in one part only. `proposal.md` lists the capability below
`### Modified Capabilities`, which stands behind `### New Capabilities`:

```markdown
## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `jobs`: adds "Weekly limit", renames and changes "Daily limit" to "Limit of the day", removes "List of old jobs"
```

A requirement can have several scenarios. The steps of a scenario are `GIVEN` (what is there before, not needed), `WHEN` and `THEN`,
in this order; each further step of the same kind is `AND`. Comments such as `<!-- R1 -->` below the text of a requirement are allowed.
The program finds a requirement by its name, so a number never stands in the name.

```markdown
### Requirement: Daily limit
The system SHALL refuse a new job when the limit of the day is reached.

<!-- R1 -->

#### Scenario: Limit reached
- **GIVEN** a limit for the day
- **AND** a job that waits
- **WHEN** the cost of today equals the limit
- **THEN** no new job starts
- **AND** the page names the limit
```

Errors: a change without any requirement, a requirement without a scenario, an empty requirement, two requirements with the same name.
Also a changed capability or requirement that does not exist, an added name that exists, and a name in two parts. Ideamill checks these itself, and that
`proposal.md` gives the reason for each scenario that a MODIFIED requirement loses. It also refuses a requirement for a capability whose
`openspec/specs/<capability>/spec.md` exists but could not be read.
With `--strict` also: a requirement without SHALL or MUST, one with more than 500 characters, a scenario without WHEN and THEN.
