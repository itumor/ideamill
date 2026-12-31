# Proposal

## Why

Whether specifications become better is a matter of taste now, and a score from a model about its own work proves nothing.

Outcome: Better specifications are shown with numbers that anybody can repeat.

## What Changes

- Measure specifications with a fixed set of ideas ([#88](https://github.com/itumor/ideamill/issues/88)): One command says with numbers how good the specifications are, and whether a change made them better or worse.
- Cover all kinds of ideas and plant defects ([#101](https://github.com/itumor/ideamill/issues/101)): The benchmark has small, large, vague and contradicting ideas, and shows how many planted defects are found.
- Prove the way from an idea to a ready specification ([#103](https://github.com/itumor/ideamill/issues/103)): One test shows for every good case that nothing is lost and that the gate opens only when it should.

## Capabilities

### New Capabilities

- `specification-benchmark`: The quality of specifications is measured with a fixed set of ideas that anybody can run again.

## Impact

- Users: people who change Ideamill.
- A new command `ideamill bench`. It writes only the report that it is asked for.
- Risk: runs with a real model differ. Three runs are compared by their middle value, and tests use recorded answers.
- No new dependencies.
