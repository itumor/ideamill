# Spec Delta

## Purpose

A proposal says who needs it, how success is measured, what it touches and what was decided against.

## ADDED Requirements

### Requirement: A proposal is complete

Ideamill SHALL ask for users and their needs, success criteria, dependencies, impact and rejected alternatives before a brief is ready, unless the person said that there are none.

<!-- R14 -->

#### Scenario: No success criterion

- **WHEN** a brief without a success criterion is called ready
- **THEN** the answer is refused with the reason

### Requirement: Success criteria can be measured

Ideamill SHALL refuse a success criterion that names neither a number nor something that a person can observe.

<!-- R15 -->

#### Scenario: A vague success criterion

- **WHEN** a success criterion says only that it is better
- **THEN** the answer is refused with the reason
