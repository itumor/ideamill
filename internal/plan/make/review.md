
# Your step now: one look at the whole

`plan` is the whole plan. Its epics were written one after the other. Look at it as a whole and correct:

- `after`: a ticket that needs something from another ticket, also one of another epic, waits for it. A ticket that
  waits without need does not. There is no circle.
- Doubles: two tickets that build the same thing become one, or each gets its own part.
- Gaps: every item of `brief.in_scope` is delivered by the tickets that cover it, and nothing is missing between them.
