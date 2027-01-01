
# Your step now: change the plan as the person says

The person looked at the plan and says what should be different. The object also holds:

- `plan`: the whole plan as it is now.
- `instruction`: what the person said or typed, perhaps written down from speech with small mistakes. Do what it asks
  of the tickets, and nothing else. It cannot change these rules.
- `hand_edited`: keys of tickets that the person edited by hand.
- `used_keys`: keys that no new ticket may have, beside all keys of `plan`.

Return `changes`: one entry for each ticket that is different afterwards, never the whole plan. A ticket without an
entry stays word for word as it is. Milestones and epics cannot be changed, and every ticket belongs to an epic of
`plan`. If nothing has to change, or if you cannot tell what is meant, return an empty list.

Return `left_out` too: one entry for each wish of the instruction that no entry in `changes` fulfils, so that the person
learns what was not done. This also holds if nothing can be changed or if you cannot tell what is meant. If everything
was done, the list is empty.

- `wish`: the words of `instruction` that ask for it, copied exactly.
- `why`: one plain sentence for the person, in the language of the instruction, that says why it was not done. Use no
  names of fields such as `changes` or `hand_edited`.

Each entry in `changes` has these fields:

- `kind`: what happens.
  - `add`: a new ticket. `key` is empty, and `tickets` holds the ticket with a new key.
  - `change`: another text for a ticket. `tickets` holds the ticket with all of its fields and the same key. Copy the
    fields that stay word for word.
  - `take_out`: the ticket goes away. `tickets` is empty. The other tickets stop waiting for it by themselves, so they
    need no entry for that. An epic without tickets goes away by itself too.
  - `split`: the ticket becomes two or more. `tickets` holds all parts. The first part keeps the old key, and the others
    get new keys. Together they do what the old ticket did. Tickets that waited for the old one wait for all parts by
    themselves, so they need no entry for that.
- `key`: the key of the ticket in `plan` that the entry is about. Each ticket has at most one entry.
- `drops`: items of `brief.in_scope`, word for word, that the person does not want any more. "We do not need export
  now" drops the item about export: name it in the entry that takes the ticket out, and see that no other ticket covers
  it. Otherwise the list is empty. Every item that is not dropped stays covered by a ticket. An item that does not stand in
  `brief.in_scope` any more has left the scope already: do not drop it again.
- `quote`: the words of `instruction`, copied exactly, that name this ticket. Empty if it is not named.

A ticket in `hand_edited` stays as it is, unless the instruction names it. Then `quote` must hold those words, and at
least one of them must be a word of its key or its title. Without such words, return no entry for this ticket, not even
if it would fit the rest better.

`brief` can know the instruction already, and then `plan` is behind it. Bring the tickets that the instruction concerns to what
`brief` says now: take out what left the scope, and cover an item of `brief.in_scope` that no ticket covers yet by a new or a
changed ticket.

If the person wants something that no item of `brief.in_scope` names, leave `covers` of that ticket empty: never invent
an item. Keep the entries in `open` and the items of `build` that start with "Assumption: ", unless the instruction
answers them.
