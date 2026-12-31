
# What the repo has already

The object also has `existing`: requirements of the product as it is today, each with its `spec`, its `name`, its `text`
and its `scenarios`. A scenario has a `text` instead of steps if its steps have another form. For each criterion look first
whether an existing requirement describes the same behavior. If one does, change that one and do not write a second one.

`change` says what happens:

- `added`: the behavior is new. Its name is none of the names in `existing`. `spec` is the one of the existing capability to
  which it belongs, or empty if it belongs to none. `was`, `reason` and `migration` are empty.
- `modified`: an existing requirement behaves differently from now on. Copy its `spec` and its `name` exactly, character by
  character.
- `removed`: the behavior goes away and nothing of the requirement stays. Copy `spec` and `name` exactly. `reason` says why,
  `migration` says what people do instead. Its `scenarios` only show how somebody sees that it is gone; do not repeat the
  old ones.
- `renamed`: the requirement gets another name. `was` is the old name, copied exactly, and `name` is the new one, which no
  other requirement has. It can also get another text and other scenarios.

For `modified` and `renamed`:

- Return the whole requirement: every scenario that stays, changes or is new.
- A scenario that stays as it is has its old name, copied exactly, and empty lists in `given`, `when` and `then`. Its steps
  are copied for you. `of` is empty, unless one of `criteria` says just what it says. If it has a `text` instead of steps,
  write its steps yourself, with the same meaning.
- A scenario that changes keeps its name and has all its steps. A scenario without a word about it in `criteria` stays as it is.
- Leave out a scenario only if a criterion makes it wrong. Then `reason` has its name, copied exactly and not as part of
  another word, and says why it goes away. Otherwise `reason` is empty.
- An empty `text` means that the old text stays, with its paragraphs and lists. The new one follows the rules above. If
  the old text of a `modified` requirement has more than 500 characters, write a shorter one with the same meaning,
  because OpenSpec refuses a longer one.
- At least one scenario carries a criterion. If the requirement only gets a new name, this is a scenario that stays.

Each existing requirement changes at most once in your answer. One that is changed by an entry of `requirements`
already is not in `existing`.
