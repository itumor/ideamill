# Spec Delta

## Purpose

A person sees how good a specification is, why it lost points and whether a revision became better.

## ADDED Requirements

### Requirement: The score is computed from findings

Ideamill SHALL compute the score in Go from findings and a rubric, and never take a number from a model.

<!-- R19 -->

#### Scenario: The model praises

- **WHEN** an answer of the model contains a score
- **THEN** the score does not change

#### Scenario: No repo

- **GIVEN** an idea for a product without a repo
- **WHEN** the score is computed
- **THEN** the category repository does not count
- **AND** the others are scaled to 100

### Requirement: Every lost point is explained

Ideamill SHALL give for each lost point its category, its severity, the place, the evidence and what to write instead.

<!-- R20 -->

#### Scenario: A score below 100

- **WHEN** a specification scores 87
- **THEN** the points of its findings add up to 13

### Requirement: The rubric can be changed

Ideamill SHALL take categories, points, deductions and the threshold from a rubric file, and refuse one whose points do not add up to 100.

<!-- R21 -->

#### Scenario: A rubric with 95 points

- **WHEN** Ideamill starts with a rubric of 95 points
- **THEN** it does not start and names the sum

### Requirement: Revisions can be compared

The page SHALL show for each revision the score, the points of each category and what was gained, lost or repaired since the one before.

<!-- R25 -->

#### Scenario: A second revision

- **WHEN** a specification was improved once
- **THEN** the page shows both scores and the findings that are gone
