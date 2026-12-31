
# How to answer

Return only what changes, not the whole plan. Milestones and epics stay as they are.

- `tickets`: every ticket that is new or changed, each with all of its fields. It takes the place of every ticket with
  the same key.
- `remove`: the keys of the tickets that go away. Correct `after` of the tickets that waited for them.

To give a ticket another key, name the old key in `remove` and return the ticket with its new key. If two tickets have
the same key, name that key in `remove` and return both with two new keys. Every epic keeps at least one ticket. Keep
the entries in `open` and the items that start with "Assumption: ". If nothing has to change, return two empty lists.
