# Benchmark

`ideamill bench` makes a specification from each of a fixed set of ideas and measures it. It takes the same steps as the app: the plan,
then the requirements as the button "Write the specification" does, then the OpenSpec files that people export. All measures are computed
in Go: no model judges the work of a model.

Then it plants known defects into good specifications and counts how many the checks in Go and the reviewer find, see
[Planted defects](#planted-defects).

## Run it

```sh
ideamill bench --llm fake --out old.json        # recorded answers, no network
ideamill bench --llm claude --out new.json      # a real model
ideamill bench --llm fake --case open-ideas     # only one case, without the planted defects
ideamill bench --compare old.json new.json      # each measure that changed
```

- `--llm`, `--llm-url` and `--model` and their environment variables are those of `serve`, also the default `claude`. See
  [Settings](architecture.md#settings). A real model gets the text of the cases and of the good specifications and can cost money.
- With `--llm fake` each case uses the answers in its own file, and `--model` is not used.
- The table goes to the output, with `-` for unknown. Below it stand the groups of words that are missing or forbidden, and errors.
  Then a second table has the planted defects.
  `--out` also writes the report as JSON and replaces a file that is there.

| Ends with | Meaning |
|---|---|
| 0 | every case ran; with `--compare`: nothing got worse |
| 1 | a case failed, the reviewer gave no answer, or the report could not be written; with `--compare`: a measure got worse |
| 2 | wrong flags, or a report that cannot be read |

## Measures

| In the JSON | In the table | Better | Meaning |
|---|---|---|---|
| `criteria_kept` | kept | more | Acceptance criteria of the plan that the requirements in the `spec.md` files keep, see below |
| `requirements_with_ticket` | ticket | more | Requirements that name a ticket of the plan |
| `requirements_with_test` | test | more | Requirements with at least one scenario whose `test` says how it is checked |
| `expected_found` | expected | more | Groups of `expect` that one requirement has; the others are in `missing` |
| `forbidden_found` | forbidden | fewer | Groups of `forbid` that a requirement has; they are in `forbidden` |
| `questions_asked` | asked | more | Groups of `must_ask` that a question of the interview has; the others are in `not_asked` |
| `openspec_valid` | openspec | yes | The OpenSpec files could be made and passed `openspec.Check`; if not, `openspec_error` says why |
| `model_calls` | calls | fewer | Questions to the model, also those after a refused answer |
| `milliseconds` | ms | not judged | Time for the case |

`null` means unknown and is not 0. `requirements_with_test` is `null` if Go wrote every scenario, because only a model can say how one
is tested. If the model worded at least one, it is known, and a requirement that Go wrote counts as one without a test. `questions_asked`
is `null` for a case that starts from a brief. A case that fails has `error` and no measure. It also fails if the model gives no answer for
the requirements, because plain requirements would hide that.

`criteria_kept` looks at the OpenSpec files, which is what people get. A criterion counts as kept in two cases:

- It stands whole in a requirement of the `spec.md` of its epic.
- A scenario that is not `plain` names it in `of`, word for word, and the requirement of that scenario stands in a `spec.md` with its
  number, such as `<!-- R1 -->`. A model words a criterion anew, so the criterion itself need not be in the file. Go does not judge whether
  the new words mean the same.

A `plain` scenario is one that Go wrote without a model. That it names a criterion is not enough: the criterion has to stand whole in the
file. The other measures of requirements look at the result of
`requirements.Write`, which has a plain requirement for each criterion that the model did not word.

**Reports from before this change cannot be compared with later ones.** Until then the benchmark stopped after the plan: `criteria_kept`
counted only criteria that stood whole in files without a specification, `requirements_with_test` was always `null`, and `model_calls` and
`milliseconds` did not contain the step for the requirements. Make a new report before you compare.

## Planted defects

A reviewer that reports nothing may be a good one, or one that was never tested. So the benchmark takes the good specifications in
`internal/bench/specifications/`, plants one defect at a time and lets first Go and then the reviewer look for it.

| Kind | What is planted | Found by Go with |
|---|---|---|
| `requirement-removed` | The only requirement of something that the person confirmed is taken out | `quality.Check` |
| `criterion-changed` | A number in a criterion of a ticket changes, and its scenario keeps the old one | `quality.Check` |
| `contradiction` | A new requirement forbids what the first one demands | nothing: only the reviewer can find it |
| `scenario-without-result` | A scenario loses its steps THEN | `quality.Check` |
| `double` | A requirement is there a second time with another name | `quality.Check` |
| `ticket-without-requirement` | A complete ticket that no requirement needs | `quality.Check` |
| `wrong-quote` | The quote of an evidence does not stand in the file | `evidence.Collect`, which reads the files of the specification |
| `invented-scope` | A ticket builds and covers something that is not in the scope | `plan.Check` |
| `vague-criterion` | A criterion becomes "It works well and fast." | `quality.Check` |
| `no-way-back` | The design loses its part about the rollback | `quality.Check` |

The report has them in `defects`:

| In the JSON | Better | Meaning |
|---|---|---|
| `kinds[].planted` | not judged | How many defects of this kind were planted: one in each specification |
| `kinds[].found_by_go` | more | How many the checks in Go found, without a model |
| `kinds[].found_by_reviewer` | more | How many `review.Review` found; `null` if it could look at none |
| `kinds[].not_reviewed` | not judged | How many the reviewer could not look at, because no files can be made or the model gave no answer |
| `kinds[].missed` | not judged | The specifications in which neither found it. One without an answer of the model is not among them |
| `specifications[].false_findings` | fewer | Findings of Go and of the reviewer about the good specification, which has no defect; `null` without an answer |
| `errors` | not judged | Where the reviewer gave no answer, and why |

- **A finding counts** only if the good specification does not have it and if it fits the defect: it names its place or quotes its words. For a
  contradiction and a double the reviewer has to quote both requirements: two quotes from one of them do not count. A double has the same words
  twice, so there both quotes have to be the same text, one that stands nowhere else, or the two names.
- **The reviewer is measured alone.** It looks also for what Go finds, and a finding that repeats one of Go is not dropped here as it is in the app.
- No files can be made from a scenario without a result, so the reviewer never sees one.
- **With a real model** each specification costs one question for the good one and one for each defect of which files can be made, now 20
  together. `bench` has no `--review-model`: the model of `--model` reviews.
- `--compare` compares found and false findings like the other measures. A report from before the planted defects can still be compared.

A specification is a file with `name`, `repo`, `messages`, `brief`, `proposal`, `plan`, `spec`, the `files` of the repo with their text, the
`evidence` with quotes from them, and `reviews`: what the reviewer answers with `--llm fake`, under `good` and under each kind of defect. Each of
them needs a deep design with a part about the rollback, and a criterion with a number. The answers were written for the benchmark. Some miss a
defect, and one has a finding without a reason, so the numbers with `--llm fake` say nothing about a real model.

## The whole way

The command stops after the requirements. `internal/bench/way_test.go` takes the same cases further: reading, design, review, improvement, trace, score,
gate, files and issues. [specification.md](specification.md#the-proof) says which targets it checks.

```sh
go test ./internal/bench -run TestWay -v
```

It is a test with recorded answers only. What a case needs for it beyond its own file stands in `internal/bench/way/<case>.json`:

| Field | Meaning |
|---|---|
| `proposal` | What a brief does not say, such as the success criteria, as in `session.Proposal` |
| `sources` | For each recorded requirement, by its name, the numbers of the statements on which it rests |
| `files` | Files of the repo with their text |
| `evidence`, `assumptions`, `design`, `review`, `improve` | What the model answers in each step, in order |

A new case needs such a file too, and the test fails without it. An answer that is left over or missing is an error, as in the benchmark.

### Repeat the proof with a real model

A test never asks a real model, and its numbers are no condition for a merge. Repeat the proof by hand:

1. Measure the first part with `ideamill bench --llm claude --out new.json`, three times as under [Compare](#compare). For the good cases `kept`, `ticket` and `test`
   should have all of their whole, and `openspec` should say yes. Another model is chosen with `--llm` and `--model`.
2. Start `ideamill serve --llm claude` with the same model, and open the page.
3. Begin a session and say what the case says: its `messages`, or the texts of its `brief`. Most repos of the cases are invented, so choose none, or one of your own.
   Answer the questions, and make the plan.
4. Press "Write the specification". This runs all steps up to the improvement.
5. Read the score, the mandatory checks and the coverage below the plan. The targets are at least 90 points, every check passed and no statement left alone.
6. For `garden-club` and `tool-shed` say only the first message. Ideamill has to ask, and no ticket can be released while the question is open.

Each run costs money with a paid model, and the results differ from run to run.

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
| `name`, `kind` | Small letters, digits and hyphens; the sort of idea, one of those below |
| `brief` or `messages` | Exactly one of them: a finished brief, or what the person says in each round of the interview |
| `repo`, `content` | Optional: the target, and what was read of it as in `session.RepoContent` |
| `expect`, `forbid`, `must_ask` | Lists of groups. A group is a list of words or phrases that one text must have all |
| `answers` | What the model answers, in order, for `--llm fake` |

Capital letters and punctuation do not count in a group. A word may go on: `archiv` finds "archive" and "archived". A group does not
understand a "not", so `forbid` needs words that a good specification does not even deny.

Answers belong to the questions in their order. If a case needs more or fewer calls than it has answers, it fails and its answers have to be
written anew.

There is at least one case for each kind, and a test fails if one has none:

| Kind | Cases | What is special |
|---|---|---|
| `real` | `open-ideas`, `stop-alerts` | The two sessions that were exported on 2026-12-31 |
| `small-feature` | `timer-mute` | One ticket is enough |
| `bug-fix` | `double-booking` | A fault that appears only at the same moment, and old data that has to stay |
| `architecture-change` | `print-queue` | Work leaves the request, with a way back |
| `incomplete-idea` | `garden-club` | The first message says almost nothing, so the interview has to ask |
| `contradicting-wishes` | `tool-shed` | Two wishes exclude each other, and the interview has to ask which one counts |
| `several-components` | `weather-station` | Three epics: a device, a server and a page |
| `repo-feature` | `recipe-export` | The repo says how a new format is added, and in which unit |
| `security` | `share-album` | Links that have to be secret and have to end |
| `several-conditions` | `freezer-alarm` | Criteria with several conditions, such as door, temperature and time of day, and several results |

The briefs of the kind `real` are those of the exported sessions, word for word. In their recorded answers the titles and criteria of the
tickets are those of the exported plans; everything else, also the requirements, was written for the benchmark. In all other cases
everything is invented, also the repos. The files in `internal/bench/way/` are invented for all cases, also those of the two real repos.
