# Spec Delta

## Purpose

Somebody who sees only the issue can build it and knows when it is finished.

## ADDED Requirements

### Requirement: A ticket can be built alone

Ideamill SHALL write into each issue its requirements with their identifiers, the context from the repo, guidance, open questions, its own assumptions, security considerations where they apply, and a definition of done.

<!-- R28 -->

#### Scenario: Only its own assumptions

- **GIVEN** two tickets that rest on different assumptions
- **WHEN** both are published
- **THEN** each issue names only its own
