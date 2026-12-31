# Proposal

## Why

In the two plans that were exported on 2026-12-31, 2 of 25 acceptance criteria became requirements; the others stand in a list in design.md. A round of the interview can also drop a confirmed decision without anybody noticing.

Outcome: Nothing that a person confirmed is lost on the way from the talk to the specification, and every requirement knows where it comes from and who builds it.

## What Changes

- Keep every acceptance criterion in the specification ([#82](https://github.com/itumor/ideamill/issues/82)): Every acceptance criterion of a plan stands as a requirement in the OpenSpec files, also when it names no condition.
- Give confirmed statements lasting numbers and never lose one ([#83](https://github.com/itumor/ideamill/issues/83)): What a person said and confirmed keeps its number through every round, and no round of the interview can drop it silently.
- Store requirements and scenarios in the plan ([#85](https://github.com/itumor/ideamill/issues/85)): A plan can hold requirements with scenarios, and Go says what is wrong with them.
- Turn criteria into requirements with scenarios ([#89](https://github.com/itumor/ideamill/issues/89)): After a plan is made, a model words its criteria as requirements with scenarios, and Go makes sure that nothing is lost or invented.
- Export requirements with several conditions and results ([#90](https://github.com/itumor/ideamill/issues/90)): The OpenSpec files show the stored requirements with all their scenarios, steps and numbers.
- Find requirements that are missing, double or left alone ([#92](https://github.com/itumor/ideamill/issues/92)): One look shows for each statement of the person which requirement, ticket, test and issue belongs to it, and what is missing.
- Write changed, removed and renamed requirements ([#93](https://github.com/itumor/ideamill/issues/93)): A plan for a repo with OpenSpec specifications changes the existing requirements and does not add them a second time.
- See and correct requirements in the page ([#95](https://github.com/itumor/ideamill/issues/95)): A person sees each requirement with its scenarios and its source, and can correct it before the approval.

## Capabilities

### New Capabilities

- `requirement-preservation`: Everything that a plan promises stands in the specification as a requirement that can be tested.
- `requirement-tracing`: Each statement of the person can be followed to a requirement, a ticket, a test and an issue, and back.
- `specification-changes`: Specifications of a product that exists already are changed at their place and not written a second time.

## Impact

- Users: people who talk to Ideamill, and factories that build from its specifications.
- The plan gets a new optional part, so old plans keep their hash and their approval.
- More model calls for each plan: one for each epic.
- Risk: a stricter interview can refuse answers that it accepted before. The refusal goes back to the model once, as with other rules.
- No new dependencies.
