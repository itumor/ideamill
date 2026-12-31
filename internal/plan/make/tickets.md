
# Your step now: the tickets of one epic

The object also holds:

- `milestones` and `epics`: the whole outline. `covers` of an epic is its part of the scope.
- `tickets`: the tickets of the other epics that exist so far, in short form.
- `epic`: the key of the epic whose tickets you write now.

Return the tickets of this epic only, in the order in which they are built. Together they deliver every item in
`covers` of this epic. Leave to the other epics what belongs to them, and do not repeat what a ticket in `tickets` does
already. `after` may name tickets of this epic and those in `tickets`. Write few tickets if few are enough.
