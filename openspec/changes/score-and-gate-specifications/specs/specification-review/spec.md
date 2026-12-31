# Spec Delta

## Purpose

Gaps and contradictions are found by a second look and repaired within limits, without inventing decisions.

## ADDED Requirements

### Requirement: The reviewer is independent

Ideamill SHALL review a specification in a model call of its own that sees the statements of the person, the evidence and the finished files, and nothing of how they were made.

<!-- R22 -->

#### Scenario: A finding without a proof

- **WHEN** a finding quotes words that stand nowhere
- **THEN** the finding is dropped
- **AND** it costs no points

### Requirement: Improving ends

Ideamill SHALL stop improving when the gate is passed, when the limit of rounds is reached or when a round brings no better result, and keep the best revision.

<!-- R23 -->

#### Scenario: A round makes it worse

- **GIVEN** a revision with 88 points
- **WHEN** the next one has 84 points
- **THEN** the revision with 88 points is kept

### Requirement: Improving respects the person

Ideamill SHALL keep confirmed decisions and corrected texts unchanged while improving, and ask the person only what the brief, the repo and the evidence do not answer.

<!-- R24 -->

#### Scenario: A missing decision about access

- **WHEN** a finding needs a decision about access rights
- **THEN** the person gets one question
- **AND** the specification contains no invented answer
