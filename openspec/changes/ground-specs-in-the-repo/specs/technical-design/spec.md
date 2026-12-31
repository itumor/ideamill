# Spec Delta

## Purpose

A technical design is as deep as the risk asks for, and gives a reason for each decision.

## ADDED Requirements

### Requirement: The depth of the design fits the risk

Ideamill SHALL demand the design topics that belong to the size and the risk of the plan, and no others.

<!-- R16 -->

#### Scenario: A small change

- **GIVEN** a plan with two tickets of low risk
- **WHEN** the design is made
- **THEN** it has the topics of the depth small and no other is demanded

#### Scenario: A high risk

- **GIVEN** a plan with a ticket of high risk
- **WHEN** its design says nothing about the way back
- **THEN** the topic rollback is named as missing

### Requirement: Technical decisions name their reason

Ideamill SHALL give each technical decision a reason, at least one alternative that was not taken, and evidence when it rests on the repo.

<!-- R17 -->

#### Scenario: A decision without an alternative

- **WHEN** the design has a decision without an alternative
- **THEN** the answer is refused with the reason

### Requirement: Technical assumptions are checked against the repo

Ideamill SHALL mark each technical assumption as confirmed, refuted or unknown, and accept confirmed and refuted only with evidence.

<!-- R18 -->

#### Scenario: An assumption is refuted

- **WHEN** the code shows that an assumption is wrong
- **THEN** it is marked as refuted with its evidence
- **AND** the person gets a question about it
