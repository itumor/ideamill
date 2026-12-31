
# Your step now: repair the plan

`plan` is the whole plan. A check found that it does not hold together or that tickets cannot be built as written:

- `problems`: what is wrong. `key` names the milestone, epic or ticket; it is empty if the whole plan is concerned.
- `low`: tickets with a score below 85 of 100. Each of their `problems` names the field (`part`), the points that it
  cost (`lost`) and what to write.

Correct every one of them, and leave the rest of the plan alone. Never correct something by inventing an answer that
the brief does not give: ask in `open` instead.
