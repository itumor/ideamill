# Spec Delta

## Purpose

Only specifications in which nothing important is open reach a factory; a draft says that it is one.

## ADDED Requirements

### Requirement: Mandatory checks stand above the score

Ideamill SHALL refuse to release a ticket to a factory while a mandatory check fails, whatever the score is.

<!-- R26 -->

#### Scenario: A high score with an open question

- **GIVEN** a specification with 97 points and one blocking question
- **WHEN** a person releases its tickets
- **THEN** no issue gets the label factory
- **AND** the answer names the question

#### Scenario: Everything holds

- **GIVEN** a specification with 90 points and no failed check
- **WHEN** a person releases its ticket
- **THEN** the ticket is released as before

### Requirement: A draft says that it is one

Ideamill SHALL allow the export of a specification that is not ready, and name in it that it is a draft and what is missing.

<!-- R27 -->

#### Scenario: Download of a draft

- **WHEN** a person downloads a specification with a failed check
- **THEN** the proposal starts with a warning that names this check
