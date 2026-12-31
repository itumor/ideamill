# Spec Delta

## Purpose

Specifications of a product that exists already are changed at their place and not written a second time.

## ADDED Requirements

### Requirement: Existing requirements are changed and not doubled

Ideamill SHALL write a change of existing behavior as MODIFIED, REMOVED or RENAMED when the target repo has an OpenSpec specification for it.

<!-- R9 -->

#### Scenario: A changed requirement

- **GIVEN** the repo specifies a requirement with two scenarios
- **WHEN** the plan changes one of them
- **THEN** the export has the whole requirement below MODIFIED with both scenarios

#### Scenario: A target that does not exist

- **WHEN** a change names a requirement that the repo does not have
- **THEN** the export refuses it with the name of that requirement
