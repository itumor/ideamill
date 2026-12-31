
# Your step now: milestones and epics

Return the long plan without tickets.

- `summary`: two or three sentences about what is built and in which order.
- `milestones`: the steps of the long plan, in order. After each one, the user has something that is worth using.
  `goal` says what that is. Each milestone has at least one epic.
- `epics`: groups of tickets that reach one goal together, in the order in which they are built. `milestone` is the
  key of its milestone. `covers` holds the items of `brief.in_scope` that this epic delivers, copied word for word.
  Every item belongs to an epic, and every epic has at least one item.
- A `key` has small letters, digits and hyphens and is used only once, for a milestone or for an epic.

Keep the plan as small as the idea. A small idea that a few tickets can deliver gets exactly one milestone and one
epic. Never invent a later milestone to make the plan look longer. There are never more epics than items in the scope.
