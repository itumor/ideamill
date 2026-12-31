# Spec Delta

## Purpose

Statements about a repo rest on files that were really read, within limits that protect secrets and private code.

## ADDED Requirements

### Requirement: The plan knows what was read in the repo

Ideamill SHALL give the facts, the file names and the rules of the target repo to every step that makes or changes a plan.

<!-- R10 -->

#### Scenario: A repo was read

- **GIVEN** a session whose repo was read
- **WHEN** the plan is made
- **THEN** the request to the model has the facts, the file names and the rules of the repo

### Requirement: Relevant code is read within limits

Ideamill SHALL read at most 12 code files and 120,000 bytes for one plan, all from the same commit.

<!-- R11 -->

#### Scenario: More files are wanted

- **WHEN** the model asks for 20 files
- **THEN** 12 are read
- **AND** the page names those that were left out

#### Scenario: A file that can hold secrets

- **WHEN** the model asks for the file .env
- **THEN** it is not requested from GitHub

### Requirement: Evidence is checked word for word

Ideamill SHALL accept a statement about the code only with a quote that stands word for word in a file that was read.

<!-- R12 -->

#### Scenario: An invented quote

- **WHEN** the quote of an evidence is not in the file it names
- **THEN** the answer is refused with the reason

### Requirement: Private code needs a yes

Ideamill SHALL read code of a private repo only after the person allowed it for that repo.

<!-- R13 -->

#### Scenario: No permission yet

- **GIVEN** a private repo
- **WHEN** the code is to be read without the permission
- **THEN** no code file is requested
- **AND** the answer says that no code was read
