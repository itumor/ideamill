# Spec Delta

## Purpose

A proposal says who needs it, how success is measured, what it touches and what was decided against.

## ADDED Requirements

### Requirement: A proposal is complete

Ideamill SHALL ask for users and their needs, success criteria, dependencies, impact and rejected alternatives before the specification is written, and name each part that is still missing, unless the person said that there is none.

<!-- R14 -->

#### Scenario: No success criterion

- **WHEN** a session has no success criterion
- **THEN** the page names it as missing
- **AND** its specification does not pass the gate

### Requirement: Success criteria can be measured

Ideamill SHALL refuse a success criterion that names neither a number nor something that a person can observe.

<!-- R15 -->

#### Scenario: A vague success criterion

- **WHEN** a success criterion says only that it is better
- **THEN** the answer is refused with the reason
