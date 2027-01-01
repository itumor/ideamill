# Proposal

## Why

Scores exist only for single tickets and block nothing. A specification with open questions, unchecked assumptions and missing requirements looks the same as a good one, also to a factory.

Outcome: A specification gets a score that no model can talk up, improves by itself within limits, and reaches a factory only when nothing important is open.

## What Changes

- Score a specification with reasons ([#96](https://github.com/itumor/ideamill/issues/96)): A specification gets a score from 0 to 100 in eight categories, and every lost point says why and what to write instead.
- Write issues that can be built alone ([#97](https://github.com/itumor/ideamill/issues/97)): Somebody who sees only the issue knows what to build, why, where in the repo, and when it is finished.
- Let an independent reviewer look for gaps ([#98](https://github.com/itumor/ideamill/issues/98)): A second look, that does not know how the specification was made, finds what is missing or contradicts itself, and proves each finding.
- Release only specifications that are ready ([#99](https://github.com/itumor/ideamill/issues/99)): A factory gets tickets only from a specification that is good enough and has nothing important open. A draft can still be downloaded and says that it is one.
- Improve a specification until it is good enough ([#100](https://github.com/itumor/ideamill/issues/100)): Ideamill repairs what the review found by itself, stops in time, and asks the person only what nobody else can know.
- Compare revisions of a specification ([#102](https://github.com/itumor/ideamill/issues/102)): A person sees whether a revision became better, in which category, and what was repaired.

## Capabilities

### New Capabilities

- `quality-score`: A person sees how good a specification is, why it lost points and whether a revision became better.
- `specification-review`: Gaps and contradictions are found by a second look and repaired within limits, without inventing decisions.
- `factory-gate`: Only specifications in which nothing important is open reach a factory; a draft says that it is one.
- `ticket-content`: Somebody who sees only the issue can build it and knows when it is finished.

## Impact

- Users: people who release tickets to a factory.
- The release gets a check before it. Publishing without the factory label stays possible.
- Up to three rounds of review and improvement for each plan; the number can be changed.
- Risk: a gate that is too strict stops good work. Every refusal names its checks, and the threshold is in the rubric.
- No new dependencies.
