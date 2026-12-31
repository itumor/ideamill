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
With `--strict` also: a requirement without SHALL or MUST, one with more than 500 characters, a scenario without WHEN and THEN.
