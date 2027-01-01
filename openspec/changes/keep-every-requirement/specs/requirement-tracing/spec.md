# Spec Delta

## Purpose

Each statement of the person can be followed to a requirement, a ticket, a test and an issue, and back.

## ADDED Requirements

### Requirement: Identifiers are lasting

Ideamill SHALL give each statement of the brief, each requirement and each scenario an identifier that is never given to anything else in the same session.

<!-- R4 -->

#### Scenario: A requirement is removed

- **GIVEN** the newest requirement R7 is removed
- **WHEN** a new requirement is added
- **THEN** it gets the identifier R8

#### Scenario: A statement is reworded

- **WHEN** the person rewords a decision
- **THEN** the decision keeps its identifier

### Requirement: Confirmed statements do not vanish

Ideamill SHALL refuse an interview round that drops or changes a confirmed statement without words of the person that ask for it.

<!-- R5 -->

#### Scenario: The model forgets a decision

- **GIVEN** a brief with a confirmed decision
- **WHEN** the next answer of the model leaves it out without a quote
- **THEN** the answer is refused
- **AND** the stored brief stays as it was

### Requirement: Gaps in the trace are found

Ideamill SHALL name each statement, requirement, criterion, ticket and issue whose link in the trace is missing, doubled or points to nothing.

<!-- R7 -->

#### Scenario: A confirmed scope item without a requirement

- **WHEN** no requirement names a confirmed scope item as its source
- **THEN** the trace names the item as not specified

#### Scenario: A requirement without a ticket

- **WHEN** no ticket builds a requirement
- **THEN** the trace names the requirement as not implemented
