# Benchmark

`ideamill bench` makes a specification from each of a fixed set of ideas and measures it. All measures are computed in Go: no model
judges the work of a model.

## Run it

```sh
ideamill bench --llm fake --out old.json        # recorded answers, no network
ideamill bench --llm claude --out new.json      # a real model
ideamill bench --llm fake --case open-ideas     # only one case
ideamill bench --compare old.json new.json      # each measure that changed
```

- `--llm`, `--llm-url` and `--model` and their environment variables are those of `serve`, also the default `claude`. See
  [Settings](architecture.md#settings). A real model gets the text of the cases and can cost money.
- With `--llm fake` each case uses the answers in its own file, and `--model` is not used.
- The table goes to the output, with `-` for unknown. Below it stand the groups of words that are missing or forbidden, and errors.
  `--out` also writes the report as JSON and replaces a file that is there.

| Ends with | Meaning |
|---|---|
| 0 | every case ran; with `--compare`: nothing got worse |
| 1 | a case failed, or the report could not be written; with `--compare`: a measure got worse |
| 2 | wrong flags, or a report that cannot be read |

## Measures

| In the JSON | In the table | Better | Meaning |
|---|---|---|---|
| `criteria_kept` | kept | more | Acceptance criteria of the plan that stand whole in a requirement of a `spec.md`. The others are only in `design.md` |
| `requirements_with_ticket` | ticket | more | Requirements that name a ticket of the plan |
| `requirements_with_test` | test | more | Requirements with a scenario that says how it is tested |
| `expected_found` | expected | more | Groups of `expect` that one requirement has; the others are in `missing` |
| `forbidden_found` | forbidden | fewer | Groups of `forbid` that a requirement has; they are in `forbidden` |
| `questions_asked` | asked | more | Groups of `must_ask` that a question of the interview has; the others are in `not_asked` |
| `openspec_valid` | openspec | yes | The OpenSpec files could be made and passed `openspec.Check`; if not, `openspec_error` says why |
| `model_calls` | calls | fewer | Questions to the model, also those after a refused answer |
| `milliseconds` | ms | not judged | Time for the case |

`null` means unknown and is not 0. `requirements_with_test` is `null` as long as Go writes every scenario, because only a model can say how
one is tested. `questions_asked` is `null` for a case that starts from a brief. A case that fails has `error` and no measure.

`criteria_kept` looks at the OpenSpec files, which is what people get. The other measures of requirements look at the requirements of
`plan.Complete`, which has one for each criterion that no other requirement carries.

## Compare

- Shares are compared as parts of their whole: 9 of 10 is worse than 15 of 15, and 10 of 10 is as good as 15 of 15.
- A measure or a case that was known and is missing in the newer report is worse. So compare runs of the same cases.
- A measure that becomes known is shown and is not worse. Neither is another time.

**Runs with a real model differ**, even without any change. One run therefore proves nothing. Make three runs before a change and three
after it. For each case and measure, sort the three values and take the middle one: one unusually good or bad run does not move it.
Then compare the middle values by hand. `--compare` compares two single runs. Runs with recorded answers differ only in time, so
there one run is enough. They show what a change of the Go code does, and not what a change of a prompt does.

## Cases

Each case is a file in `internal/bench/cases/` with the name of the case.

| Field | Meaning |
|---|---|
| `name`, `kind` | Small letters, digits and hyphens; the sort of idea, `real` for an exported session |
| `brief` or `messages` | Exactly one of them: a finished brief, or what the person says in each round of the interview |
| `repo`, `content` | Optional: the target, and what was read of it as in `session.RepoContent` |
| `expect`, `forbid`, `must_ask` | Lists of groups. A group is a list of words or phrases that one text must have all |
| `answers` | What the model answers, in order, for `--llm fake` |

Capital letters and punctuation do not count in a group. A word may go on: `archiv` finds "archive" and "archived". A group does not
understand a "not", so `forbid` needs words that a good specification does not even deny.

Answers belong to the questions in their order. If a case needs more or fewer calls than it has answers, it fails and its answers have to be
written anew.

There are two cases so far, `open-ideas` and `stop-alerts`, both of the kind `real`. Their briefs are those of the sessions that were
exported on 2026-12-31, word for word. In their recorded answers the titles and criteria of the tickets are those of the exported plans;
everything else was written for the benchmark. Cases for the other kinds of ideas are still missing.
