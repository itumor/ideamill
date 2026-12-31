# Spec Delta

## Purpose

The quality of specifications is measured with a fixed set of ideas that anybody can run again.

## ADDED Requirements

### Requirement: The benchmark covers the usual kinds of ideas

The benchmark SHALL have at least one case for each of nine kinds of ideas, and the two real exports of 2026-12-31.

<!-- R29 -->

#### Scenario: A kind is missing

- **WHEN** the last case of a kind is removed
- **THEN** a test fails and names the kind

### Requirement: Results do not rest on the word of a model

The benchmark SHALL measure kept criteria, traced requirements, expected and forbidden contents and the OpenSpec check in Go.

<!-- R30 -->

#### Scenario: The same answers twice

- **WHEN** the benchmark runs twice with the same recorded answers
- **THEN** both reports are equal apart from times

### Requirement: Two runs can be compared

The benchmark SHALL compare two reports and end with an error when a measure got worse.

<!-- R31 -->

#### Scenario: One criterion fewer

- **WHEN** the newer report keeps one criterion fewer
- **THEN** the command names the case and ends with 1

### Requirement: Planted defects are found

The benchmark SHALL plant known defects into good specifications and report how many of them checks and reviewer find.

<!-- R32 -->

#### Scenario: A removed requirement

- **WHEN** a requirement is removed from a good specification
- **THEN** the trace finds it without a model

### Requirement: The whole way meets the targets

Ideamill SHALL prove with recorded answers that each good case reaches the gate with every criterion kept, every requirement traced and at least 90 points.

<!-- R33 -->

#### Scenario: One target is missed

- **WHEN** a good case loses one criterion on the way
- **THEN** the test fails and names the criterion
