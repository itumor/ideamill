# Spec Delta

## Purpose

Nobody forgets. This capability is one part of the plan that was made with Ideamill.

## ADDED Requirements

### Requirement: Send the reminder

The system SHALL meet this criterion: When it is Monday at 8:00, one mail goes to the person whose turn it is.

#### Scenario: it is Monday at 8:00

- **WHEN** it is Monday at 8:00
- **THEN** one mail goes to the person whose turn it is

### Requirement: Send the reminder (2)

The system SHALL meet this criterion: No second mail goes out if the job runs again

#### Scenario: the job runs again

- **WHEN** the job runs again
- **THEN** No second mail goes out
