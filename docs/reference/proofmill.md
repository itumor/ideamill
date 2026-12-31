# Handing tickets to Proofmill

[Proofmill](https://github.com/itumor/proofmill) reads the open issues of a repo that have all labels of its route, by default only `factory`.

- **`factory`** starts the work. Set it last, after text, links and all other labels. The text must not change afterwards: to change
  a ticket, take the label away, change the text, and set it again.
- **`after:KEY`** lets a ticket wait until the ticket KEY is closed or its request is merged. Several such labels count together.
  Proofmill needs `features.after_labels: { on: true }`; without it such labels are ignored.
- **`proofmill-review`** replaces `factory` when the pull request is open. **`proofmill-done`** stands on a ticket that was merged and closed.
- A ticket that is closed without a merged request ends the wait of others too.

**KEY** for issue `N` of `owner/name` is `<slug>-N`:

1. `slug` is `owner/name` with every run of characters other than `A-Z a-z 0-9` replaced by one `-`, and `-` cut off at both ends.
2. When `slug` is longer than 40 characters, or differs from `owner-name`, or has more than one `-`, then it is instead: the last 32
   characters of `slug` with `-` cut off at both ends, then `-`, then the first 8 hex digits of the SHA-256 of `owner/name` in small letters.

| Repo | Issue | KEY |
|---|---|---|
| `itumor/ideamill` | 12 | `itumor-ideamill-12` |
| `acme/web_app` | 12 | `acme-web-app-6a0903ef-12` |

A good ticket for it changes one thing, names what must be true at the end, and names what does not belong to it. A plan of a person can stand
in the text; Ideamill does not write one, because the factory plans with the newest code in front of it.
