# Spec Delta

## Purpose

Everything that a plan promises stands in the specification as a requirement that can be tested.

## ADDED Requirements

### Requirement: Every acceptance criterion becomes a requirement

Ideamill SHALL export every acceptance criterion of a plan as a part of a requirement, word for word or in a normalized form that names its source.

<!-- R1 -->

#### Scenario: A criterion without a condition

- **GIVEN** a ticket with the criterion "Each entry shows its start date"
- **WHEN** the specification of the plan is exported
- **THEN** a requirement of that epic has a scenario that carries this criterion

#### Scenario: A very long criterion

- **GIVEN** a criterion of 700 characters
- **WHEN** the specification of the plan is exported
- **THEN** its whole text stands in a scenario
- **AND** no requirement text is longer than 500 characters

### Requirement: Criteria with several conditions and results are normalized

Ideamill SHALL turn a criterion with several conditions or results into scenarios with one step for each condition and each result.

<!-- R2 -->

#### Scenario: Two conditions and two results

- **WHEN** a criterion names two conditions and two results
- **THEN** its scenario has a step for each of the four

### Requirement: Nothing is invented while normalizing

Ideamill SHALL refuse a normalized requirement that names no criterion of the plan as its source.

<!-- R3 -->

#### Scenario: A requirement without a source

- **WHEN** the model answers with a requirement that names no criterion
- **THEN** the answer is refused with the reason

### Requirement: One approval covers plan and requirements

Ideamill SHALL treat an approval as void when the requirements change after it.

<!-- R6 -->

#### Scenario: A requirement changes after the approval

- **GIVEN** an approved plan
- **WHEN** the text of a requirement changes
- **THEN** the plan needs a new approval

#### Scenario: An old plan without requirements

- **GIVEN** a plan that was approved before requirements existed
- **WHEN** its session is opened
- **THEN** it is still approved

### Requirement: A person can correct requirements

The page SHALL show each requirement with its scenarios and its source and let a person correct them.

<!-- R8 -->

#### Scenario: A person corrects a scenario

- **WHEN** a person changes a step of a scenario and saves
- **THEN** the exported files have the new step
- **AND** making requirements again keeps it
