# Design

## Context

Plants in the office dry out, because nobody knows whose turn it is.

- Constraint: It runs on the server of the office
- Assumption: The office has a mail server. Why: Ana mentioned one
- Term: Turn: the week in which a person waters

## Goals / Non-Goals

**Goals:**

- One reminder each Monday
- A list of the plants

**Non-Goals:**

- An app for phones
- Not in `send`: Messages in a chat

## Decisions

- Reminders go out by mail. Why: Said by Ana: everybody reads mail

## Risks / Trade-offs

- Mails can land in the spam folder
- Open point: Who pays for the plants?
- Open question of `send`: Who pays for the plants?

These acceptance criteria are not requirements in the specification, because they do not state one condition and one result, or are too long:

- `send`: The mail is friendly
- `store`: The list shows &lt;b> as text
- `help`: The page has at most 300 words
- `help`: It names a contact

These epics have no spec.md, because none of their criteria is a requirement:

- `docs`: Help
