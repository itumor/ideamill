# Architecture

One Go program with the web page inside. It runs on the machine of the person who uses it.

```text
browser (web/) --HTTP, JSON--> internal/server
                                 |-- session    one JSON file for each session
                                 |-- notes      file or pasted text -> plain text
                                 |-- quickstart  order of the steps from one message to a specification, state of that run, no model
                                 |-- interview  one round of questions        --> llm
                                 |-- plan       types, check, order and requirements of a plan, no model
                                 |-- plan/make  brief -> epics and tickets     --> llm
                                 |-- settle     open questions -> recommended answers -> tickets --> llm
                                 |-- evidence   plan -> files of the repo -> quotes --> llm, tracker/github
                                 |               assumptions of the brief -> confirmed, refuted, unknown --> llm, tracker/github
                                 |-- requirements  criteria of a plan -> requirements with scenarios --> llm
                                 |-- design     plan with requirements -> technical design --> llm
                                 |-- readiness  score of a ticket, rule for success criteria, no model
                                 |-- trace      statement -> requirement -> ticket, test, issue; gaps, no model
                                 |-- quality    score of the whole specification with reasons, mandatory checks for a release, no model
                                 |-- quality/review  finished specification -> gaps and contradictions with quotes --> llm
                                 |-- quality/loop    check, review, improve, check again; keeps the best specification --> llm
                                 |-- quality/compare   two revisions -> points, findings, requirements and design that are different, no model
                                 |-- openspec   specification files
                                 |-- feedback   what a person says of the result -> what it means --> llm
                                 |-- speech     audio -> text                  --> whisper.cpp server
                                 |-- tracker    read a repo, publish, read back --> GitHub, GitLab, Jira
                                 |-- improve    results -> proposals           --> llm
                                 |-- lessons    results -> rules for the next plans --> llm
                                 `-- watch      clock -> looks of improve, within limits --> llm
```

`internal/doctor` checks the parts for `ideamill doctor`. It stands beside the server: it also imports `speech`, and never `server`.

`internal/bench` measures the specifications for `ideamill bench`, see [benchmark.md](benchmark.md). It runs `interview`, `plan/make`,
`requirements` and `openspec` as the server does, without a store, and never imports `server`: `cmd/ideamill` gets the model from
`server.ProviderFor` and passes it on. For the planted defects it also uses `quality`, `quality/review`, `plan` and `evidence`, the last one with
a reader that has only the files of an invented repo.
Its test `way_test.go` goes further than the command, see [From an idea to a ready specification](#from-an-idea-to-a-ready-specification), so only the
test imports `design`, `quality/loop`, `trace`, `tracker` and `demo` too.

`internal/demo` has what `ideamill demo` and the test of the whole way share: a GitHub with one repo that lives in memory behind a server on
`127.0.0.1`, the recorded answers of the model in `answers.json`, and a prepared session, which it makes with the first answer. It imports
`interview` and never `server`: `cmd/ideamill/demo.go` connects them. The answers stand in the order of the buttons, and every quote in
them is from `idea.txt`, the first message, so they fit whatever the person answers. A change of what a step asks the model needs new answers.

`internal/e2e` has that test and the one of Quick start. `e2e_test.go` starts `server.Run` with these answers, the GitHub in memory and a stand-in for whisper, and goes from a
recording to released tickets. It checks the issues, links and labels, and that `factory` came last.
`quickway_test.go` sends one sentence to `POST /quick`, with the answers of a case of the benchmark and the same GitHub, and then does the calls of one press of the
button. It checks that nothing was written before, that each epic and ticket has one issue, and that none has the label `factory`.

`internal/server` may import the other packages. Apart from `doctor`, `bench` and `demo`, the others import only `session`, `plan`, `llm` and `tracker`, and never `server`.
`evidence` and `requirements` also import `openspec`, which reads the specifications of a repo and says what a change of them needs; it asks no
model and calls nothing outside. `plan/make` also imports `readiness`, because it sends weak tickets back to the model, and so does `interview` for vague success criteria.
`lessons` imports it to compare the scores of tickets. `quality` imports `readiness`, `trace` and `openspec`, because it makes findings from what
they say. `quality/review` imports `quality`, whose findings it does not repeat, and `openspec`, which makes the files that it reviews.
`quality/loop` imports both, and `trace` and `openspec`, to judge each revision, and `interview` for the number of questions that a mode allows. It is
a package of its own because `quality/review` imports `quality`. The package `improve` is another thing: it makes proposals for the backlog.
`settle` imports `interview` for the words that show what only a person decides, `plan/make` to change the tickets, `readiness` for their limits and
`quality` to compare texts.
`quality/compare` imports only `session` and `plan`: it compares what was stored and judges nothing anew.
`watch` also imports `improve`. What it needs of the server, such as publishing, it gets as functions.

## From an idea to a ready specification

[specification.md](specification.md) explains the way, the score, the gate and the numbers in simple words. These are the parts behind it, in
the order in which they run:

| Step | Package | Leaves in the session |
|---|---|---|
| Interview | `interview` | `brief`, `statements`, `proposal`, `questions` |
| Plan | `plan/make`, checked by `plan` and `readiness` | `plan` |
| Open questions | `settle`, again after the improvement | `settled`, `small_choices`, `answer_decisions`, changed tickets in `plan`, assumptions and decisions in `brief` |
| Reading | `evidence` | `code`, `checks` |
| Requirements | `requirements` | `specs` |
| Design | `design` | `design` in `specs`, `design_code` |
| Review | `quality/review` | `reviews` |
| Improvement | `quality/loop` | the best of `plan` and `specs`, `revisions`, `reports`, new `questions` |
| Trace, score, gate | `trace`, `quality` | nothing: they are computed at each look |
| Files and issues | `openspec`, `tracker` | `specifications`, `issues` |

The steps from the interview to the improvement are functions in `internal/server`, apart from the routes, so the program can run them without a page.
`internal/server/steps.go` has what they share:

```go
func (s *Server) interviewStep(caller context.Context, id, text string) (*session.Session, error)
func (s *Server) repoStep(caller context.Context, id, repo string) (*session.Session, error)
func (s *Server) evidenceStep(caller context.Context, id, shown string, allow *bool) (*session.Session, error)
func (s *Server) assumptionsStep(caller context.Context, id, shown string) (*session.Session, error)
func (s *Server) planStep(caller context.Context, id string) (*session.Session, error)
func (s *Server) settleStep(caller context.Context, id string, given []questionEntry, leave map[string]bool) (*session.Session, settledReport, error)
func (s *Server) specStep(caller context.Context, id, hash string) (sess *session.Session, failure, err error)
func (s *Server) designStep(caller context.Context, id, hash string) (sess *session.Session, failure, err error)
func (s *Server) reviewStep(caller context.Context, id, hash string) (*session.Session, error)
func (s *Server) improveStep(ctx context.Context, id, hash string, progress func(round, calls int)) (*session.Session, improvedSpec, error)
```

- **A route** reads the input, takes the lock of the session, sets the deadlines of the connection and writes the answer.
- **The lock has a name.** `startStep` in `internal/server/running.go` takes it for a step of the page, and `startNamed` for the other work of a session: a run
  through all steps, feedback and changes of the plan. Both note when it began. `startRound` takes the same lock without a name.
- **A step of the page goes on without the page.** `startStep` gives it a context with the values of the request that does not end with the request, but with the
  program or when the person stops it. So loading the page again or closing it throws nothing away. Only reading a repo, feedback and proposals for changes of
  the plan end with their request.
- **Who comes too early** gets 409 with the name of what works: "Wait until the plan is made, then send this again."
- **An error that nobody received**, because the request had ended, is kept in memory and said once by `GET /api/sessions/{id}/step`. The start of other named
  work of the session drops it. Nothing goes on after a restart of the program.
- **The page shows what runs.** `web/step.mjs` has one line with the name of the step, the time since it began and "Stop". Parts of the page that start a step tell
  it with `begin`, and ask with `busy` whether their buttons would be refused. When an idea is opened, the page reads `GET /api/sessions/{id}/step` before
  the session. Only while a step runs that this page did not start, it asks again every 2 seconds, and not while it is hidden. At the end it reads the session
  again. After "Stop" the session, not the answer of the stop, says whether the step was done before it: then its result is new there, or the new revision has
  another reason than `stopped`. Only the begin and the end are in the live region, not the time. For an improvement of another page it also reads `GET /api/sessions/{id}/improve`, and
  `web/writespec.mjs` shows the round and "Stop improving". "Stop" of a run through all steps uses `POST /api/sessions/{id}/quick/stop`; feedback and proposals for
  changes of the plan can be stopped only in the page that sent them, which gives up the request.
- **Words that were not sent** stay in the page: `web/draft.mjs` keeps the message field of each idea in `sessionStorage`, typed or spoken, until the message
  is answered. If the answer comes only after the page was loaded again, the field loses the words when they are in the messages of the session. Without the storage
  only the keeping is missing. The answers that somebody types under "Still to decide" are kept there in the same way, by session and question, until they are sent or cancelled.
- **A step does not take the lock**, so that a caller can hold it for several steps in a row. Whoever calls a step takes it first. Only reading a
  repo works without it, because a person can choose another repo while the model works.
- **A step ends** with the context of its caller, with the program and at its own time limit. If that context is cancelled, nothing is stored, also if the model has
  answered already. Only improving then stores its best revision.
- **An error** of a step carries the status and the sentence with which its route answers, where the step has one of its own. `failure` says what the
  model did not do although the step ended well.

`internal/bench/way_test.go` proves that they keep the promise together. It takes each case of the benchmark through all of them, with recorded
answers and the GitHub of `internal/demo`. What a case needs beyond the benchmark stands in `internal/bench/way/<case>.json`. A change of what a step asks
the model can need new answers there.

### One run for all steps

`internal/quickstart` goes from one message to an improved specification without another input. It has the order of the steps and the state of a run, and
gets the steps as functions, so its tests need no model and no server. `internal/server/quick.go` connects it with the steps above:

`repo` (only if there is one) -> `interview` -> `plan` -> `code` -> `assumptions` -> `requirements` -> `design` -> `review` -> `improve`

- **The context** is that of the program, not of the request, so the run goes on when the page is closed. Each step keeps its own time limit. The run holds the
  lock of `startRound` from start to end: another step of the session gets 409.
- **`interview`, `plan` and `requirements` are needed.** An error there ends the run as `failed`, and `reason` names the step and what the person can do. If the model
  gives no usable answer or takes too long in one of them, the run tries the step once more first, but not after a stop or another error. If it
  fails again at the requirements but the plain ones were stored, that is no error: the sentence of the step says it.
- **The other steps are a help.** Their problem stands in their sentence, and the run goes on.
- **`drop`** of the interview ends the run as `dropped` with the reason of the model. No plan is made. The next message goes on with the interview, which does
  not advise against the idea again, so the run goes on to a plan.
- **A message in a session with a plan** changes that plan, see [Changing the plan in the chat](#changing-the-plan-in-the-chat).
- **A stop** ends the step that works, and no further one starts. What was stored stays, and improving still stores its best revision.
- **After a restart** nothing goes on by itself, because that would use the model without anybody asking. Before it serves, `server.Run` stores each run that
  was cut off as `stopped`, with the sentence that Ideamill was closed meanwhile. A session file that is broken is logged and does not prevent the start.
- **Going on:** `POST` without `text` goes on with a run that is `failed` or `stopped`, at the step where it ended. Steps that are done keep their times and
  sentences and are not run again, also those of the other steps that had a problem. Improving that was stopped goes on from its best revision. A
  message or a plan that was stored just before the program was cut off is found and not made again.
- **If a person made or changed the plan** since the run made it, all steps after `plan` run again for the plan as it is now. Requirements that still fit stay,
  because that step asks only for criteria without one or with a plain one.
- **A run that is `ready` or `dropped`** does not go on: 409 says so, and nothing changes.
- **At most two runs** work at the same time in all sessions together.
- **Open questions** have no step of their own in the run: `plan` and `improve` settle them, see [Settling the open questions](#settling-the-open-questions). If that
  fails, the questions stay open and the sentence of the step says it; the run goes on. What `plan` left to the person is not put to the model again by `improve`.
  If an answer changes a ticket in `improve`, `specStep` words what is new and `reviewStep` reviews the result.
- **The button "Accept all recommendations"** of the card starts a run in which `repo` and `interview` are done already, see [Your decisions](#your-decisions).
- **Nothing is approved or published** by the run: that is the one decision of the person, see "The roadmap and one yes". The run also never allows the code of a private repo: only what the person allowed before counts.

The state is stored in `quick` of the session after each change. It has one entry, `latest`; the next run replaces it. `quick_inputs` has under the same key what
the run needs to go on: its text, its repo, how many messages there were before it, and the hash of its plan. A run of an older version has none: it can go on
after the interview, and before that it needs the text again.
`quick_text` has under the same key what the person typed, for the chat. It is written when the run starts, because `messages` gets the text only after the
interview. Going on keeps it.

### Changing the plan in the chat

A `POST` with `text` in a session that has a plan makes no new one. `internal/server/quickchange.go` has what is different in such a run:

- **The interview** does one round with the message first, so the brief, its decisions and its open points are right.
- **The step `plan`** then asks `make.InstructFully` with the message, and takes all changes over, by the rules of `POST .../plan/changes`: a ticket that was
  edited by hand changes only if the message names it, and a changed plan needs a new approval. All steps after it run again.
- **What the interview changed already** is brought into the tickets by Go: an item of the scope that was worded anew or is gone is so in `covers` too, and a
  point that the interview settled leaves `open`, also in a ticket that was edited by hand. Otherwise the plan would have errors or ask again.
- **`quick_changes`** of the session has an entry for each message after the first, by its number. It keeps what the chat shows of the turn before: its text, its ending, and the plan
  with what its card showed. It also has what the message did: the new, changed and removed tickets, and the wishes that were left out. The tickets are compared again
  after each step that can change the plan. That a ticket no longer waits for a removed one is no change.
- **Once and only once:** `applied` is stored in the same write as the changed plan. A run that goes on after it does not ask for the changes again, and one that
  goes on before it still changes the plan, also if a person edited it meanwhile, and makes no new one.
- **A message whose run ended between the interview and the plan** is in the brief, but not in the plan. So the next message brings it along: `instructions` has both.

### Quick start, the run as a chat

An address without a hash opens `#/quick`. `web/frontdoor.mjs` replaces the empty hash, at the start and when it changes, without a new entry in the history.
`index.html` loads it before `app.mjs`, which therefore never sees an empty hash there. `#/` stays the step by step page, and every other address is left alone.

`#/quick` is a new chat and `#/quick/{id}` the one of a session. `web/quick.mjs` has the rules and `web/quickpage.mjs` the page. The page of
the session stays as it is: "Details" leads there.

- **Sending** creates a session in the mode `autonomous` with the first line of the text as its title, at most 200 characters, and starts the run. If the start
  is refused, the sentence is shown, the text stays in the field, and the next try takes the same session. In a chat whose run ended, sending
  goes on with it: in a session with a plan the message changes that plan.
- **The turns before** stay above the newest message, from `quick_changes`, also after a reload: the text, what it changed, the ending, and the earlier card. Their steps are not
  kept. An earlier card is drawn from what was stored of it, and its button is off. Whether the whole
  specification was ready is not stored, so the card says of no ticket whether it is ready. None of it is announced.
- **What changed** stands before the ending of the newest run, in a line each for the new, the changed and the removed tickets, and for each wish that was not done.
  While the run of such a chat works, the page reads the session again after each step.
- **The lines** are the text of the person, each step that began, and the ending. The run does not mark a problem of a step that is only a help, so its line
  shows the sentence like any other. A step is shown as a problem only if the run ended at it as `dropped`, `failed` or `stopped`.
- **"Go on"** after `failed` and `stopped` is the `POST` without `text`, so nothing that is done is paid for again.
- **Looking:** the page asks every two seconds, only while the run works and this chat is open. A late answer for another chat is ignored.
- **The side bar** leads to the step by step page, the backlog and the rules, as that of the other pages leads here. Below it lists the sessions that have a `quick_state` and are not
  archived, newest first. It is closed at first on a window of 40rem or less, so there "Step by step" stands beside the title too.
- **Speaking:** `web/quickvoice.mjs` has the microphone button, with the recorder and the rules of the page of a session: tap or hold, 5 minutes at most, Escape
  cancels, and a recording that was not written down is kept for its chat. `web/voice.mjs` belongs to the page of a session and has no part in this. The words go
  into the field. With the switch "Send at once" they are sent like typed ones, except when the person typed meanwhile or a run works. Nothing that is said
  approves or publishes. Leaving the chat ends recording and reading.
- **Without speech** the button has `aria-disabled`, and its name says why and what to do. The page looks when a chat is opened, without asking for the microphone,
  and again when the button is pressed.
- **Reading aloud:** with the switch "Read answers aloud" the voice of the browser reads the sentence of the ending and, after `ready`, a summary of the card, but
  only if the run ended while the page watched it, and never into a recording. `summaryText` in `web/roadmap.mjs` makes the summary from what the card has just
  drawn: at most three sentences with numbers, how to settle the open decisions and no names of tickets (without `decisions` the titles of the open points), and what is missing first while the specification is not ready. Both are one call of `read`, after the card is there. If the card cannot be read, only the
  sentence of the ending is read, and without `scores` nothing is said about ready tickets. "Stop reading", Escape, speaking and a new run end it. Both switches are off at first and stay in the browser, as
  `ideamill.quick.send` and `ideamill.quick.read`.
- **Screen readers** get only the new lines, in a polite status beside the chat. The view follows the newest line only if the person had not scrolled up.

### The roadmap and one yes

When a run is `ready`, the chat shows one card below its lines. `web/roadmap.mjs` has the rules and `web/roadmappage.mjs` the page. It uses the routes that
the page of a session has too, and beside them only `GET /newrepo`. It stores nothing of its own: `new_repos`, `issues`, `doubles` and the stage tell how far it is.

- **The card** has the milestones, the epics with their tickets in the order of `waves`, how many tickets are `ready` by `scores`, and the assumptions with
  their reasons. Open questions and assumptions that need a yes stand apart from them, see [Your decisions](#your-decisions). What holds in `small_choices` stands under a heading of its own, "Small things that Ideamill chose. Say so if one is wrong.", also on an earlier card. An earlier card shows the points that only a person decides as it always did: the open points of the brief and `open` of the tickets.
  So does the present one if `GET /quick` has no `decisions`; each then says "Answer it here in the chat.", and questions of one group in `same_questions` stand there once. A point with an entry in `point_notes` has its title before its text, here, in the brief of the page and, without the text, in the summary that is
  read aloud. The card of an earlier message has neither the groups nor the titles and shows each question.
- **No ticket is ready before the specification is.** The card reads `GET /api/sessions/{id}/quality` together with `readiness`, also after each reload and after publishing. `readMissing`
  in `web/release.mjs` makes of it what is missing first and how many things more, or nothing. While something is missing, the card and the summary that is read aloud say "No ticket can be
  built yet" with it, and every ticket is marked "not ready yet". With `lacking` of `decisions` the sentence has only the numbers: "No ticket can be built yet: 5 decisions are open." An answer that cannot be read counts as missing, and so does a 404, because then the plan has no specification. Only a session
  without the field `specs`, which a server always sends, is counted by its tickets alone. The issues can be created all the same.
- **The repo** comes from `target` of `GET /quick`, with who can read it and what is missing, such as the token. `internal/server/quicktarget.go` asks with
  `github.Reader`, which cannot write, for 10 seconds at most. Without a repo the card offers two ways: a field for one that exists, which sends `POST /repo`, and a form for a new one.
- **A new repo** on GitHub has an owner, a name, who can read it and a licence. `nameFrom` in `web/newrepo.mjs` proposes the name from the title of the session, and
  `GET /newrepo` the owner, which is the one of the token; it is asked only when the card offers a new repo. If nobody knows the owner, the field stays empty. The repo is
  private and without a licence unless the person chooses otherwise. Under the form stands who can read it and what it gets.
- **If issues exist already** and the plan is not published as it is now, `issuesText` says before the press what happens to them, from `issues` and the plan: missing ones are created, those that
  exist get the new text unless a person edited, closed or deleted them, and those of tickets that are gone stay open.
- **The button** says what it does: "Create 12 issues in owner/name", the epics and tickets without those that a person left out. It calls `approve` with both
  hashes of the `readiness` from which the card was drawn, `publish` as a dry run, and `publish`. Before the plan is published nothing but `GET` is sent without a press.
- **The button for a new repo** is "Create the private repo owner/name and 12 issues in it". It is there as soon as `nameProblem` accepts the names, and calls `POST /newrepo`
  between `approve` and the dry run. If the name is taken, nothing is created, the card says so, and the focus goes to the name. If it breaks before the repo is finished,
  `new_repos` has what the person confirmed: the form is gone, and the same button goes on with that repo, also after a reload. Once the repo is finished it is the one of
  the session, and the button names the issues that are missing.
- **It asks once more** only if the dry run names a double for which no choice is stored, or a public repo of which the card did not say so. The next press is the
  answer: a double without another choice is stored as `create`, and the same calls run again.
- **A changed plan** or specification is refused by `approve` or `publish` with 409. Then nothing was created, and the card is drawn anew.
- **Meanwhile** the page reads the session every two seconds and says how many issues exist. In the end each epic and ticket links to its issue, also after a reload.
  After a break the button names how many are missing and goes on, as `tracker.Publish` does. Closing the page while it publishes is such a break.
- **With errors in the plan, without a repo and a usable name for a new one, or with a `problem` of the target** there is no button. The OpenSpec files can be downloaded all the same.

### Your decisions

Below the roadmap the card shows what the person has to decide before a ticket can be built, and one button settles all of it. `internal/server/decisions.go` makes
the list and takes the press, and `web/decisions.mjs` draws it. It comes with `GET /quick` in `decisions`, only for a run that is `ready`, and no model is asked for it.

- **The questions** are those of `settle.CollectAll`, each group once: what `Collect` returns, and the questions and open points of the interview that it leaves out. So they are
  exactly what the gate calls open. Each has the question in plain words, the answer and the reason of `recommendations`. Without an entry there, the answer that came with the question counts if it has no number
  such as R2. A question without any recommendation is shown too, but the button does not count or settle it: it needs a message.
- **"Only you can decide this"** has the questions about money, law, personal data and who may see or do something, and everything else that is for the person. They come first. `settle.ForPerson` has the words that
  make a question one of these, whatever the model says. Ideamill settles none of them by itself, in no mode and after no time.
- **The assumptions** are those of `quality.CriticalAssumptions`, against which the gate has a reason. One that the code refutes is not among them, because nobody can say yes to it: it stands among the questions, and the
  answer of the person takes its place in the brief as one decision, the one that `answer_decisions` tracks.
- **`settle.Plain`** takes out numbers such as S24 and R2 and keys of tickets. A number gives way to the words of what it stands for. Only a number that the session gave counts, so F1 can be a key and E10 a fuel,
  and a key that is also a word, such as `store`, counts behind "ticket" only in quotes. `settle.PlainAnswer` is for the texts of `recommendations`: these are plain already and stay word for word, except for
  a key that can be nothing else, because the answer goes into the tickets as the person accepted it.
- **The press** sends the list back as it is, with the hashes of the plan and the specification, to `POST .../quick/decisions`. If one entry or a hash is different from what the list is now, or if the run is not `ready`, the answer is
  409, nothing is stored, and the page reads the card again.
- **Then** the list is stored in `accepted` together with a new run, in which `repo` and `interview` are done. Its step `plan` writes the answers into the tickets with `settle.Write`, with `by` `person` in
  `settled`, and confirms the assumptions as `POST .../assumptions/confirm` does, all in one write that also sets `applied`. So "Go on" after a break neither loses nor repeats it. All later steps run as after a message. Issues
  stay as they are until the button of the card for them is pressed. A new message in place of "Go on" drops what was not applied, and its questions are open again.
- **"Improve again"** is there if no decision is open and the specification is not ready. It is the same call with empty lists.
- **A message** can answer one or all of them too, as before.

### The second decision of a Quick start

When the plan of the card is `published` on GitHub, the card offers "Build with Proofmill". `web/quickbuild.mjs` has the rules and the page of this part, and
`web/roadmappage.mjs` tells it what the card shows. It uses `offerOf` and `outcomeOf` of `web/release.mjs`, `stateText` of `web/progress.mjs` and the routes
`readiness`, `release` and `progress`. Nothing new is stored, and no switch presses the button in advance.

- **The offer** says how many tickets are `ready` and names each other one with its reasons. Tickets that were left out for an old issue are not in it, nor those that
  Proofmill has by their progress. One that was given and waits for another looks in its progress as if nobody gave it, so after a reload it can be offered again;
  `release` then names it in `already` and starts nothing twice.
- **While the quality says that the specification is not ready**, the part says "No ticket can be built yet" as the card does. The button stays visible with `aria-disabled`. A press
  gives nothing and says one sentence with a number, never the reasons of the gate: "Nothing was given to Proofmill yet: 5 decisions are open.", with a link that puts the focus on "Your decisions", or
  "... no decision is open, but 7 points are missing." with "Improve again". If the quality could not be read, the press reads the card again.
- **The reasons** are those of `readiness` without the advice how to change a ticket by hand, which nobody can do in the chat. A ticket with open questions "waits for your decisions". Without `decisions` the questions stand there, and behind them
  once "Answer it here in the chat.", or "Answer them here in the chat." for more than one.
- **The press** sends the keys that are ready, with the hash and the repo of the card, to `POST /release`. If it refuses because the specification became worse meanwhile, the chat says
  the same sentence with the numbers of the header `Ideamill-Lacking`. Any other refusal is shown with the sentence of the route. `not_released` is shown with its blockers or its reason: a ready ticket can wait for one that is not.
- **What became of them** comes from `POST /progress`, which writes nothing to GitHub. The page asks when a published chat is opened, after a release, and every 5 minutes while it
  is open, but not right after publishing. A look that fails keeps the last known states and says why below them. Leaving the chat ends the looking.

## Stages of a session

`interview` -> `planned` -> `approved` -> `published`. A change of the plan after `approved` or `published` goes back to `planned`: what
counts is the hash, so saving an equal plan keeps the approval. The old entry in `approvals` stays, but it holds only together with the
stage; a plan that is changed back needs a new approval.
One approval covers the plan, its requirements and its technical design: if the plan has a specification, a change of that goes back to `planned` in the same way,
also the first one that is stored. An equal one keeps the approval.
`archived` is a flag beside the stage. Nothing is deleted. The page keeps archived sessions out of its list; "Show archived (2)" below it opens a
second list with links to them, and is there only if there are some.

## Data

A session is one file `<data>/sessions/<id>.json`, written to a temporary file in the same folder and renamed. `id` is 16 random hex
digits; any other text is refused before it becomes a path. A lock for each session keeps two requests from overwriting each other.
The folder has mode 0700, the files 0600.

```go
package session

type Session struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Stage     string    `json:"stage"`
	Mode      string    `json:"mode"`            // guided, assisted, autonomous
	Repo      string    `json:"repo,omitempty"`  // owner/name on GitHub, host/group/project on GitLab, jira:host/KEY in Jira
	Archived  bool      `json:"archived,omitempty"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Messages  []Message `json:"messages"`
	Questions []Question `json:"questions"`       // the open ones of the newest round
	Brief     Brief     `json:"brief"`
	Statements map[string]Statement `json:"statements"` // id -> an entry of the brief with its number, also what is gone
	Plan      *plan.Plan `json:"plan,omitempty"`
	HandEdited map[string]bool `json:"hand_edited"`  // keys of tickets that a person edited since the plan was made
	Lessons map[string]bool `json:"lessons"`           // ids of the rules that the plan was made with, see "Rules from results"
	Approvals map[string]time.Time `json:"approvals"` // plan_sha256 -> when a person approved that plan
	Issues    map[string]Issue     `json:"issues"`    // key of an epic or a ticket -> its issue
	Repos     map[string]RepoContent `json:"repos"`  // owner/name -> what was read there, or the names of what Ideamill wrote into a new one; only the entry of Repo counts
	Quotes    map[string]Quote     `json:"quotes"`   // what of a decision -> the words of the person; never nil
	Doubles   map[string]Double    `json:"doubles,omitempty"` // key of a ticket -> what a person chose, as long as it holds
	Specifications map[string]Specification `json:"specifications"` // owner/name -> the pull request with the OpenSpec files; never nil
	NewRepos  map[string]NewRepo   `json:"new_repos"` // owner/name -> a new repo that is not finished, one at most; never nil
	Progress  map[string]Progress  `json:"progress"` // key of an epic or a ticket -> what became of its issue; never nil
	Code      map[string]Code      `json:"code"`     // owner/name -> what the code says about the plan; only the entry of Repo counts; never nil
	Specs     map[string]plan.Spec `json:"specs"`    // plan_sha256 -> the requirements of that plan; only the entry of the present plan counts; never nil
	LastScenarios map[string]int   `json:"last_scenarios"` // R1 -> the highest number that a scenario of it ever had; never nil
	Feedback  map[string]Feedback  `json:"feedback"` // F1, F2 and so on -> what a person said about the published result; never nil
	Proposal  map[string][]ProposalEntry `json:"proposal"` // needs, success, depends, impact, alternatives -> its entries; never nil
	Start     map[string]Start     `json:"start"`    // id of a proposal -> that proposal, with which the session began; one at most; never nil
	DesignCode map[string]DesignCode `json:"design_code"` // plan_sha256 -> the code that the design of that plan was written with; never nil
	Checks    map[string]Check     `json:"checks"`   // S1 -> what the code says about that technical assumption; never nil
	TakenOut  map[string]TakenOut  `json:"taken_out"` // R1 -> why a person or an improvement took that requirement out; never nil
	Reviews   map[string]Review    `json:"reviews"`  // spec_sha256 -> what the independent reviewer found in that specification; never nil
	Revisions map[string]Revision  `json:"revisions"` // spec_sha256 -> the best specification of one run of improving, the newest 20; never nil
	Reports   map[string]Report    `json:"reports"`  // hash over plan_sha256 and spec_sha256 -> how good that revision was, the newest 40; never nil
	DesignEdits map[string][]string `json:"design_edits"` // entry of the technical design -> the texts that a person gave it; never nil
	Quick     map[string]Quick     `json:"quick"`    // latest -> the newest run from one message to a finished specification; never nil
	QuickInputs map[string]QuickInput `json:"quick_inputs"` // latest -> what that run needs to go on; never nil
	NoRequirement map[string]NoRequirement `json:"no_requirement"` // S4 -> why that decision needs no requirement; never nil
	QuickText map[string]string    `json:"quick_text"` // latest -> what the person typed for that run; never nil
	Settled   map[string]Settled   `json:"settled"`  // id of a question -> its answer; never nil
	QuickChanges map[string]QuickChange `json:"quick_changes"` // 1, 2 and so on -> a message that went on with a chat; never nil
	PlainQuestions map[string]PlainQuestion `json:"plain_questions"` // key of a finding in reviews -> how it is put to the person; never nil
	Recommendations map[string]Recommendation `json:"recommendations"` // id of an open question -> what the model recommends; never nil
	SameQuestions map[string][]string `json:"same_questions"` // id of an open question -> the texts of all that ask the same, its own first; never nil
	PointNotes map[string]PointNote `json:"point_notes"` // id of an open point of the brief that improving asked about -> its title and first recommendation; never nil
	Refused   map[string]string    `json:"refused"`  // spec_sha256, as in revisions -> one sentence about what Go refused in that run of improving; none if nothing was; never nil
	Details   map[string]Detail    `json:"details"`  // R5 -> why that requirement needs no source; never nil
	CreatedRepos map[string]CreatedRepo `json:"created_repos"` // owner/name -> what Ideamill wrote into a repo that it created; never nil
	Followed  map[string]string    `json:"followed"` // S40 -> S72, the decision that an assumption became; never nil
	Accepted  map[string]Accepted  `json:"accepted"` // latest -> what the person accepted on the card for the newest run; never nil, and empty after a message
	AnswerDecisions map[string]AnswerDecision `json:"answer_decisions"` // id of a question, as in settled -> the decision of the brief that the answer of a person became; never nil
	SmallChoices map[string]string `json:"small_choices"` // id of a question, as in settled -> the text of the assumption that the small answer of Ideamill became; never nil
}

// QuickChange is one message that went on with a chat, see "Changing the plan in the chat".
type QuickChange struct {
	Text   string     `json:"text"`             // what the person had typed for the run before
	State  string     `json:"state"`            // how that run ended; empty if there was none
	Reason string     `json:"reason,omitempty"`
	Card   *QuickCard `json:"card,omitempty"`   // what its card showed beside the plan; missing without one
	Plan   *plan.Plan `json:"plan,omitempty"`   // the plan that the message changes, as it was before; missing if the run makes one
	Instructions []string  `json:"instructions"` // what the plan has to follow: the message, and earlier ones that did not reach it
	Points  []string          `json:"points"`   // the open points before the message
	Scope   map[string]string `json:"scope"`    // S1 -> the item of the scope before the message
	Applied bool              `json:"applied"`  // the plan has the changes
	New, Changed, Removed []QuickTicket       // JSON: small letters; {key, title}
	LeftOut []QuickWish `json:"left_out"`       // {wish, why}
}

type QuickCard struct { // JSON: small letters
	Repo, Stage        string
	Assumptions, Risks []string          // of the brief
	Waves              [][]string
	Results            map[string]string // key of a ticket -> its result of the readiness
	Issues             map[string]Issue
	Doubles            map[string]Double
}

// Settled is the answer to a question that the plan or improving had left open, see "Settling the open questions".
type Settled struct {
	Question string `json:"question"` // in plain words
	Answer   string `json:"answer"`
	By       string `json:"by"`     // person, ideamill
	Reason   string `json:"reason"` // can be empty if a person answered
}

// AnswerDecision is the decision of the brief that an answer of a person became, see "Statements".
type AnswerDecision struct {
	Statement string `json:"statement"` // S7, its number
	Used      string `json:"used"`      // the text with which the requirements were written last; empty before that
}

// Recommendation is the answer that the model recommends for an open question. It goes away when the question is not open any more.
type Recommendation struct {
	Text     string `json:"text"`     // the question as it stands in the plan or in the brief
	Question string `json:"question"` // in plain words
	Answer   string `json:"answer"`
	Reason   string `json:"reason"`
	For      string `json:"for"`      // small, person
}

// PointNote belongs to an open point of the brief that was a question of improving. A point of the interview or of an older version has none.
type PointNote struct {
	Text        string `json:"text"`        // the point as it stands in the brief, without the mark
	Title       string `json:"title"`       // what it is about
	Recommended string `json:"recommended"` // the answer that came with the question
}

// NoRequirement belongs to a decision that is not about what the program does, see "Writing the requirements".
type NoRequirement struct {
	Text   string `json:"text"`   // what the decision said then; an entry for another text does not count
	Reason string `json:"reason"` // one sentence of the model
	Needed bool   `json:"needed"` // a person said that it needs a requirement all the same
}

// Detail belongs to a requirement that nobody asked for and that is only a careful detail, see "Writing the requirements".
type Detail struct {
	Text      string `json:"text"`      // what the requirement said then; an entry for another text does not count
	Statement string `json:"statement"` // S1, the confirmed statement that it protects
	Reason    string `json:"reason"`    // one sentence of the model
	Refused   bool   `json:"refused"`   // a person said that nobody needs it
}

// Quick is the newest run from one message to a finished specification, see "One run for all steps".
type Quick struct {
	State  string      `json:"state"`            // running, ready, dropped, failed, stopped
	Reason string      `json:"reason,omitempty"` // why it ended; empty while it runs and when it is ready
	Began  time.Time   `json:"began"`
	Ended  *time.Time  `json:"ended,omitempty"`
	Steps  []QuickStep `json:"steps"` // all steps of the run in their order, also those that did not begin
}

type QuickStep struct {
	Name  string     `json:"name"` // repo, interview, plan, code, assumptions, requirements, design, review, improve
	Began *time.Time `json:"began,omitempty"`
	Ended *time.Time `json:"ended,omitempty"`
	Says  string     `json:"says"` // one sentence with the result or the problem; empty until the step ended
}

// QuickInput is what the newest run needs beside its state to go on.
type QuickInput struct {
	Text     string `json:"text"`        // what the person said
	Repo     string `json:"repo"`        // the repo that the run reads; empty for none
	Messages int    `json:"messages"`    // how many messages the session had when the run began
	Plan     string `json:"plan_sha256"` // the plan that the run made last, or the one before it
}

// Review counts only for the present plan with its present specification, see "Another look at the specification".
type Review struct {
	Plan     string          `json:"plan_sha256"` // the specification can stay equal when the plan changes
	Findings []ReviewFinding `json:"findings"`
}

type ReviewFinding struct { // JSON: small letters; against and asks are left out if they are empty
	Category, Severity, Place string // as in quality.Finding
	Quote, Against            string // word for word; the second one only of a contradiction or a double
	Wrong, Write              string
	Asks                      string // a question that only the person can decide
}

// PlainQuestion has the words for the person; the finding keeps those for the specification. ReviewFinding.Key gives the key,
// a SHA-256 over the finding. An entry leaves when no review has that finding any more.
type PlainQuestion struct {
	Title       string `json:"title"`
	Recommended string `json:"recommended"`
}

// Revision is what one run of improving ended with, see "Improving a specification".
type Revision struct {
	Time   time.Time      `json:"time"`
	Plan   string         `json:"plan_sha256"`
	Spec   plan.Spec      `json:"spec"`
	Report RevisionReport `json:"report"` // score, threshold, and failed: the names of the mandatory checks that failed
	Stop   string         `json:"stop"`   // passed, limit, no_gain, questions, stopped, failed
	Rounds int            `json:"rounds"` // improvements that were tried
	Calls  int            `json:"calls"`  // of the model
	Asked  []Asked        `json:"asked"`  // text, place, quote and about (what was wrong) of every question that improving ever asked in this session; one that a later review asks again with another quote has an entry for each quote
	Open   int            `json:"open"`   // how many of them nobody had answered then

	Answered bool `json:"answered"` // the run was stopped before a review looked at an answer, so the next one has to
}

// TakenOut has the criteria that the requirement carried then. Its number is never given again. An improvement names the one that stays in the reason.
type TakenOut struct {
	Reason   string           `json:"reason"`
	Criteria []plan.Criterion `json:"criteria"`
}

// DesignCode is kept because Code gives new numbers at each reading.
type DesignCode struct {
	Plan     string     `json:"plan_sha256"` // the plan that the design was written for, or that a person last edited it for
	Repo     string     `json:"repo"`        // empty if no code was there
	Commit   string     `json:"commit"`
	Evidence []Evidence `json:"evidence"`
}

// ProposalEntry is one entry of a part, see "The proposal" below. "There is none" is an entry too.
type ProposalEntry struct {
	Text   string `json:"text"`
	WhyNot string `json:"why_not,omitempty"` // only of an alternative
}

// Start is an accepted proposal as it was when its session was opened. Nothing in it is a word of the person.
type Start struct {
	Session string        `json:"session"` // id of the session that the proposal is about
	Kind    string        `json:"kind"`
	Title   string        `json:"title"`
	Reason  string        `json:"reason"`
	Use     string        `json:"use"`
	Size    string        `json:"size"`
	Sources []StartSource `json:"sources"`
}

type StartSource struct{ Kind, ID, Text string } // JSON: kind, id, text; the text is empty if the old session has lost the source

// Feedback is what a person said about the result, beside what the model made of it.
type Feedback struct {
	Ticket     string     `json:"ticket"`     // key of a ticket, empty for the whole
	Said       string     `json:"said"`       // word for word
	At         time.Time  `json:"at"`         // when it was said
	Understood string     `json:"understood"` // what the model made of it, and of the answer if there is one
	Question   string     `json:"question,omitempty"` // what the model asked back
	Answer     string     `json:"answer,omitempty"`   // word for word; empty while the question is open
	Answered   *time.Time `json:"answered,omitempty"` // when the answer was said
}

// Code is what was read of the code of a repo, all of it at one commit. The texts of the files are not stored.
type Code struct {
	Commit   string     `json:"commit"`   // empty while nothing was read
	Private  bool       `json:"private"`  // what GitHub said last
	Allowed  bool       `json:"allowed"`  // a person said that the model may get the code of this private repo
	Files    []CodeFile `json:"files"`    // the ones that were read
	LeftOut  []CodeFile `json:"left_out"` // the ones that the model named and that were not read, and specifications that were not read
	Evidence []Evidence `json:"evidence"`
	Specs    []Capability `json:"specs,omitempty"` // the specifications of the repo at the same commit, also the names of the unread ones; missing if there are none
}

// Capability is one openspec/specs/<name>/spec.md of the repo.
type Capability struct {
	Name         string                `json:"name"` // of the folder
	Unread       string                `json:"unread,omitempty"` // why the file was not read; nobody knows what stands in it then
	Purpose      string                `json:"purpose"`
	Requirements []ExistingRequirement `json:"requirements"`
}

type ExistingRequirement struct {
	Name      string             `json:"name"` // exactly as it stands there
	Text      string             `json:"text"` // without comments, but with those in code
	Scenarios []ExistingScenario `json:"scenarios"`
}

type ExistingScenario struct {
	Name  string   `json:"name"`
	Given []string `json:"given"`
	When  []string `json:"when"`
	Then  []string `json:"then"`
	Text  string   `json:"text,omitempty"` // instead of the steps, if they are not GIVEN, WHEN and THEN in this order
}

type CodeFile struct{ Path, Reason string } // JSON: path, reason; why it matters, or why it was left out

type Evidence struct {
	ID    string `json:"id"`    // E1, E2 and so on, given by Go
	File  string `json:"file"`  // path of one of Files
	Line  int    `json:"line"`  // where the quote starts, computed by Go
	Quote string `json:"quote"` // word for word
	Says  string `json:"says"`
}

// Check is what the code says about a technical assumption.
type Check struct {
	State    string  `json:"state"`    // confirmed, refuted, unknown
	Evidence []Proof `json:"evidence"` // empty if the state is unknown
	Critical bool    `json:"critical"` // a ticket of high risk or a critical requirement rests on it
}

type Proof struct {
	Repo  string `json:"repo"`   // owner/name
	File  string `json:"file"`
	Line  int    `json:"line"`   // computed by Go
	Quote string `json:"quote"`  // word for word
	Says  string `json:"says"`
	Hash  string `json:"sha256"` // of the whole text of the file as it was read
}

// NewRepo is what a person confirmed for a new repo, and how far Ideamill got.
type NewRepo struct {
	Private bool   `json:"private"`
	License string `json:"license,omitempty"` // key of a licence on GitHub, such as mit
	ID      int64  `json:"id"`                // 0 while nobody knows whether it was created
	Base    string `json:"base_commit,omitempty"`    // the first commit, made by GitHub
	Commit  string `json:"commit,omitempty"`         // the one with the files that is surely on the default branch
	Sending string `json:"sending_commit,omitempty"` // one that is being put there; stored before the branch is written
}

// CreatedRepo is what Ideamill wrote into a repo that it created, without the text of a file.
type CreatedRepo struct {
	Commit string   `json:"commit"`        // the one with the files
	Paths  []string `json:"paths"`         // all files at that commit, also the licence
	Readme string   `json:"readme_sha256"` // of the text of README.md
}

// Progress is what became of an issue when Ideamill looked last.
type Progress struct {
	State  string    `json:"state"`            // waiting, building, review, merged, stuck
	Cause  string    `json:"cause,omitempty"`  // of a stuck one: gone, closed, refused, given_up
	Pull   int       `json:"pull,omitempty"`   // number of the pull request
	Reason string    `json:"reason,omitempty"` // the newest comment of the factory, at most 2,000 characters
	Author string    `json:"author,omitempty"` // who wrote the reason
	Read   time.Time `json:"read"`             // when Ideamill looked
	StuckBefore string `json:"stuck_before,omitempty"` // the cause for which it was stuck at an earlier look
}

// Specification is the pull request with the OpenSpec files.
type Specification struct {
	Number  int    `json:"number"` // 0 while nobody knows whether it was opened
	Commit  string `json:"commit"` // the last one that Ideamill put on the branch
	Sending string `json:"sending_commit,omitempty"` // one that is being put there; stored before the branch is written
}

// Statement is an entry of the brief with a lasting number, see "Statements" below.
type Statement struct {
	ID        string `json:"id"`        // S1, S2 and so on
	Kind      string `json:"kind"`      // problem, users, outcome, in_scope, out_of_scope, constraint, decision, assumption, risk, term
	Text      string `json:"text"`      // of a decision its what, of a term "name: meaning"
	Message   int    `json:"message"`   // index of the message of the person in whose round it appeared; -1 if no round made it
	Confirmed bool   `json:"confirmed"` // outcome, scope, constraints and decisions
	Gone      bool   `json:"gone"`      // it left the brief
}

// Quote is what the person said for a decision.
type Quote struct {
	Said string `json:"said"` // word for word
	Who  string `json:"who"`  // who said it; empty if nobody was named
}

// Double is the choice for a ticket that looks like an old issue.
type Double struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`        // of the old issue
	Ticket string `json:"ticket_sha256"` // of the title and the goal that the person saw
	Choice string `json:"choice"`        // create, leave, link
}

type RepoContent struct {
	Read       time.Time   `json:"read"`
	Languages  []string    `json:"languages"` // the most used first
	Files      []RepoFile  `json:"files"`     // the ones that were read, with their text
	Names      []string    `json:"names"`     // paths of files, the most useful first
	Issues     []RepoIssue `json:"issues"`    // open ones, the newest first
	OpenIssues int         `json:"open_issues"`
	MoreIssues bool        `json:"more_issues"` // there can be more open ones than OpenIssues says
	LeftOut    bool        `json:"left_out"`    // something was left out because of a limit
	Facts      []Fact      `json:"facts"`
}

// cut: the text is only the beginning
type RepoFile struct{ Path, Text string; Cut bool }                 // JSON: path, text, cut
type RepoIssue struct{ Number int; Title, Text string; Cut bool }   // JSON: number, title, text, cut
type Fact struct{ What, File string }                               // JSON: what, file; file is the path of one of Files

type Issue struct {
	Repo    string `json:"repo"`
	Number  int    `json:"number"` // 0 while nobody knows whether the issue was created
	ID      int64  `json:"id"`     // links need it; not the number on GitHub, the number again on GitLab and in Jira
	Hash    string `json:"sha256"` // of the title and body that Ideamill wrote last
	Sending string `json:"sending_sha256,omitempty"` // of a text that is being written; stored before it is sent
}

type Message struct {
	Role string    `json:"role"` // person or ideamill
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

type Question struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Text        string `json:"text"`
	Recommended string `json:"recommended"` // worded so that "yes" accepts it
}

// Brief is what is settled so far. Every round returns the whole brief.
type Brief struct {
	Problem     string     `json:"problem"`
	Users       string     `json:"users"`
	Outcome     string     `json:"outcome"`     // how somebody sees that it worked
	InScope     []string   `json:"in_scope"`
	OutOfScope  []string   `json:"out_of_scope"`
	Constraints []string   `json:"constraints"`
	Decisions   []Decision `json:"decisions"`
	Assumptions []string   `json:"assumptions"` // filled in by Ideamill, not said by the person; " Why: " and the reason at the end
	Risks       []string   `json:"risks"`       // "Open point: ..." is what only a person can decide
	Terms       []Term     `json:"terms"`
}

type Decision struct{ What, Why string }  // JSON: what, why; why starts with "Said by NAME: " if notes tell who said it
type Term struct{ Name, Meaning string }  // JSON: name, meaning
```

```go
package plan

type Plan struct {
	Summary    string      `json:"summary"`
	Milestones []Milestone `json:"milestones"` // the long plan, in order
	Epics      []Epic      `json:"epics"`
	Tickets    []Ticket    `json:"tickets"`
}

type Milestone struct {
	Key, Title, Goal string // JSON: key, title, goal
}

type Epic struct {
	Key, Title, Goal, Milestone string // JSON: key, title, goal, milestone
}

type Ticket struct {
	Key        string   `json:"key"`   // small letters, digits, hyphens; unique in the plan
	Epic       string   `json:"epic"`
	Title      string   `json:"title"`
	Goal       string   `json:"goal"`       // what works afterwards, seen by the user
	Build      []string `json:"build"`
	Acceptance []string `json:"acceptance"` // each can be checked with yes or no
	Tests      []string `json:"tests"`
	NotIn      []string `json:"not_in"`
	After      []string `json:"after"`      // keys of tickets that must be merged first
	Risk       string   `json:"risk"`       // low, medium, high
	Open       []string `json:"open"`       // questions nobody answered; such a ticket is never ready
	Covers     []string `json:"covers"`     // items of brief.in_scope, word for word
}
```

The requirements of a plan have types of their own, beside `plan.Plan`. They are stored in `specs` of the session.
`internal/requirements` lets a model word them, see [below](#writing-the-requirements), and `internal/openspec` writes
[files](#openspec-files) from them. The page shows them, see
[Correcting the requirements](#correcting-the-requirements), their design, and how they cover what the person said, see [Trace](#trace).

```go
package plan

type Spec struct {
	Last         int           `json:"last"` // the highest number given, also to a requirement that is gone
	Requirements []Requirement `json:"requirements"`
	Design       *Design       `json:"design,omitempty"` // see "Writing the design"; without one it is left out of the JSON and of the hash

	Sizes map[string]string `json:"sizes,omitempty"` // key of a ticket -> small, medium, large; left out like Design if there is none
}

type Requirement struct {
	ID        string     `json:"id"`   // R1, given by Go and never given again
	Epic      string     `json:"epic"` // key of the epic
	Name      string     `json:"name"` // unique in the epic
	Kind      string     `json:"kind"` // functional, quality, security, privacy, compatibility, operation
	Text      string     `json:"text"` // with SHALL or MUST, at most 500 characters
	Critical  bool       `json:"critical"`
	From      []int      `json:"from"` // numbers of statements
	Scenarios []Scenario `json:"scenarios"`
	Edited    bool       `json:"edited,omitempty"` // a person corrected it, so no model words it again

	Change    string `json:"change,omitempty"`    // added, modified, removed, renamed; empty means added
	Spec      string `json:"spec,omitempty"`      // folder of the capability in openspec/specs; empty means the epic
	Was       string `json:"was,omitempty"`       // the old name of a renamed one
	Reason    string `json:"reason,omitempty"`    // why it is removed, or why a scenario goes away, which it names
	Migration string `json:"migration,omitempty"` // what takes the place of a removed one
}

type Scenario struct {
	ID    string      `json:"id"` // R1.1
	Name  string      `json:"name"`
	Given []string    `json:"given"`
	When  []string    `json:"when"`
	Then  []string    `json:"then"`
	Of    []Criterion `json:"of"`    // the criteria that it carries
	Test  string      `json:"test"`  // how it is checked
	Plain bool        `json:"plain"` // Go wrote it without a model
}

type Criterion struct{ Ticket, Text string } // JSON: ticket, text; the key of the ticket and the criterion word for word

type Design struct {
	Depth     string           `json:"depth"` // small, normal, deep; Go chooses it
	Parts     []DesignPart     `json:"parts"`
	Decisions []DesignDecision `json:"decisions"`
	NotNeeded []DesignSkip     `json:"not_needed"`
}

type DesignPart struct { // JSON: topic, text, evidence
	Topic, Text string
	Evidence    []string // E1 and so on, in the entry of design_code
}

type DesignDecision struct { // JSON: what, why, alternatives, evidence
	What, Why    string
	Alternatives []string // what was not taken, at least one
	Evidence     []string
}

type DesignSkip struct{ Topic, Why string } // JSON: topic, why; a topic that does not apply
```

- **`plan.Complete(plan, spec)`** returns the specification with a plain requirement for each criterion that no scenario carries, so a
  second run changes nothing. If `plan.Split` understands the criterion, its condition and its result are the steps. Otherwise they are
  WHEN `the ticket "<title>" is checked` and THEN the criterion. A text of more than 500 characters becomes a sentence that points to the
  scenario, where the whole criterion stands. A new number is higher than `last` and than every number that is there.
- **`plan.CheckSpec(plan, spec)`** returns problems like `plan.Check`; `key` is the number of the requirement or the scenario, or the key of
  the ticket. It finds criteria without a scenario, scenarios and requirements without a source, unknown epics, tickets and criteria,
  equal names in one epic, missing scenarios and steps, texts that are too long or have neither SHALL nor MUST, and wrong or doubled
  numbers. The source of a requirement is `of` of its scenarios; an empty `from` is no problem. It also finds an unknown `change`, a change
  without `spec`, a renamed one without `was` and a removed one without `reason` or `migration`. A scenario of a `modified` or `renamed`
  requirement can have no criterion, because it can be one that stays. Whether the target exists is checked by `openspec.Problems`.
  Problems of the design have the key `Design`.
- **`plan.MoveSpec(plan, spec)`** returns the specification for a changed plan. The server calls it whenever the hash of the plan changes, also
  for a plan that is made anew, and drops the entry of the old plan. References to criteria that are gone go away, then requirements
  without any criterion, and `Complete` adds what is new. So a criterion that is reworded and stood alone gets a requirement with a new number;
  all others keep theirs. A scenario that loses its last criterion stays while its requirement has another one, and `CheckSpec` reports it.
  The design stays and gets the depth that the changed plan needs. So do the sizes of the tickets that are still there.
- **`plan.ReplaceSpec(plan, old, next, lastScenarios)`** takes over what a person edited. `last` never falls below a number that was given.
  A requirement or a scenario gets a new number if its own is missing, wrong or doubled, or belonged to one that is gone; the scenarios of a
  requirement with a new number follow it. A requirement that has only plain scenarios and not the mark `edited` goes away if worded ones carry all of
  its criteria and all numbers in its `from`. So no plain one stays beside a worded one for the same criterion. A number above 1,000,000 is refused, unless one that high was given already.
- **`plan.LastScenarios(known, spec)`** adds the scenarios of a specification to the highest numbers known so far. The server keeps the result in
  `last_scenarios` of the session, because a specification does not know the scenarios that were taken out.
- **`plan.HashSpec(spec)`** is the `spec_sha256`.
- **`spec.RequirementsOf(ticket)`** returns the requirements that a ticket builds: those with a scenario that carries one of its criteria.
- **`plan.Split`** is the rule that takes a criterion apart into one condition and one result. `internal/openspec` uses the same one.

`session` imports `plan`; `plan` therefore takes the parts of the brief that it needs as a type of its own, `plan.Input`:
the scope and the open points. `plan.Check` wants each open point word for word in `open` of at least one ticket.

`internal/plan/make` makes the plan: `PlanFor(ctx, provider, sess)` returns a `Result` with the plan, the `problems` that `plan.Check` still
finds and the tickets that score below 85 (`low`). It asks the model once for milestones and epics, once for the tickets of each
epic, and once for a look at the whole (`after`, doubles, gaps). Then `problems` and `low` go back to the model, two repairs at most.
What is left after them is part of the result and no error. The look at the whole and the repairs return only changed tickets and
the keys of removed ones. Milestones and epics are therefore checked before the first ticket is made: a milestone without an epic and
more epics than items of the scope are refused. A small idea has one milestone, because every epic needs one.
`Plan(ctx, provider, brief)` does the same for a brief alone, and `PlanWith(ctx, provider, sess, lessons)` gives every step the texts of the
accepted rules too, see [Rules from results](#rules-from-results).

`plan/make` also changes a plan by an instruction: `Instruct(ctx, provider, session, instruction)` asks the model once and returns
`[]plan.Change`, which nobody stored yet. `InstructFully` does the same and also returns `[]LeftOut`, the wishes that no change fulfils.
`Instruct` uses it.

Every step of both, also the repairs, gets what is known beside the brief:

- **The repo**, if the present repo of the session was read: `repo` in the data has the name, the languages, the facts with their file,
  the text of `AGENTS.md` or else `CLAUDE.md`, number and title of open issues, and the names of files. It has at most 60,000 bytes,
  counted as JSON without indentation. Facts come first, then the rules, and the names last. `left_out` names the parts that are not
  complete. Only when the facts leave too little room for the rules is the text of the rules cut, and `left_out` says that too.
- **The words of the person**, if there are any: each decision has `said` and `who` from `quotes` of the session.
- `repo.md` and `said.md` explain these parts and join the rules only when the part is there. What the repo says about building counts
  as a constraint, and a question that it answers is no open question. Its text stands only in the data, never in the rules.

```go
package plan

type Change struct {
	Kind    string   `json:"kind"`    // add, change, take_out, split
	Key     string   `json:"key"`     // the ticket of the plan; empty for add
	Tickets []Ticket `json:"tickets"` // the new or changed ticket, the parts of a split, none for take_out
	Drops   []string `json:"drops"`   // items of brief.in_scope that are not wanted any more, word for word
	Quote   string   `json:"quote"`   // words of the instruction that name the ticket
}
```

- `plan.Apply` makes the new plan. Every ticket without a change keeps its key and its text. The first part of a split keeps the old
  key, and tickets that waited for it wait for all parts. A ticket that is taken out leaves `after` of the others. An epic or a
  milestone that becomes empty goes away. An item in `drops` moves from `in_scope` to `out_of_scope` once no ticket covers it.
- An answer goes back to the model once if it names an unknown key, gives a new ticket a key that the plan or an issue has, or brings
  a problem of `plan.Check` that the plan did not have. An open point goes away together with the last ticket that asks it:
  taking that change over removes it from `brief.risks` too.
- **What a person edited by hand stays.** Saving a plan notes the keys in `hand_edited`; making a new plan empties it. Such a ticket is
  changed only if `quote` stands word for word in the instruction and shares a word with its key or its title.
- **What was not done is said.** The answer of the model can have `left_out`, a list of `{wish, why}`: the words of the instruction that no
  change fulfils, such as a new epic, and one sentence why. An entry whose `wish` is empty or does not stand word for word in the
  instruction is dropped. The changes stay usable, and the model is not asked again for it.

### Statements

Each entry of the brief has a number in `statements` that is never given to anything else in the same session.

- **Go numbers, not the model.** `Session.NumberStatements` compares the old statements with the new brief after each round, and the
  store does it again at every write, so a change outside of the interview, such as a scope item dropped in the plan, counts too.
  An equal text of the same kind keeps its number; only spaces do not count. A new one gets the number after the highest that was ever
  used. One that left the brief stays in `statements` as `gone`. If the same text comes back later, or moves to another kind, it gets a
  new number.
- **A confirmed assumption is followed.** When an assumption becomes a decision, its new number stands in `followed` under the old one, if the text is the
  same, or if an entry in `replaced` only rewords it: both have the same words in the same order. Only the reason behind
  " Why: ", English articles, the form of "to be", capitals and the signs around a word may differ: one word more or less can change what a sentence says.
  In doubt the old number is only gone, as after a correction. The requirements keep their `from`. `Session.FollowSpec` returns a copy with the numbers that count now, over
  several steps too, for the trace, the decisions without a requirement, the OpenSpec files, the review and improving. `web/requirements.mjs` does the same for the page.
  Improving shows the model the new numbers and stores the old ones where a requirement had them.
- **Confirming asks no model.** "Confirm" and "Confirm all" in the brief send `POST /api/sessions/{id}/assumptions/confirm`. The assumptions become decisions word
  for word, with an entry in `quotes` and one message of the person that names them. What was asked about a refuted one is taken back. "Correct" stays a message of the
  interview, and so does "Confirm" for an assumption without a number in `statements`.
- **Confirmed** are the outcome, both scopes, the constraints and the decisions. The interview refuses an answer in which one of them is
  missing or changed, unless `replaced` has an entry for it: `old`, `new` and `quote`. `quote` stands word for word in the new message
  of the person, and `new` is a text of the new brief, or empty for something that goes away. A statement that is reworded
  this way keeps its number and its `message`. Everything else may change freely; open points have their own rule, see "Modes".
- **An answer under "Still to decide" counts like one in the interview.** `Session.DecideAnswer` makes a decision of an answer that a person gave, with an entry in
  `quotes`, so every step that gets the statements gets it too. It has the answer word for word. The question stands before it if the answer alone says too little, such as
  "Yes.", or if another decision has the same text. `answer_decisions` has its number by the id of the question. When the question is answered again, the decision keeps its
  number and gets the new text. The interview can reword it or take it back like every other decision; the entry stays, so it does not come back. An answer of Ideamill
  stays an assumption. Files without these entries get them when they are read, in the order of the ids and without a model, so reading twice gives the same.
- **Older files** have no `statements`. They get them from the brief when they are read, with `message` -1.

## Models

```go
package llm

type Request struct {
	System string          // rules, written by us
	Prompt string          // data: what the person said, the brief, the plan
	Schema json.RawMessage // JSON Schema of the answer
}

type Provider interface {
	// Complete returns JSON that fits the schema, or an error.
	Complete(ctx context.Context, r Request) (json.RawMessage, error)
}
```

Providers: `claude` (the program Claude Code on this machine, see [reference](reference/claude-cli.md)), `anthropic` (API key),
`openai` (every server with that API, such as Ollama), and `fake` (answers from a file, for tests and for the demo).
`claude` runs without the settings of the person (`WithoutSettings` of `llm.Claude`), so their `CLAUDE.md`, plugins and default model do not
reach a question. The log names the model after the first answer and when it changes, and never holds text of a question or an answer.
`anthropic` calls the Messages API with one forced tool whose `input_schema` is the schema. At status 429 and 529 it waits, at most
one minute each time, and sends the request again at most three times. One question with all its tries has a limit of 5 minutes.
`--llm` accepts `claude`, `anthropic`, `openai` and `fake` and refuses every other name at the start. With `fake`, `--model` is the path of the file:
a JSON array with one answer for each call.
An answer that does not parse or breaks a rule is sent back once with the reason. A second bad answer is an error that the page shows.
The person never saw a refused answer, so the rules in `internal/interview/prompt.md` forbid to mention it, a correction, a name of a field
or the rules themselves in what a person reads.

Two statements that contradict each other come back in `contradictions`: two word-for-word quotes and the title of the question
that settles them. An answer without that question, or with a new decision that rests on one of the quotes, breaks a rule. A decision
names in `who` who said it; the name must occur in the words of the person, and Ideamill writes it into `why`. The checked quote and the
name go into `quotes` of the session, and a decision keeps its quote in later rounds.

### Modes

`session.Mode` says how much Ideamill decides itself. It is read anew for every round, so a change counts from the next answer on.
The model gets it as data in `mode`, and `interview` checks the rules in Go. An answer that breaks one is refused as above.

| Mode | Questions in a round | What Ideamill decides itself |
|---|---|---|
| `guided`, also an empty mode | at most 4 | what it notes as an assumption; no reason needed |
| `assisted` | at most 2 | small things, each a new assumption with an entry in `reasons` |
| `autonomous` | none; only `ready` and `drop`, with problem, outcome and scope | everything else, in the same way |

- **Reasons.** `reasons` has `assumption`, `why` and `topic`. Go adds the reason to the text of the assumption, after " Why: ".
- **What only a person decides** is money, law, personal data and access. In `assisted` and `autonomous` an assumption about them is
  refused, because of its `topic` or of a short list of words in Go. `assisted` asks instead, `autonomous` writes it into `open_points`.
  The list is a second net: it has English and some German words, and cannot find everything.
- **Open points** are stored in `brief.risks` with "Open point: " in front, which only Go writes: after a round, for a refuted assumption, and when a specification is improved. `Brief.OpenPoints()` returns them.
  One that is also a decision or an assumption is refused. Each stays in the interview, in every mode, until an entry in `settled` of its answer
  quotes the new message of the person. Outside of the interview [settling](#settling-the-open-questions) can take one away. In `autonomous` a contradiction names an open point instead of a question.
- No mode publishes without an approval.

### The proposal

A specification also says who needs it, how success is measured, what it depends on, what it changes for what exists, and what was
decided against. An answer of the interview may have these parts in `proposal`; they are stored in `proposal` of the session.

- **A part replaces the stored one only if it has an entry.** An answer without `proposal`, or with an empty part, leaves what is stored.
- **An entry can be taken back** without another in its place. The answer leaves the part empty, and `replaced` names "part: text" with
  an empty `new` and a quote of the new message. An assumption also goes away when the answer has a `proposal` and drops it from
  `brief.assumptions`, unless it became a decision. A part without any entry left is missing again.
- **Proof.** A new entry quotes the person in `said`, or stands in `brief.assumptions` as "part: text". So the rules of the mode for
  assumptions hold for it, and the page lets the person confirm or correct it.
- **Only the view has plain words.** The page shows and reads aloud "needs: Water" as "What it needs: Water". `plainWords` in
  `web/interview.mjs` does that with the table `proposalParts`, at the start of a line, after an opening quotation mark and after the
  starts of the messages of "Confirm" and "Correct". What is stored, what the model gets and the messages of the two buttons keep the name,
  because Go finds the part by it. A test compares the table with `session.ProposalParts()`.
- **Bold words.** Models write `**words**`. `web/bold.mjs` shows them as `strong` elements, made with `textContent`, in the answers and questions of Ideamill, the brief and
  what it understood of feedback. Names of buttons, the live region and the voice get them without stars. Nothing else of Markdown is read, and the person's messages stay as they are.
- **Success can be measured.** `readiness.NotMeasurable` refuses a criterion with a vague word, such as "better" or "fast", unless it
  has a number, a date or an example. The words are English and a net only: a sentence without such a word counts as something to observe.
- **"There is none"** is an answer. It is stored as the only entry of its part, in this wording in every language, and needs no number.
- **One question.** A question names in `asks_for` the parts that it asks for. Two such questions in a round are refused, and so is one
  for a part that has an entry. The question counts in the limit of the mode. That it comes once in the whole talk is a rule of the
  prompt only. In `autonomous` a `ready` answer with a `proposal` must leave no part empty.
- **What is missing** is named by `Session.MissingProposal()`, and by the page below the brief with the same rule. It does not block the plan; without a success criterion no ticket is released.

Prompts are Markdown files in the package that uses them, embedded with `go:embed`.

## Settling the open questions

```go
package settle

func Collect(sess *session.Session) []Open
func Group(sess *session.Session, open []Open) []Open
func Join(v *session.Session, proposals []Proposal)
func Correctable(sess *session.Session, id string) (Open, bool)
func Recommend(ctx context.Context, provider llm.Provider, sess *session.Session, open []Open) ([]Proposal, error)
func Write(ctx context.Context, provider llm.Provider, sess *session.Session, answers []Answer) (plan.Plan, error)
func Close(v *session.Session, answers []Answer)
```

One open question closes the gate for all tickets, so `settleStep` puts each one to the person or settles it with a recommendation.

- **What is collected.** The questions in `open` of the tickets, those that improving added to `questions`, and the open points that improving added to the
  brief. Improving is known by `asked` of the revisions. It also notes there what the interview had left open before, so an open point whose statement has a
  message of the person is one of the interview. A run collects with `CollectAll`, which also has what only the interview asked or left open, so that each question of the card gets
  a recommendation; these are always for the person. Texts that differ only in case, spaces and signs around words are one question with one `id`.
- **The model is asked once** for all of them that have no entry in `recommendations`, and only if there is one. It gets the brief, the plan, the messages of the person and the earlier answers, and of an open point that improving added also
  the title and the first recommendation from `point_notes`. It returns
  for each question whether it is `small` or for the `person`, the question in plain words, a recommended answer and the reason. A number such as R14 or a name such
  as in_scope goes back once, unless the person used it.
- **The same question in other words.** The model may say with `same_as` that a question asks the same as another one of the same request, by its number. Go ignores a number that
  no question has, the question itself, and one that names a third one itself, so there is no chain and no circle. An answer without `same_as` groups nothing. The groups are stored in
  `same_questions` with the recommendations. `Group` makes one question of each: the one that the others name, with its `id` and its recommendation, and with the tickets of all. It is for the
  person if one of them is. Its answer closes all of them in the tickets, the interview and the brief, stands once in `settled`, and can be sent with the `id` of each. A question leaves its group when it is not
  open any more, and when the model is asked about it again. Questions of different requests are not compared, so a new one can join a group only with `again`.
- **Recommendations are stored** in `recommendations` as soon as the model answered, before anything is written into the tickets, so they are still there if that fails. They are used again
  instead of asking the model. At each write of the session an entry goes away whose question is in no ticket, not in `questions` and not in the open points. With `again` the model is asked for all
  open questions, and its answers replace the entries; if it fails, the old ones stay. If the plan or the mode changed while the model worked, the entries whose
  questions are still open are stored, nothing is settled, and the answer is 409.
- **For the person** is what the model calls so or does not sort, what the interview asked or left open, and what has a word about money, law, personal data
  or access in the question or the answer. `settle.ForPerson` has these words: those of `interview.ForPerson`, and words about who may do something.
- **In `autonomous`** the small ones are settled with the recommended answer. The others stay open. **In `guided` and `assisted`** nothing is settled by itself.
- **Writing.** `makeplan.InstructFully` changes the tickets, and `plan.Apply` applies the changes. In each ticket that has the question the entry leaves `open`, and the
  answer stands word for word in `build` or `acceptance`. The answer to a question that no ticket has stands in at least one ticket. Go refuses a lost
  criterion, lost words in `build` or `tests`, another change of a ticket, and more than 7 things to build or 10 criteria, unless the ticket had as many before.
  The reasons go back once.
- **All or nothing.** If the answers cannot be written, the plan and the brief stay, no answer is stored, and the questions stay open.
- **What is stored.** The question leaves the interview and the brief too, and `settled` has the answer and who gave it. One of Ideamill also becomes an assumption of the
  brief with " Why: " and the reason. One of a person becomes a decision of the brief with a number, see [Statements](#statements). The specification moves with the plan, and the approval goes back.
- **A small choice** is an answer that Ideamill gave by itself to a question that the model called small. `Close` notes the text of its assumption in `small_choices`, unless a word of
  `settle.ForPerson` stands in the question, the answer or the reason, or the interview had assumed the same in the same words. It can be changed, but it is not true or false, so the gate does not name it and it costs
  no points. `Session.SmallChoice` has the rule: the assumption still has that text, `settled` still has the answer with `by` `ideamill`, and `checks` has no entry for it. Any entry there means
  that it is about the code that exists, so it counts like every other assumption. `smallChoices` in `web/interview.mjs` is the same rule for the page: the brief shows a choice
  with "Correct" and without "Confirm". The prompt says that a question about what the code that exists does is for the person.
- **Correcting.** An answer of the person to a question that Ideamill settled by itself replaces that answer. In each ticket that has the old answer word for word in `build` or
  `acceptance` the new one takes its place, and the words around it stay. Go refuses a rest of the old one and fewer tests; the wording of the tests in these tickets may change. If no
  ticket has the old answer any more, the new one stands in at least one. `settled` then has the answer with `by` `person`, and the assumption leaves the brief and `small_choices`, because what the person decided is a decision there.
  The same in the interview: when the person corrects a small choice there, its entries in `small_choices` and in `settled` go too, and the words of the person count. `Session.DropCorrectedChoices` takes as
  a correction only that the text left the brief, and that either `replaced` names it with a quote of the message, or the message has the whole answer, as "Correct" writes it, and the brief has a new confirmed entry.
  When the model only rewords the choice, leaves it out or makes a decision of it, `settled` keeps the answer, because the tickets still have it and the person can correct it there.
  An answer of a person is not replaced this way.
- **The page.** `web/settle.mjs` shows all of it below the plan under "Still to decide". It asks for the recommendations after a plan was made and after improving, if something is open,
  and otherwise only when the person presses the button, so opening a session never calls the model. It draws the recommendations from the session, so they are there after loading again; a question without one shows its text of the plan. "Recommend again" sends `again`. Its `openQuestions` counts by the
  rules of `Collect` and `Group`, so `web/writespec.mjs` can say how many questions are open before the specification is written. Beside it stands how many assumptions neither the person nor the code confirmed, without the small choices, with a link to the brief. That does not hold anybody back.

## Reading a repo

`github.NewReaderFromEnv` returns a `Reader`, which cannot write and works without a token for public repos. `Read(ctx, repo)` returns a
`session.RepoContent`: the languages, README, `AGENTS.md` or else `CLAUDE.md`, the names of files and the open issues.

- **At most 200,000 bytes** together, counted as JSON. Each part has a share, so that a long README leaves room for the rest. Names of
  files that describe the repo and files near the top come first, those of other people, such as `vendor`, last.
- **No secrets.** Files that can hold some, such as `.env` and keys, are neither requested nor named. Symlinks are not followed.
- `Read` gets no code. A few files of it are read after the plan, see below. The code is never searched.
- The interview gets the content of the present repo as data in `repo` of the prompt, never in the rules. It returns `facts`, each with
  the file that says it; a fact whose file was not read breaks a rule. Facts are stored only if the session still has the same repo and
  the file still has the text that the model saw.

## Reading the code

```go
package evidence

func Collect(ctx context.Context, provider llm.Provider, reader Reader, sess *session.Session, allowed bool) (session.Code, error)
```

A step of its own after the plan. It asks the model twice, each time with the brief, the plan and the facts as data: first which files
matter, chosen from `names` of the repo and each with a reason, then what the files that were read prove. The requirements and the design use the
evidence, see below; the plan does not.

- **Limits.** `Reader.ReadCode` in `tracker/github` reads at most 12 files and 120,000 bytes, and no file above 40,000 bytes. The first ones
  that the model named win. All are read at the commit that is the newest of the default branch at that moment.
- **Specifications.** `ReadCode` also reads every `openspec/specs/<capability>/spec.md` from the same commit, without a question to the
  model. They have the same limits, 12 files and 120,000 bytes, but of their own, so that they take no room from the code. One that does not fit, or
  whose folder has another name than small letters, digits and hyphens, or that must not be requested, see the next point, stands in `left_out`.
  `Collect` also keeps its name in `specs`, with the reason in `unread`, because the repo has it all the same. If GitHub does not list all files of
  the repo, the folder `openspec/specs/` is listed on its own. `openspec.Parse` takes purpose, requirements and
  scenarios out of them, without HTML comments. A comment in code, or one that does not end where it has to, is text
  and stays. `Collect` keeps these in `specs` of `code`, also when no code file was read.
- **Never requested** is a name that is not in the list, a file that can hold secrets, a symlink, and a file whose ending says that it is
  binary. A file that turns out to be no UTF-8 text goes no further. All of them stand in `left_out` with the reason.
- **Private code needs a yes.** Before the first question to the model, GitHub is asked whether the repo is private. If it is and `allowed` is
  not set for this repo, no model is asked and no file is requested. The page then shows a tick that names `llm_sends_to`.
  `ReadCode` asks again right before it reads. The yes stays stored until the person takes it back.
- **Evidence is checked.** A quote stands word for word in its file and has at most 500 characters; there are at most 30 statements. A wrong
  one goes back to the model once with the others, and a second bad answer is an error. Go gives the numbers, from `E1` on at each
  reading, and computes the line; if the quote stands there more than once, it is the first place.
- **An error of GitHub or of the model** stores nothing, so the plan and the old evidence stay. A result is also dropped if the plan or the
  repo of the session changed meanwhile.
- **Checks of assumptions** rest on files too. `evidence.ProofHashes` reads those again in the same step, and a check becomes `unknown` if the
  SHA-256 of a text is another one or the file is gone.

## Checking the assumptions

```go
package evidence

func CheckAssumptions(ctx context.Context, provider llm.Provider, reader Reader, sess *session.Session, allowed bool) (map[string]session.Check, error)
```

A step of its own after reading the code. The model says of each assumption in the brief whether it is technical and whether the code
confirms or refutes it. One that is not technical, such as one about the market, gets no entry in `checks`. An assumption about something that
the plan creates is a choice and not technical: only what exists already can be confirmed or refuted by the code.

- **The files** in `code` are read again, and after them those on which the present checks rest, in as many readings as the limits of
  `ReadCode` need, so that no check lapses for lack of room. The model is asked once. If it names more files out of
  `names`, the first 6 are read, with the limits of `ReadCode` for that reading, and it is asked once more, for the last time.
- **Only a quote counts.** Go makes `confirmed` and `refuted` to `unknown` if no quote stands word for word in a file that was read. That is
  no error and goes back to nobody. An assumption that the model leaves out is `unknown` too.
- **Without code nothing fails.** If the repo is private and not allowed, is on GitLab or in Jira, or if there is no repo or no names of
  files, the model gets no code and only sorts the assumptions. All technical ones are `unknown`.
- **Critical** is an assumption on which a ticket with the risk `high` rests, which the model names and Go checks, or one that is in `from` of a
  critical requirement or of one with a scenario of such a ticket. Storing requirements later can set it, too, and never takes it back.
- **A refuted one** becomes one question in `questions` with file and line, or in the mode `autonomous` one open point in `brief.risks`. Both
  hold what the model says about the code and not the quote. A second run with the same result adds nothing.
  When a later run or a new reading of the code leaves the assumption `confirmed` or `unknown`, or when the person confirms it, the question or the open point is taken back.
  The plan stays as it is, also where a ticket repeats the open point.
- **An entry lapses.** It leaves with its statement, also when that is reworded, and becomes `unknown` when the session gets another repo;
  the store looks after both at every write.

## Writing the requirements

```go
package requirements

func Write(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Spec, error)
func WriteAll(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Spec, map[string]session.NoRequirement, error)
func WriteWithDetails(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Spec, map[string]session.NoRequirement, map[string]session.Detail, error)
```

A step of its own after the plan. The model words the acceptance criteria as requirements with scenarios. It is asked once for each epic
that has a criterion without a scenario or with only a plain one, or a requirement that a new answer can change, and gets the tickets of the epic, these criteria, the statements with
their numbers, the evidence and the names and texts of the requirements that exist in the plan, all as data. If the repo has specifications, it also gets
their requirements in `existing`, and says in `change` what happens to one of them.

- **Nothing is lost, nothing is invented.** An answer goes back once with the reasons of `plan.CheckSpec` if it leaves out a criterion or
  names one that does not exist. A criterion that was not asked for, a statement that does not exist or is gone, an unknown kind and a missing
  name are refused too. Problems of requirements that were there before refuse nothing.
- **After the second answer** each requirement without a problem is used, and `plan.Complete` makes a plain one for every criterion that is
  left. `Write` returns a complete specification also with an error. The server stores it after an error of the model or at the time limit, and not if the call was
  cancelled.
- **A second run** changes only criteria that are missing or plain, and what a new answer changes, see below. A requirement with the mark `edited` stays as it is, also with a plain
  scenario, and the model is not asked for its criteria. All others keep their words and their number. The new requirement gets a
  new number from `plan.ReplaceSpec`, and the one of the plain requirement that it replaces is never given again.
- **A new answer corrects requirements.** `Session.NewAnswers` returns the decisions in `answer_decisions` whose text is not `used` yet. While there is one, the model is
  also asked about each epic with a requirement that no person edited, even if no criterion is open. These statements have `new_answer`, and the requirements that may change
  have `correctable` and their scenarios. The list `corrected` of the answer has requirements by `id` that say something else than the answer, or that say the same
  and do not name it. Go keeps the number, the epic and the kind, and checks the rest as for a new one. It also refuses one that a person edited, one of another epic, one that does not name a
  new answer in `from`, and a lost or added criterion. An answer without the list is accepted. `specStep` notes the texts as `used` only if the model answered without an
  error, so after a failure the next run asks again.
- **Critical** is what the model calls so, and in any case a requirement of the kind `security` or `privacy`, or one that names the outcome or a
  confirmed decision in `from`.
- **Sizes** of all tickets of the epic come with the same answer and stand in `sizes`. A size that is missing or unknown refuses nothing, and
  the ticket keeps the one that it had. An epic without an open criterion keeps its sizes.
- **Decisions without a requirement.** The same answer can have `no_requirement`: the number of a decision that is not about what the program does,
  and one sentence why. `WriteAll` returns these entries, and the server stores them in `no_requirement` of the session, also beside an equal specification.
  Go leaves out an entry for a statement of another kind, without a reason, or for a statement that a requirement names. An answer without the list is
  accepted. An entry belongs to the text of the decision: the store drops it when that changes, and when a requirement of the present plan names the statement.
- **A person decides.** `web/norequirement.mjs` lists these decisions below the requirements. The button "It needs a requirement" sets `needed`, so the
  gap counts again. The model is told so, and Go refuses a new entry for it as long as the decision has the same text.
- **Careful details.** Nobody says in an interview that signs of HTML in a name are shown as plain text. So the same answer, and one of
  [improving](#improving-a-specification), can have `details`: a requirement with an empty `from`, the number of the confirmed statement that it protects, and one
  plain sentence why. A new requirement has no number yet, so the entry names it by its place in the answer, counted from 1, and an old one by its
  number. Go stores the final number, also if other entries of the answer were left out. `WriteWithDetails` returns the entries, and the server stores them
  in `details` of the session, also beside an equal specification. What is no such entry is left out and refuses no answer.
- **What counts.** `Session.CarefulDetails` returns an entry only if the requirement has the same text and no source, the statement is confirmed and in the
  brief, and there is a reason. Otherwise the gap is there, and the store drops the entry. What a person can see and decide, such as a new button or a new
  limit, may not be in the list: the rules say so, and the [review](#another-look-at-the-specification) can object.
- **A person refuses.** `web/details.mjs` lists these requirements below the others under "Added by Ideamill". The button "Nobody needs this" sets `refused`, so the
  gap counts again. The model is told so, and Go refuses a new entry for the same number, and for the same text with another number.
- **Evidence and specifications of a private repo** go to the model only while `allowed` is set for it.
- **Existing requirements** are in the same one question for the epic, those that share the most words with it first, at most 60,000 bytes.
  One that a requirement of the plan changes already is not offered again. `existing.md` and the fields for a change join the rules and the schema only then.
- **Go checks the change.** The target exists by its exact name, an added or new name does not exist, and a scenario that goes away is named in
  `reason`. A scenario that is not as before names a criterion. Otherwise the answer goes back once, as above.
- **What stays is copied by Go**, not by the model: a scenario with an old name and without steps gets the old steps, and an empty text the old text
  with its paragraphs and lists. The text of a `modified` requirement can have 500 characters all the same, because `openspec` refuses a longer one.
- **An unread specification** is not in the question. A change of it goes back. New requirements of an epic with its name stay as the model
  words them, and the export refuses them.

The button "Write the specification" below the plan runs the list `steps` of `web/writespec.mjs` and says which step runs: first "read the
code", unless there is nothing to read or it was read already, then "assumptions", unless the brief has none, then "requirements", then
"technical design", then "another look at the whole", see [below](#another-look-at-the-specification), and last "improve the specification", see
[below](#improving-a-specification), which stands behind `steps` in the list of `startWriteSpec`. After a problem in one of the first two
the next step still runs; an error in the requirements ends the list. A later part is one more entry in the list.

## Parts of this idea

Below the name of an idea stands a `nav` with one link for each part that is shown. `web/parts.mjs` makes it from the table `partNames`, which has the parts in the
order of the page. A new part gets an entry there, and its title an id that ends with `-title` and `tabindex="-1"`.

- **It follows the page.** The parts are shown and hidden by their own modules, often after an answer of the server. So the list watches their attribute `hidden`. The links
  of hidden parts are hidden and not removed, so that the focus stays. If its link or its part goes away, the nearest one that is left gets it.
- **A link** is a `makeLink` of `web/quality.mjs`: it opens what is folded around the title, brings the title to the top and gives it the focus. The address stays.
- **It stays in reach.** The list and the line of `web/step.mjs` share the bar `#bar`, which sticks to the top of the window. `parts.mjs` measures its height into
  `--bar`, and `scroll-padding-top` in `web/app.css` keeps titles and fields with the focus below it. Up to a width of 60rem the list is one line that opens with a button.

## Correcting the requirements

Below the plan `web/requirements.mjs` shows the requirements of each epic: number, name, text, kind, whether it is critical, the scenarios with
their steps, the statements in `from` and the criteria in `of`. What `plan.CheckSpec` finds stands beside the requirement or the scenario
with that number, and what concerns none of them above the list.

- **Folded.** All of it is one line with the number of requirements. It opens with a click, by a link into it, for a new problem, except one of the design, and for work that is not
  saved. With such work it cannot be folded. Nothing but the person folds it again until they leave the idea. A reason under "Quality" leads to its requirement or scenario.
- **Edits.** A person changes names, texts and steps, and adds and takes out steps. `PUT /spec` stores them, also with problems. The page sets
  `edited` on each requirement that it changed, and the server keeps a mark that is stored, also if a call leaves it out. Blank steps of such a requirement
  are not sent. A `modified` requirement with another name becomes `renamed`; the name of a `removed` one cannot be changed.
- **Taking out** a requirement needs a reason. The page first names the criteria that no other requirement carries. After saving,
  `plan.ReplaceSpec` gives each of them a plain scenario in a requirement with a new number, and the next run of the model words it. The reason and the criteria
  stay in `taken_out` of the session.
- **Unsaved edits** stay until they are saved or dropped. If the stored requirements changed meanwhile, saving is refused.

## Writing the design

```go
package design // internal/design

func Write(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Design, session.DesignCode, error)
```

A step of its own after the requirements. The model gets the brief, the tickets, the requirements, the evidence and the design that is there
already, if any, and is asked once.

- **Go chooses the depth.** `plan.DepthOf` says `deep` for a ticket of high risk or a requirement of the kind `security`, `privacy` or
  `operation`, `small` for at most 3 tickets that all have a low risk, and otherwise `normal`.

| Depth | Topics that the design needs |
|---|---|
| `small` | `current_state`, `proposed_architecture` |
| `normal` | also `components`, `contracts`, `failures`, `compatibility` |
| `deep` | also `data_and_states`, `security_and_privacy`, `performance_and_reliability`, `migration`, `rollback`, `observability` |

- **A topic that does not apply** stands in `not_needed` with a reason. The two topics of `small` always apply. Topics that the depth does not
  need are taken out of the answer.
- **An answer goes back once** if a needed topic is missing, if a decision has no reason or no alternative, or if it names evidence that does
  not exist. After a second bad answer nothing is stored. `plan.CheckDesign` and `plan.CheckDesignEvidence` hold these rules.
- **The current state needs evidence**, and so does every other part or decision that names a file that was read. That is a net only: a
  statement about the code without the name of a file is not found. If there is no evidence, Go writes the current state itself: there is no
  repo, the code was not read, or nothing in it matters.
- **`design_code`** keeps repo, commit and evidence that the design was written with, so its links stay right when the code is read again. It
  moves with the plan, like the entry in `specs`.
- **Evidence of a private repo** goes to the model only while `allowed` is set for it.
- **The old design** goes to the model only if two repos are open: the present repo and the one that `design_code` names for this plan. A repo
  is closed if its entry in `code` is private and not allowed. A repo that `design_code` names and that has no entry in `code` counts as closed
  too, because nobody can tell whether it is private. If `design_code` names no repo, the design rests on no code and only the present repo
  counts. The stored design stays as it is; it is only left out of the question.
- **Edits stay.** The page runs the step only if there is no design, if it has a problem, or if it was written or edited for an older plan. The model
  is told to keep the words of the old design that still fit. A person edits the texts on the page; `PUT /spec` stores them, also with problems.

## Trace

```go
package trace

func Of(sess *session.Session) Trace // links, gaps, needed, covered
```

`Of` in `internal/trace` follows each statement: `from` of a requirement, its scenarios, `of` and `test` of a scenario, and the issue of the ticket. It asks no
model and stores nothing. `quality.Ready` refuses a release because of a critical gap, see below. Without a plan or its specification both lists are empty.

- **A link** has `statement`, `requirement`, `scenario`, `ticket`, `test` and `issue`, and is one path as far as it goes; what is missing is
  empty. A requirement without a known statement and a ticket that no scenario names have links of their own.
- **`needed`** counts the confirmed statements in the brief that need a requirement: the outcome, the scope, the constraints and the
  decisions. A decision in `no_requirement` of the session does not count, see [Writing the requirements](#writing-the-requirements).
  **`covered`** counts those that lead to a ticket and a test on one path.
- **A gap** has `kind`, `numbers`, `text`, which says what to do, and `critical`: it touches a critical requirement, the outcome or a decision.

| Kind | Means |
|---|---|
| `not_specified` | a statement that needs a requirement has none |
| `not_built` | a requirement leads to no ticket of the plan. Its missing criteria and tickets are no further gaps |
| `not_tested` | a scenario has an empty `test`, as every plain one has |
| `without_source` | a requirement with an empty `from` that is no careful detail in `details` of the session, a scenario without a criterion, or a ticket or criterion that no scenario carries. `plan.CheckSpec` does not mind an empty `from` |
| `unknown` | a requirement names a statement that is missing, or gone without a decision in `followed`, a scenario a missing ticket or criterion, or an issue belongs to a key that the plan does not have |
| `double` | requirements have the same words apart from capital letters and spaces, or carry the same criterion |
| `not_published` | a ticket has no issue; only in the stage `published`, and not if a person left the ticket to an old issue |

The page shows below the plan how many statements are covered, and the gaps. It asks again when something changed that the trace is made from.

## Quality of a specification

```go
package quality

func Load(path string) (Rubric, error) // the embedded rubric for an empty path
func Check(input Input, rubric Rubric, findings []Finding) Report
func Ready(sess *session.Session, rubric *Rubric) []Reason // every reason against a release, as place and text
func MandatoryChecks(sess *session.Session, rubric *Rubric) []Mandatory // name, text, ok, reasons

type Input struct{ Session *session.Session } // its present plan with the specification of that plan

type Finding struct { // JSON: small letters
	Category, Severity string
	Place              string // S1, R1, R1.1, the key of a ticket, a file, or a part such as Brief
	Evidence           string // what stands there
	Wrong, Write       string // what is wrong, and what to write instead
	Lost               int    // set by Check
	Waits              bool   // set by Check: an open question came from it, so it costs nothing
}

type Report struct { // JSON: small letters
	Score, Threshold int
	Categories       []Category // name, points, of, counted
	Findings         []Finding  // the worst first
	Failed           []string   // what is wrong according to each blocker
}
```

`Check` in `internal/quality` scores the whole from 0 to 100. It asks no model and stores nothing. `findings` are further
ones beside those that Go makes, which are those of the [review](#another-look-at-the-specification); their `Lost` and `Waits` are ignored, so no number of a model counts. The score of a single ticket is that of
`readiness` and stays apart.

- **Every lost point has a finding.** The worst findings take their points first, and a category never goes below 0. A finding that comes when
  nothing is left has `lost` 0. All `lost` together are 100 minus the score.
- **A finding that waits** has `waits` true and `lost` 0: improving asked the person about it, and the question costs the points while it is open. Such a
  question stands in `asked` of the newest revision with the same place and the same quote, or without a quote with the same subject, and is open as long as it is a question of the
  interview or an open point of the brief. After the answer the finding costs its points again if it is still there. `GET /quality`, the gate, the
  comparison of revisions while improving and `reports` count this way. Only `report.score` of an entry in `revisions` goes on counting these findings too.
- **The repo.** Without a repo the category `repository` is not counted, and the points of the others are scaled to whole numbers that add up to
  100; what a finding costs is not scaled. A repo that is named and was not read counts with 0 points. This includes every project on GitLab
  and in Jira.
- **A new repo** counts like none while `RepoIsNew` of the session holds: Ideamill created it, and nothing else is known in it. That ends when `code` has
  another commit than `created_repos`, or when `repos` has a file that Ideamill did not write or another README. Then the code has to be read as in every
  repo. A session of an older version has no entry in `created_repos`. If its creation was finished, nothing in it tells who created the repo, and the repo has
  to be read. If it was not finished, the repo is new while `new_repos` has it with an `id` and a `commit` and nothing was read there. An `id` alone is
  not enough: a creation also stops because somebody else wrote into the repo. When it finds such a commit, `commit` leaves `new_repos`.
  This is worked out at each call and not stored. The page names the new repo as the reason why the category is not counted.
- **The rubric** is `internal/quality/rubric.json`, or the file of `--rubric`. `points` has the points of each category, together 100, and one
  that is left out has none. `deductions` has a whole number or `"all"` for each severity: `blocker` `"all"`, `major` 4, `minor` 1.
  `threshold` is 90; below it no ticket is released.

| Category | Points | Findings from Go |
|---|---|---|
| `intent` | 15 | no outcome (blocker), problem, users, needs or success criterion; one that cannot be measured; an open question of the interview |
| `scope` | 10 | nothing in scope (blocker) or out of scope; no dependencies or impact; an open point |
| `repository` | 10 | the repo (blocker) or its code was not read; the design says something about a file that was read, or about the current state, without evidence that exists. Nothing of this for a new repo |
| `design` | 15 | no design (blocker); what `plan.CheckDesign` finds, such as a missing topic; no alternatives |
| `specification` | 20 | no valid files of OpenSpec (blocker); what `plan.CheckSpec` finds; a plain scenario; the gaps `not_specified` and `double` |
| `acceptance` | 15 | no scenario at all (blocker); a vague criterion; the gap `not_tested` |
| `tasks` | 10 | no ticket (blocker); a ticket below 85; an open question of a ticket; the gap `not_built` |
| `trace` | 5 | no requirement (blocker); the gaps `without_source`, `unknown` and `not_published` |

- **An assumption** costs points until it is confirmed, in the category where it is used: that of the part of the proposal that it stands for,
  else `specification` if a requirement names it, else `design`. Unknown is minor and refuted is major; a critical one is one step worse. One
  without an entry in `checks` is minor too, because nobody confirmed it. A small choice of Ideamill costs nothing, see "Settling the open questions".
- **A topic that is not needed** and has a reason neither earns nor costs.
- **One fault is one finding** where two checks see the same: a broken link is left to the trace, an open point or a question of the interview is not counted again in the
  tickets that repeat it, nor in their points, whatever the case, spaces and signs, the questions of one group in `same_questions` are one finding, and a refuted assumption not again as the question that it became.

The page shows score, mandatory checks, categories and findings below the coverage, in the order of the server.

### Mandatory checks

`quality.Ready` decides whether a factory may get tickets of the plan. The score is one of its checks and never outweighs another one, and there
is no switch to go around it. It asks no model and stores nothing.

| Check | Fails if |
|---|---|
| `specification` | the plan has no specification. `score`, `requirements`, `scenarios`, `trace` and `files` are left out then |
| `score` | the score, with the findings of the present review as in `GET /quality`, is below the threshold, or there is no rubric that can be used |
| `requirements` | a critical requirement has no text or no scenario, or the trace has the gap `not_specified`, critical or not. One that is removed needs no text, but a scenario that leads to its ticket |
| `scenarios` | a scenario of a critical requirement has no `when`, `then` or `test`, or is plain. Steps that stay as they stand in the repo count |
| `success` | there is no success criterion. "There is none" is no criterion |
| `open` | a question of the interview, an open point of the brief or a question in `open` of a ticket is left. Those of one group in `same_questions` are one reason |
| `assumptions` | a critical assumption is refuted or unknown. One that was not compared with the code is unknown, and critical if a critical requirement or a ticket of high risk rests on it. A small choice of Ideamill is not named |
| `trace` | there is another critical gap. A scenario of a changed requirement that stays with its name and steps as it stands in the repo needs no criterion, a new or changed one does |
| `plan` | `plan.Check` finds a problem, so the order of the tickets is not sure |
| `files` | no OpenSpec files can be made that pass their check |
| `review` | the specification was changed after its review, see [below](#another-look-at-the-specification). It is listed only while no other check fails; `quality.Ready` always names the reason |

A requirement is critical as in the trace: it is called so, or rests on the outcome or a decision. A blocker of the score is not a mandatory
check by itself: it stops a release through the score or through one of these checks.

- **`server.Run` always turns the gate on.** A server that a test makes with `newServer` is without it, because older tests release plans
  without a specification.
- **Publishing** without a ready specification stays possible. The answer has a `warning` with the reasons, and the page shows it.
- **A draft** can be exported, see [OpenSpec files](#openspec-files).
- **The page** shows each check with yes or no and a link that scrolls to the place. It does not change the address, because the part behind the
  `#` opens sessions.

### Another look at the specification

```go
package review // internal/quality/review

func Review(ctx context.Context, provider llm.Provider, sess *session.Session, known []quality.Finding) ([]session.ReviewFinding, error)
func WithPlainQuestions(ctx context.Context, provider llm.Provider, sess *session.Session, known []quality.Finding) ([]session.ReviewFinding, map[string]session.PlainQuestion, error)
func ForQuality(review session.Review) []quality.Finding
```

The step after the design. One call of the model with rules of its own (`review.md`) looks for what Go cannot see: wishes that no
requirement has, contradictions, doubles in other words, scenarios that do not test their requirement, missing failures and limits, designs
that do not fit the evidence, and tickets that are too large. It corrects nothing and stays apart from the look at the whole in `plan/make`.

- **The reviewer is independent.** It gets the messages of the person, the statements that are in the brief, the evidence, the finished
  OpenSpec files and the list of places. It gets no message of Ideamill, no rules of another step, no score, no rubric and no finding of Go.
- **It can object** to a decision without a requirement: `no_requirement` has each with its reason. It can object to a careful detail too: `details` has
  each with the statement and the reason. An objection is a finding like every other one.
- **No number of the model counts.** A score in the answer has no field and is lost. `quality.Check` takes the points for a finding as the
  rubric says.
- **Go drops a finding** if `quote` or `against` does not stand word for word in one of the texts that the reviewer got, if its place does not
  exist, if its category or severity is unknown, or if it does not say what is wrong and what to write. Breaks of lines do not count, nor do the
  signs that the files put before Markdown and HTML. It costs nothing, and the model is not asked again because of it.
- **A repetition goes too**: a finding in the same category and at the same place as one of Go, if one of the two texts is a part of the other,
  or if Go says of a statement that no requirement comes from it. A finding with `against` is never a repetition of one of Go, because Go sees no contradictions.
- **A `blocker`** needs a quote of the person or of a critical requirement; otherwise it counts as `major`. At most 20 findings stay, the worst first.
- **Plain words.** A finding that is put to the person can have `plain_title` and `plain_answer`, which `review.md` wants without numbers such as R14, keys of
  tickets, SHALL and orders such as "Add a requirement". They are not in `required`. If both are filled, `WithPlainQuestions` returns them beside the findings,
  and they are stored in `plain_questions`. `Review` is the same call without them.
- **Findings lapse.** `reviews` has them by `spec_sha256`, each with its `plan_sha256`. `Session.PresentReview` returns them only if both are the
  present ones. If a person takes a change back, they count again.
- **A change after the review** makes the score worth nothing, because the findings are not in it. `Session.ReviewOutdated` is true if `reviews` has an
  entry, but none under the hash of the present specification. It is false if nothing was ever reviewed, or if the entry belongs to another plan.
  `review_outdated` of `GET /quality` says it. The specification is not ready then: no factory gets a ticket, and an export is a draft. The plan can still be
  approved. The page says so beside the score and beside the approval, and its button "Review again" runs the review alone, with `POST /review`.
- **Code of a private repo** that is not allowed any more is left out, with the design that rests on it, its evidence, the places in `design.md` and
  the requirements that change what the repo has. Each proof of an assumption counts by its own repo, not by the present one. The reviewer is told so.
- **Another model** of the same provider can review, see `--review-model` under [Settings](#settings).

A finding stands among the reasons for lost points: the quotes as evidence, and the question at the end of what to write.

### Improving a specification

```go
package loop // internal/quality/loop

func Run(ctx context.Context, sess *session.Session, settings Settings) (*Result, error)
```

The last step behind "Write the specification", and alone behind the button "Improve the specification". It checks and reviews, stops or improves,
and checks again, on a copy of the session. At the end the server stores the best revision in one write: plan, specification, design code, review,
questions, an entry in `revisions`, and one or two in `reports`, see [below](#comparing-revisions). A plan or a specification that a person saved meanwhile wins, and then nothing is stored.
Nothing is stored either if a statement was confirmed meanwhile and the result takes it out of a text in which it stood word for word:
`loop.CheckConfirmed` compares each requirement, ticket and entry of the design. The answer is 409, and improving can be started again.

| `stop` | Improving ended because |
|---|---|
| `passed` | the threshold is reached and no mandatory check fails |
| `questions` | nothing is left that the model may correct: the rest is a question for the person, or stands in the brief or in a text that they corrected |
| `limit` | `--spec-rounds` improvements were tried |
| `no_gain` | the last improvement was not better, changed nothing, or was refused as a whole; then `refused` says so |
| `stopped` | the person stopped it, or the program ended |
| `failed` | the model gave no answer, or was too slow |

The answer of the call says `off` if `--spec-rounds` is 0: then no model is asked and nothing is stored.

- **Better** is a revision with fewer failed mandatory checks, then one with a higher score. Of two equal ones the older stays. Both are judged with the
  same open questions, and a finding for which one of them was asked costs nothing beside it, so a question makes no revision worse.
- **A review that is there** for the present plan and specification is used, so the step before is not repeated. It is made anew if the person answered a question
  since, or if code of a private repo is closed now.
- **An improvement** is one question to the model of `--model` with the findings (`improve.md`). It returns only changed requirements, entries of the design and tickets, and
  Go copies everything else: kind, epic, risk, order, `open` and `covers` stay. It can add a requirement, a scenario or a criterion, but no ticket.
- **Taking out doubles.** The optional list `take_out` of the answer names requirements and scenarios that say the same as another one, each as `{id, stays}` with the number
  of the one that stays: a requirement for a requirement, a scenario for a scenario. Go accepts an entry only if another scenario still names each of its criteria, if the
  requirement that stays has each number in `from` of the one that goes, if neither of the two has `edited`, and if the one that stays is not taken out too. A confirmed
  statement that stood there word for word has to stand in what stays. A requirement that changes what the repo has is not taken out. The one that stays becomes critical if the other one was.
  With the best revision each requirement that went away is noted in `taken_out` of the session with its criteria, and the one that stays as the reason.
- **Every scenario names a criterion** in `of`, also a new one of an old requirement. `improve.md` says so. If no criterion fits and the ticket is full, the model leaves the finding.
- **Go refuses an improvement**, and sends it back once with the reasons, if it
  - takes a confirmed statement out of a text in which it stands word for word, or its number out of `from`,
  - changes a requirement with `edited`, a ticket in `hand_edited`, or an entry of the design that has one of its texts in `design_edits`,
  - loses a number, or has one that stands nowhere else; only an example in a condition or a test can have a new one,
  - loses or rewords an acceptance criterion, loses a scenario that `take_out` does not name, or leaves a criterion without a scenario,
  - takes something out against the rules above,
  - gives a ticket more than 7 things to build or 10 criteria, the limits of `readiness`, unless it had as many or more before,
  - brings a problem of form that was not there before.
- **What stays of a second refused answer.** Go leaves out only what the reasons name (`refused.go`): a scenario without a criterion, where one that existed before gets its old
  words back, or else the whole changed requirement, ticket, entry of the design or of `take_out`, or question. The rest is checked once more as a whole by the same rules. If it
  passes, it goes to the review like every improvement. A question that is left is put to the person, also if no change is left beside it. If nothing is left, or the rest is refused too, for instance because it needs what was left out, the whole improvement is refused.
- **`refused`** is one sentence for the person, such as "Ideamill could not use 3 of 9 changes, because they did not fit the rules for a specification." It counts the changes of all
  improvements of the run. If the last one was refused as a whole, it says that instead. It is empty if nothing was refused, and also if the run ended with `no_gain` after an
  improvement of which nothing was refused. The session keeps it in `refused` beside the entry in `revisions`, and it leaves with that entry or with the next run for the same specification
  of which nothing was refused. The page and the chat of Quick start show it in place of "brought nothing better", and behind every other reason.
- **`design_edits`** is written by `PUT /spec` for each entry of the design that it changes, before the design is stored. A text counts only while the design has exactly these words.
  The older texts that still stand in a design of the session are kept, so a save that is refused takes no protection away.
- **A question** comes from a finding with `asks`, from a finding about the brief, or from the model that improves. It has a recommendation and goes into `questions`, where at
  most 4 (guided) or 2 (assisted) are open at once. In `autonomous` it becomes an open point of the brief, which has only its text.
  The title and the recommendation go into `point_notes`, by the `id` that settling gives the text. At each write of the session an entry goes away whose text is no open point any more.
  The brief changes in no other way.
- **Words of a question.** If `plain_questions` has the finding, the question shows that title and that answer, and neither `wrong` nor `write`. Its text is `asks`, or for a
  finding about the brief without `asks` the title as a question. Without an entry the title is `wrong` and the recommendation is `write`. `improve.md` wants plain words too.
  Both prompts want a question that can be understood by itself: it names the thing that it is about, does not begin with a word such as "this", and has no numbers of tasks such as 2.1.
- **What the model gets of it.** While a question is open, the model that improves gets only its text. After the answer it gets the finding with place, quote, `asks` and
  `write`, which is a proposal and counts only as far as the answer agrees.
- **Never twice.** `asked` of the newest revision has every question so far. One with the same text is not asked again, nor one at the same place that says the same in other words
  or is about the same quote, or, as the reasons of a check have no quote, about the same finding. Two questions are different if they ask for something else (who, when, how often), name another action (read, delete), or if each names a thing that the other
  does not while the rest is the same. Before that `improve.md` tells the model to compare its question with `open_questions` in meaning, and not only in words.
- **After an answer** in the interview the next run makes at most one improvement. It does not begin by itself: the person presses one of the two buttons.
  If they stop it before its review is there, this counts for the run after it.
- **The approval** goes back only if the plan or the specification is another one now. Nothing is approved or published.
- **Careful details** travel with the best revision, see [Writing the requirements](#writing-the-requirements). An improvement that only adds some is another revision,
  which is reviewed and compared, although `spec_sha256` is the same. The approval stays then, because the approved texts do.
- **Code of a private repo** that is closed is left out, with the design that rests on it and the requirements that change what the repo has.
- **The button** "Improve the specification" shows only if the present plan has a specification; one of an earlier plan does not count. The page
  gets the hash of the plan from `GET /readiness`. Until it has it the button can be there, and a click then says that the plan has no specification.
- **The page** asks every 2 seconds for the round and the number of calls, and has a button that stops. It shows why the last run ended as long as the
  specification is the same.

### Comparing revisions

`reports` has how good a revision was: the time, both hashes, the specification, score, threshold, failed checks, the points of each category and the
findings. Each run of improving stores one of the revision that it started from, with its first review, and one of the best revision if the plan or the
specification is another one then. Both are judged at the end with the same open questions. The key is a SHA-256 over `plan_sha256` and
`spec_sha256`, because an improvement can change only a ticket. A report with a review (`reviewed`) is not replaced by one without. The newest 40 stay.
`revisions` is something else: it has one entry for each run, with the questions that were asked, and no points of the categories. Runs of older versions
left no reports, so the page does not list them.

`compare.Reports(a, b)` in `internal/quality/compare` computes the difference from a to b without a model:

- **Points**: the score and each category, before, after and the change.
- **Findings** belong together if they have the same category and place, because a model words the same gap in another way each time. Of several at one
  place, equal ones are paired first; only the surplus is gone or new.
- **Requirements** belong together by their number. One with the same number and anything else different is changed, and never removed and added; `parts` names what is different.
- **The design** is compared by its entries, each with a `kind`: `part`, `decision` or `not_needed`, a topic that does not apply. Parts and topics belong
  together by their topic. A decision has no number: it is paired by what was decided, then by its reason, then by its alternatives. If as many are left in
  both revisions, they are paired in their order, so that a reworded one shows its old and its new text. The order and the depth, which Go chooses, do not count.

Below the quality `web/revisions.mjs` shows the points of all revisions as a table, the newest first. Opening one shows the difference to the one before.
With one revision it says that there is nothing to compare, and a session without reports has no such section and asks for nothing.

## New repo

```go
package tracker

func CreateRepo(ctx context.Context, client NewRepoClient, s Session, r NewRepoRequest) (NewRepoResult, error)
```

For an approved plan of a session without a repo, a person can create one on GitHub: owner, name, private (the default) or public, and a
licence. The page shows the full name and who can read it, and sends the call only after a confirmation. Then the plan is published as usual.
In a Quick start the button of the card is this confirmation, see "The roadmap and one yes".

- **Refused before any call** unless exactly this plan is approved, and if the session has a repo, issues or another new repo that is not
  finished. A plan of which no OpenSpec files can be made is refused too. Publishing, releasing and this exclude each other for a session.
- **The owner.** If it is the owner of the token, the repo becomes theirs. Every other owner is taken for an organisation.
- **Two commits.** GitHub makes the first one, with the licence. Ideamill adds one on top, never with force: `README.md` from the brief,
  `docs/roadmap.md` from the plan, and the OpenSpec files, which the server passes on because `tracker` does not import `openspec`.
- **Created once.** What was confirmed is in `new_repos` before the repo is created, and the `id` of the repo is there before the next call.
  After an error the same call goes on. When everything is there, the repo becomes `repo` of the session and leaves `new_repos`.
- **What stands in it is known.** The same write gives the repo an entry in `repos` with the names of the files, and one in `created_repos` with the commit,
  the names and the hash of the README. No model is asked, and neither entry has the text of a file or a token. So the score stays as it was, see
  [Quality of a specification](#quality-of-a-specification). A creation that stopped halfway has neither entry.
- **No repo of somebody else.** A name that exists is refused, and nothing changes. If the answer to the creation got lost, a repo with that
  name is only taken when its description ends with the id of the session. Later the `id` has to be the same.
- **Work of people stays.** If the default branch has a commit that is neither the first one nor from the session, nothing is written.
  No text goes into a repo that should be private and is public.
- Code, CI and settings of the repo are not touched. The calls were not tried on the real GitHub yet.

## Publishing

```go
package tracker

func Publish(ctx context.Context, client Client, s Session, dryRun bool) (Result, error)

type Session struct {
	Store *session.Store
	ID    string
}
```

`Client` is the interface that `*github.Client`, `*gitlab.Client` and `*jira.Client` share. The types and kinds of errors in it are in `tracker/issue`, which
imports nothing of Ideamill. `Publish` works in this order: labels, epics, tickets in the waves of
`plan.Order`, sub-issues, "blocked by", and at the end the stage `published`.

- **Refused before any call**, unless the stage is `approved` or `published` and the hash of the present plan is in `approvals`. Also
  refused when stored issues belong to another repo, or while the same session is being published. If the plan or the repo changes
  while `Publish` runs, the stage stays as it is and `ErrChanged` comes back.
- **Exactly once.** Every issue ends with the line `<!-- ideamill:<session>:<key> -->`. The stored number is used first, then that last
  line in issues that the owner of the token wrote. Jira keeps the line beside the text, see below. A number is on the disk before the next call. The lock of the session is not held
  during a call. Existing links are read before links are added. After an error, call `Publish` again: it goes on where it stopped.
- **Texts of people stay.** An issue is updated only if its title and body still have the hash `sha256` or `sending_sha256`, line
  endings aside. It is read again right before the update. Other issues are named in the result as edited.
- **Nothing is taken away.** Closed issues get no new text and no links. Issues that left the plan are named. An issue that is gone from
  the repo is named and not created again. Links are added and never removed. A link that GitHub refuses with 422, or a ticket that is
  below another epic of the plan, is named as not linked.
- **Doubles.** Tickets without an issue are compared with the open issues of the repo by the words of title and goal. Rare words count
  more, and no model is asked. Of an issue without a goal the beginning is taken. `doubles` in the result names the likest issue of each
  ticket if it is like enough; the examples in `internal/tracker/testdata/doubles` fix the limit. Epics are not compared, and issues of
  this session, known by number or hidden line, are no doubles.
- **What to do with a double** only a person decides. `create`, also without a choice, creates the ticket. `leave` creates no issue:
  tickets that wait for it name the old issue under "Waits for" and get the link to it, unless it is closed. `link` creates the ticket
  with the old issue under "Looks like". The choice is stored in `doubles` of the session. It lapses for good when the title or the goal
  of the ticket or the repo changes, and it is ignored when the old issue is no longer in the repo.
- **Labels** are `ideamill-epic` and `ideamill-ticket`, on GitLab `epic` and `ideamill-ticket`. `factory` and `after:KEY` belong to the release, which is a second approval, see below.
- **Dry run.** It reads from the tracker, returns the same lists and writes neither there nor to the session. New issues have the
  number 0, and what the tracker would refuse is not known yet.
- **Texts of models** become one line each, with Markdown and HTML escaped. A zero-width space breaks mentions (`@name`) and
  references (`#1`, `GH-1`, addresses of issues), so nobody is notified and no closing word has an effect.

### The text of an issue

Every ticket has Goal, What to build, Done when, Tests, Not in this ticket, Waits for, Looks like and Assumptions, each only if it has content;
an epic has Goal and Milestone. Without a specification that is all, and Assumptions has every assumption of the brief. If the plan has an
entry in `specs`, `internal/tracker/alone.go` writes the issue so that somebody who sees only the issue can build it:

| Part | Content |
|---|---|
| Requirements | Number, name, text and scenarios of `RequirementsOf` the ticket, and what happens to one that the repo has already. Scenarios that only other tickets carry are named by number |
| Context | The current state of the design, and the evidence with file, line and commit: what the texts of this issue name or what is about the ticket, and the proofs for its assumptions |
| Guidance | The decisions and the parts of the design that concern the ticket; the proposed architecture stands in every ticket |
| Security | Its requirements of the kind `security` or `privacy`, and what the design says about it |
| Assumptions | Only those that its requirements name in `from`, with the state from `checks`: confirmed, refuted, unknown or not checked |
| Open questions | `open` of the ticket |
| Definition of done | The same for all: all criteria hold, the named tests pass, documents that became wrong are corrected, nothing outside the scope changed |

- **What concerns a ticket** is found by words, without a model: a text belongs to the ticket with which it shares the most words that not all
  tickets have, to those that come at least half as near, and to every ticket if it fits none.
- **Only code of the repo that is published to** is shown. If the design was written with the code of another repo, its evidence and its
  current state are left out.
- **The commit** is the one of `design_code`. A proof stores none, so the issue has the SHA-256 of the file instead, unless the evidence of the
  design has the same place.
- **Too long.** If a text is longer than the tracker allows, Guidance is left out, then Context too, and the part "Left out" says so. Nothing else
  is ever cut: if that is not enough, `Publish` refuses the plan before any call.
- **Epics** name number and name of their requirements, and under "Not in this epic" what `out_of_scope` of the brief says and what all
  tickets of the epic leave out.

### GitLab

`tracker/gitlab` uses the [REST API v4](reference/gitlab-api.md) of GitLab.com or of a server of one's own. No call was tried on a real server yet.

- **The name of the repo decides.** `owner/name` is on GitHub. A project on GitLab is written `host/group/project`, with any number of groups
  inside groups; the host, with its port and path if there are any, is that of `--gitlab-url`. So no switch is needed, and numbers of two
  trackers never mix. `issue.IsGitLab` holds the rule. A host has a dot or a port, or is `localhost`; write `gitlab:443` for a short name.
- **An epic is an issue with the label `epic`**, because real epics need a paid plan. Tickets are linked to it, and to the tickets that they
  wait for, with links of the kind `relates_to`. These have no direction, so the text says what a ticket waits for. A ticket that moves to
  another epic gets a second link, and the old one stays.
- **Texts.** Every `@`, `#`, `!`, `&`, `~`, `%` and `$` before a word gets a zero-width space, and so does a `/` at the start, which would be a
  quick action such as `/close`. A title has at most 255 characters. The texts for GitHub do not change.
- **The token** goes only to the scheme, host and port of `--gitlab-url`. Certificates are always checked; `--gitlab-ca` adds one.
- **Who can read it.** Only the visibility `public` counts as public. `internal` does not.
- A project is only chosen: its files and issues are not read for the interview. It is never released to Proofmill.

### Jira

`tracker/jira` uses the [REST API](reference/jira-api.md) of Jira Cloud (version 3) and of Jira Data Center (version 2). `deploymentType`
in `serverInfo` tells the two apart. No call was tried on a real server yet.

- **The name.** A project is written `jira:host/KEY`, such as `jira:example.atlassian.net/SHOP`; the host, with its port and path if there
  are any, is that of `--jira-url`. `issue.IsJira` holds the rule. No name of a repo on GitHub or GitLab looks like this. Issues are
  named `SHOP-12` instead of `#12`.
- **Epics and tickets** are issues of the types `Epic` and `Task`, or `Story`, or the first other type if there is no `Task`. A ticket gets its
  epic in the field that the server has for it. One that a person put below another epic stays there and is named as not linked.
- **"Blocked by"** is a link of the type `Blocks`: the ticket that comes first is sent as `inwardIssue`, the one that waits as `outwardIssue`.
- **Fields.** `ListIssues` first reads which fields the project wants. If one is required that Ideamill cannot fill, or one that it needs is
  missing, an `*issue.FieldsError` names it and nothing is written. This holds for a dry run too.
- **Texts.** The client turns the Markdown of `Publish` into the Atlassian Document Format for Cloud and into wiki markup for Data Center.
  Signs with a meaning in wiki markup are escaped, and `` `code` `` stays code. The boxes of "Done when" become a plain list.
- **Exactly once.** The hidden line, and hashes that tell whether a person edited the text, are in the property `ideamill` of the
  issue. They go out in the same call as the text. The search of Jira can lag behind, so the client also looks at the numbers after the last one.
- **The token** goes only to the scheme, host and port of `--jira-url`. `email:token` is sent as Basic, for Cloud, and a value without a colon
  as Bearer, for Data Center. Certificates are always checked; `--jira-ca` adds one.
- **Who can read it.** The project is asked for once without the token. Only if Jira shows it then, it is public.
- The status of an issue is never changed. A project is only chosen, as on GitLab, and never released to Proofmill.

## Release to Proofmill

```go
package tracker

func Release(ctx context.Context, client ReleaseClient, s Session, r ReleaseRequest) (ReleaseResult, error)
func Key(repo string, number int) string // KEY of an issue, see reference/proofmill.md
```

The release is the second approval: without it no ticket gets a label that starts a factory. `ReleaseRequest` has the hash of the plan,
the repo, the chosen keys and which tickets are `ready`; the server computes the last from `readiness`, with the sizes of the specification, as
the page shows it. `Check` in it can refuse the session: the server asks `quality.Ready` there, see [above](#mandatory-checks). Epics are never released.

- **Refused before any call**, all or nothing, unless the stage is `published`, the hash is approved and belongs to the present plan, the
  repo is the one shown and on GitHub, no mandatory check fails, and every key is a ticket that is `ready`. `Release` asks all of this again for
  the session that it reads itself. Publishing and releasing the same session exclude each other.
- **`factory` is the last write for each ticket**, in a call of its own. Before it the labels are created in the repo and `after:KEY` is
  added for every key in `after`. The tickets go in the waves of `plan.Order`. A break before `factory` starts nothing.
- **Released** is what has the label `factory`, `proofmill-review` or `proofmill-done`, or is closed. This is read from GitHub each time
  and not stored in the session. Such a ticket is named in `already` and never gets `factory` again, so the call can be repeated after a break.
- **No offer before the specification is ready.** `web/release.mjs` reads `GET /api/sessions/{id}/quality` too. While one of its `checks` fails, or without a specification, it names no
  ticket as ready, says what is missing first with a link to that place, and the button does nothing.
- **The offer of the page** leaves out what the newest [progress](#progress-of-the-tickets) shows as `building`, `review`, `merged` or closed: these tickets stand
  under "Given already or finished" without a tick. A ticket that is `waiting` can have the label or not, so it is offered, as is one that is stuck for
  another reason. The server decides all the same.
- **A ticket waits with its blockers.** If a ticket in its `after` is not released, it gets no label at all and is named in `not_released`
  with these keys in `blockers`. The same goes for everything that waits for it.
- **Labels that are too long.** GitHub allows 50 characters, and `after:KEY` can have more in a repo with a long name and large numbers.
  KEY is never shortened: the ticket gets no label, and `reason` says why. A ticket whose issue is gone also has a `reason`.
- Proofmill obeys `after:KEY` only with `features.after_labels`. The page says so; Ideamill cannot check it.

## Progress of the tickets

```go
package tracker

func Look(ctx context.Context, client ProgressClient, s Session) (*session.Session, error)
```

`Look` reads what became of the published issues of the present plan and stores it in `progress` of the session. It uses only
`github.Reader`, which cannot write. It lists issues and pull requests together, then reads the timeline of each published issue. An error
stores nothing, so the last known state stays with its time. A result is also dropped if the repo or a number changed meanwhile.
A project on GitLab or in Jira has no progress: `Look` returns `ErrNotOnGitHub` without a call, and the page does not ask.

| State | When |
|---|---|
| `waiting` | open without `factory`, or with `after:KEY` of a ticket that is neither closed nor merged; an unknown KEY waits too |
| `building` | open with `factory`, and nothing to wait for |
| `review` | open with an open linked pull request or `proofmill-review` |
| `merged` | closed with a merged linked pull request or `proofmill-done` |
| `stuck` | `gone`: deleted or moved, confirmed by reading that one issue; `closed`: closed without a merge; `refused`: open after its pull request was closed without a merge, until a person sets `factory` again; `given_up`: open after the factory took its label away and left a comment |

- **Linked** is a pull request of the same repo that names the issue. One that says "closes" only about other issues is not linked: it
  just mentions its epic or a ticket that came before.
- **Opened again.** Only what came after that counts. A pull request that is still open counts in any case.
- **The factory** is a bot, or an account that set a label starting with `proofmill-` on one of these issues. Its newest comment is the
  reason, without hidden HTML comments. Setting `factory` again ends an old reason. The page shows it as text with its author.
- **Came back.** If a ticket was stuck at an earlier look, `stuck_before` keeps the cause, also after it was merged. Setbacks before this
  field existed, or between two looks, are not known.
- **Epics** have an entry by the same rules, but no factory builds them. The page therefore counts the merged tickets of each epic and
  milestone, and says of the epic itself only that its issue is gone. A ticket that was left out for an old issue does not count.

## Feedback

```go
package feedback

func Round(ctx context.Context, provider llm.Provider, sess *session.Session, f session.Feedback) (session.Feedback, error)
```

In a published session the page asks "How is it?". The person speaks or types, about the whole or one ticket. No tickets are made from it yet.

- **One round.** The model gets the brief, the plan, the ticket and the words as data. It says in `understood` what is meant, and asks one
  question if the words are unclear. After the answer it may not ask again: such an answer of the model breaks a rule and goes back once.
- **Word for word.** `said` and `answer` are stored exactly as they were sent. The model fills only `understood` and `question`.
- **An open question stays open** until it is answered. The person can say something else instead.
- **An error stores nothing**, and the page keeps the words in the field. The same happens if the plan is no longer published, or has lost
  the ticket, when the model is done. What is stored stays visible when the plan goes back to `planned`; new words need a published one.

## Proposals for the next steps

```go
package improve

func Open(dataDir string) (*Backlog, error)
func Propose(ctx context.Context, provider llm.Provider, backlog *Backlog, sessions []*session.Session) ([]Proposal, error)
func ProposeWithin(ctx context.Context, provider llm.Provider, backlog *Backlog, sessions []*session.Session, open int) ([]Proposal, error)
func (b *Backlog) List() ([]Proposal, error) // the oldest first
func (b *Backlog) Decide(id, state string) (Proposal, error) // accepted or rejected, without a session and a reason
func (b *Backlog) Accept(id string, open func(Proposal) (sessionID string, err error)) (Proposal, error)
func (b *Backlog) Reject(id, why string) (Proposal, error)
func (b *Backlog) PutOff(id string) (Proposal, error)
func (b *Backlog) TakeBack(id string) (Proposal, error)
func StartOf(sess *session.Session, p Proposal) session.Start // with the texts of its sources

type Proposal struct {
	ID      string     `json:"id"`      // 16 random hex digits
	Session string     `json:"session"` // id of the session that all sources belong to
	Kind    string     `json:"kind"`    // repair, finish (what is missing), improve, new
	Title   string     `json:"title"`
	Reason  string     `json:"reason"`
	Use     string     `json:"use"`     // what a person has from it afterwards
	Size    string     `json:"size"`    // small, medium, large
	Sources []Source   `json:"sources"` // at least one
	State   string     `json:"state"`   // proposed, accepted, rejected, later
	Look    int        `json:"look"`    // number of the look at the sources that led to it
	Created time.Time  `json:"created"`
	Decided *time.Time `json:"decided,omitempty"`
	Why     string     `json:"why,omitempty"`     // why a person rejected it, in their words
	Started string     `json:"started,omitempty"` // id of the session that accepting it opened
	Left    []string   `json:"left,omitempty"`    // titles that found no room at the last look at this session
}

type Source struct {
	Kind string `json:"kind"` // issue, feedback, brief
	ID   string `json:"id"`   // owner/name#12, F1, S1
}
```

`Propose` looks at the published sessions that are not archived and asks the model once, for at most 5 proposals in all. An answer
of the wrong form goes back once, as everywhere. The button "Look for proposals" of the page calls it.
`ProposeWithin` is the same for a look by itself, see below: with `open` proposals of these sessions in the state `proposed` it asks no model and
returns `ErrFull`, it stores at most as many as there is room for, and nothing once `ctx` has ended.

- **Sources** are tickets that are `merged` or `stuck`, feedback, and items of `in_scope` and `out_of_scope` that no ticket covers.
  Epics are no source. Feedback with an open question waits for its answer.
- **Only news asks a model**: a result or feedback that is new or says something else than at the last look. The time of reading does not
  count. Items of the brief are looked at along with it and cause no call alone. A session without news is not sent.
- **Go checks the sources.** One that the model did not get in this call for this session is taken out, and a proposal without any other is
  dropped. Then the first 5 that hold are stored.
- **Nothing twice.** A proposal repeats an older one of the same session, whatever its state, if it has the same title, or if it comes
  from a later look and has the same kind and a common source. It is then dropped, unless it has a source that nobody had looked at when
  the older one was made. An issue or feedback that changed is still the same source.
  What found no room may follow from the same source, but only with the title that it had: `left` keeps these titles and gives them to the
  model at the next look. With other words it is dropped if it shares kind and source with a stored one, because Go cannot tell the two apart.
- **Limit.** The data has about 60,000 bytes, and long texts are cut. News comes first, then the other sources, then the earlier
  proposals. News without room stays news for the next call.
- **Stored** in the one file `<data>/backlog/backlog.json`, as safely as a session: a temporary file that is renamed, folder 0700, file 0600.
  It also has the sources that were looked at, with a hash of what they said, so those without a proposal count too. After an error
  nothing is stored. A person can decide while the model works, and can change the decision. Nothing is deleted.

The page "Backlog" at `#/backlog` shows the proposals of all sessions. It asks the server only when it is opened. It sorts by size or by use,
filters by repo, and shows those that wait for a decision unless the person chooses the rejected, accepted or put off ones.

- **Sorting by use** takes the order of the model, which names the most useful first, and the newest look first: `use` is a text.
- **Accept** opens one session in the mode `assisted`, with the title of the proposal, the repo of the old session and the proposal in
  `start`. `start` is in the first write of the file, and `Accept` holds the lock of the backlog meanwhile. So a second click, or a call
  after a break, finds that session. No model and no tracker is called: the interview, the plan and both approvals follow as usual.
- **The start is data.** Each round of the interview gives it to the model as `start`, never as a message of the person, so no quote for a
  decision can come from it. The page shows it above the interview.
- **Reject** needs a reason of at most 2,000 characters. It is kept in `why`, and later looks give it to the model.
- **Take back** makes a rejected proposal, or one that was put off, an open one again and drops the reason. A rejected one has to be taken
  back before it can be accepted or put off. An accepted one stays accepted, because it has a session; that can be archived.

## Looks by itself

```go
package watch

func Open(dataDir string, parts Parts) (*Watch, error) // Parts: sessions, backlog, model, lock, publishing and the clock
func (w *Watch) Run(ctx context.Context)               // until ctx ends
func (w *Watch) Check(ctx context.Context)             // every look that is due now
func (w *Watch) Save(repo string, s Settings) error
func (w *Watch) Stop() error
func (w *Watch) State(repos []string) State

type Settings struct {
	On      bool   `json:"on"`
	Every   string `json:"every"`   // day, week
	Calls   int    `json:"calls"`   // to the model in one day, at most
	Open    int    `json:"open"`    // proposals without a decision, at most
	Publish bool   `json:"publish"` // ready repairs of low risk, without asking
}
```

For a repo that a person turned on, `Run` calls `improve.ProposeWithin` with the published sessions of that repo. Both switches are off at
first. Only `server.Run` starts it, so it works while the program runs and not otherwise. It looks at the clock every minute.

- **Rhythm.** The first look is due at once, each other one a day or a week after the last one began. So after a break there is one look,
  however many times were missed. One look runs at a time, and never beside one by hand: it then waits for the next minute.
- **No second look after a restart.** The look is on the disk before the model is asked. One that was cut off is `interrupted` in the log and
  is not repeated; neither is one that failed.
- **Calls.** Every `Complete` counts, also the second try after a bad answer and those for a plan. It is on the disk before it is sent. The
  limit is for one repo and one day of the local clock. Above it the call is refused. A look that is due without a call left waits for the next day.
  What a provider sends again because the service was busy is still one call.
- **Open proposals** are those in the state `proposed`, also from a look by hand. What a model gave beyond the
  room is not stored, but not lost: the news of that session stays news, so the next look with room, also one by hand, asks about it again.
- **Stop** cancels what runs and turns looking and publishing off for every repo. It holds at once, also if the file cannot be written. An
  answer that comes later is not stored. Turning off one repo, or only its publishing, does the same for that.
- **News.** A look sees what is stored. The state of the tickets is read from GitHub only while the page shows the session, so a look by itself
  finds a ticket that was merged or got stuck only after somebody opened the session.
- **Stored** in `<data>/watch/watch.json`, as safely as the backlog. The log keeps the newest 200 looks.

**Publishing by itself.** The switch "Publish low risk by itself" of a repo is the approval of a person in advance, and the only exception to the
rule that a person approves exactly each plan. It counts only for the proposals of the look that runs, in this order:

1. The proposal has the kind `repair`.
2. Go fills a brief from it: the title is the scope, reason and sources are the problem. It has no messages and no quotes, and an assumption
   says that nobody confirmed it. `plan/make` makes the plan within the limit of calls, with the rules that a person accepted. Nothing is
   stored yet.
3. The plan has no errors, and every ticket has the risk `low` and the result `ready` of `readiness`. What a model says elsewhere has no effect.
4. The switch is read again. If nobody decided about the proposal meanwhile, it is accepted, and its session gets the brief, the plan and the approval.
5. `tracker.Publish` gets the repo of the old session, with the checks of hash and repo as by hand. The switch is read once more right before
   the first write.

Up to step 4 whatever does not fit stays a proposal without a decision, and the log says why. If publishing fails before an issue was begun,
the approval is taken back; after that it stays, and a person can press "Go on". Nothing here calls the release: a factory gets no ticket without a person.

## Rules from results

```go
package lessons

func Open(dataDir string) (*Book, error)
func Propose(ctx context.Context, provider llm.Provider, book *Book, sessions []*session.Session) ([]Rule, error)
func Compare(sessions []*session.Session) Comparison
func Effect(ruleID string, sessions []*session.Session) (before, after Count)
func (b *Book) List() ([]Rule, error)   // the oldest first
func (b *Book) Active() ([]Rule, error) // the accepted ones
func (b *Book) Accept(id string) (Rule, error)
func (b *Book) Reject(id string) (Rule, error)
func (b *Book) TurnOff(id string) (Rule, error)

type Rule struct {
	ID      string     `json:"id"`      // 16 random hex digits
	Text    string     `json:"text"`    // one or two sentences, at most 300 characters; it never changes
	Tickets []Ticket   `json:"tickets"` // at least 3 that show it, as they were then
	State   string     `json:"state"`   // proposed, accepted, rejected, off
	Created time.Time  `json:"created"`
	Decided *time.Time `json:"decided,omitempty"`
}

type Ticket struct{ ID, Session, Title, Outcome, Cause string } // JSON: id (owner/name#12), session, title, outcome (at_once, stuck), cause
type Count struct{ AtOnce, Stuck int }                          // JSON: at_once, stuck
```

Ideamill compares the tickets that were merged at once with those that got stuck, and the model proposes rules for writing better ones.
Only the button "Look for rules" of the page asks it; nothing does so by itself.

- **Results.** Tickets of the present plans in the stage `published` count, also of archived sessions. `stuck` is what is stuck now or has
  `stuck_before`; `at_once` is every other merged one. The rest has no result yet. Compared are the score of `readiness`, the number of
  things to build and of criteria, the parts that lost points, and the causes. All of it is computed from the plan as it is now.
- **At least 3 tickets.** Go drops a proposal that names fewer than 3 different tickets out of those that the model got. With fewer than 3
  results, or if nothing got stuck, no model is asked. One call stores at most 3 rules, and none with the text of an older one.
- **A person decides.** Only an accepted rule gets into a plan, and at most 20 are accepted at a time. One that is turned off stays in the
  list and can be turned on again; a rejected one can still be accepted.
- **A rule is data.** `PlanWith` puts the texts into `lessons` of the JSON for every step of making a plan. `lessons.md` explains them and is
  the same for all rules. `plan.Check`, `readiness`, the approvals and the form of the answer do not know them. Changes of a plan by an
  instruction and `ideamill bench` get no rules.
- **Before and after.** Making a plan notes the ids of its rules in `lessons` of the session; editing it keeps them. "After" counts the
  tickets of plans that were made with the rule, "before" those of all other plans, also of later ones that were made while it was off.
- **Stored** in the one file `<data>/lessons.json`, as safely as the backlog, mode 0600. If it cannot be read, no plan is made, so that
  accepted rules are never left out silently. Nothing is deleted.

The page "Rules" at `#/rules` shows them. It asks the server only when it is opened.

## OpenSpec files

`openspec.Files(sessionID, brief, plan)` returns the files of the change `openspec/changes/ideamill-<session id>/` in the
[format of OpenSpec](reference/openspec-format.md), and `openspec.Zip` packs them. The package writes nothing to the disk or into a repo.

- **One capability for each epic**, named by its key, and one for each existing capability that a requirement changes. `tasks.md` has a group for each ticket, in the order of `plan.Order`.
- **With a specification** the server calls
  `openspec.SpecFilesWithDesignAndExisting(sessionID, brief, plan, spec, statements, proposal, checks, designCode, existing)` instead, with
  the result of `plan.Complete` and `specs` of the code of the present repo; the download, the pull request and the new repo all do.
  `SpecFilesWithDesignAndChecks` is the same for a repo without specifications, and `SpecFilesWithExisting` the same without the code of the
  design. `SpecFiles` has no proposal, no checks, no code of the design and no specifications of the repo; `SpecFilesWithProposal` and
  `SpecFilesWithChecks` add only one of these, `SpecFilesWithProposalAndChecks` the first two, and `SpecFilesWithDesign` the proposal and
  the code of the design. See below. The next two points are about a plan without a
  specification.
- **Requirements.** Only a criterion that itself states one condition and one result, such as "When X, Y", "If X, Y" or "Y when X",
  becomes a requirement with SHALL and a scenario, in its own words. `plan.Split` decides this with fixed English rules, not a model.
  "Y when X" counts only if Y is surely complete without the rest: in "A person can set when the mail is sent" there is no condition.
- **Nothing is invented.** Every other criterion, also one that makes a requirement of more than 500 characters, stands with the key of its
  ticket in `design.md` below Risks / Trade-offs. So does an epic without any requirement, which gets no `spec.md`. A plan without any
  requirement is `ErrNoRequirement`.
- **`openspec.Check`** holds the rules of the format, also those of `--strict`, and the names that a file can have. It runs on every result
  before it is returned. If the program `openspec` is installed, a test also runs its `validate`.
- **Texts of models** become one line that starts no heading, list or HTML: a `<` before a letter becomes `&lt;`. The text, the scenario names
  and the steps that a changed requirement has already are no such texts: they are written as they stand in the repo.

Changes of a specification that the repo has already, with `Code.Specs`:

- **Four parts.** The `spec.md` of an existing capability has `ADDED`, `MODIFIED`, `REMOVED` and `RENAMED Requirements`, only those that it needs,
  and no `## Purpose`. A modified requirement stands there as a whole. A renamed one has FROM and TO; if its text or a scenario is
  another one too, it also stands below `MODIFIED` with its new name. A text that stays keeps its paragraphs, lists and blocks of code, because this part replaces
  the old one. `proposal.md` lists the capability below `### Modified Capabilities`, and names each
  scenario that goes away with the reason below What Changes.
- **Numbers.** A requirement that is removed or only renamed has no number in `spec.md`; `traceability.md` names it.
- **Refused** with an `openspec.SpecError` that names it: a target that does not exist, a name in two parts, an added or new name that exists, a
  scenario whose name does not stand in `reason` with the same letters and as words of its own, a removed requirement without reason or migration. Only the new name of a renamed
  requirement can stand in two parts. `openspec.CheckSpecFilesWithExisting` finds the same in the files.
- **An unread specification** is refused too, with the reason: every requirement that belongs to a capability with `unread`, added or changed.
  Nobody can tell which names and scenarios exist there.
- **A plan without a specification** can only add: `openspec.FilesWithExisting` writes the files of `Files`, but an existing capability gets no
  purpose, and a name that exists gets a number behind it. `plan.Complete` cannot know these names, so the export does the same for a plain requirement.
- **Without specifications in the repo** all files are as they were before.

The files of a plan with a specification:

- **`spec.md`** has every requirement of the capability with all its scenarios, and `<!-- R1 -->` below the text. The steps are `GIVEN`, `WHEN` and
  `THEN`; each further one of a kind is `AND`. Names have no numbers. A plain text that gets too long only because `<` is written as
  `&lt;` becomes the sentence that points to its scenario.
- **`tasks.md`** has the requirements and the groups that it waits for in the heading of each group: `## 3. Title (key) (R1, R4), waits for 1, 2`.
- **`proposal.md`** has the needs and the success criteria of the session's `proposal` below Why, and its dependencies and impact below
  Impact, with the constraints, assumptions and risks of the brief. If `proposal` has no entry, the file is that of the brief and the plan.
- **`design.md`** has the rejected alternatives with their reasons below Decisions. It says it in a sentence if the change has
  more than 10 requirements. That is no error. If the specification has a design, the current state stands below Context, and the technical
  decisions, the other parts and the topics that do not apply below Decisions. Migration and rollback stand below `## Migration Plan`, and
  open points of the brief and open questions of tickets below `## Open Questions` instead of Risks; each of the two is there only if it has
  something to say. A link to code names file, line and commit.
  Behind each assumption with an entry in `checks` stands its state and the place in the code: `State: refuted (critical). Code: shop.go:3: …`.
- **`traceability.md`** is a table with one row for each scenario: statement, requirement, scenario, ticket and test. The statements are the
  ones in `from` of the requirement; `-` stands for what is not known.
- **A draft.** If `quality.Ready` has reasons, `openspec.Draft` puts a line below the title of `proposal.md` in the download, the pull request and
  the new repo: that it is a DRAFT, and the failed checks. The files are checked again after that. Files of a plan without a specification stay
  the same.
- **`openspec.CheckSpecFiles`** is the check of these files, with the limits of `Check`. It also wants one number for each requirement,
  the steps in order and the numbers in `traceability.md`. The number does not count for the 500 characters.
- **`openspec.SpecError`** lists what makes valid files impossible, such as a scenario without a `then`. The server answers with 422 and
  the first problem. Other problems of `plan.CheckSpec`, such as a missing source, do not stop the export.

## Specification in the repo

```go
package tracker

func Specify(ctx context.Context, client SpecificationClient, s Session, r SpecificationRequest) (SpecificationResult, error)
```

After publishing, a person can bring the OpenSpec files into the repo as a pull request. The server makes the files and passes them on;
`tracker` does not import `openspec`. Ideamill merges nothing and archives no change.

- **Refused before any call** unless exactly this plan is approved and published in this repo. Publishing, releasing and this exclude each
  other for a session.
- **One branch, one folder.** Only the branch `ideamill/<session>` is written, and only files below `openspec/changes/ideamill-<session>/`.
  Every other path is refused before any call, and a default branch with the name of the own branch before any write.
- **One commit** on top of the default branch, made with the tree of the default branch as `base_tree`. A second click replaces that commit.
  Files that the default branch already has in the folder are never deleted.
- **One pull request.** The stored number is used first, then a search for an open one from the branch. A new one is opened only if the old
  one was merged or closed. If the default branch has exactly these files already, nothing is opened.
- **Work of people stays.** If the tip of the branch is not `commit` or `sending_commit` of the session, the call is refused; this is read
  again right before the write. The hidden last line of the text has a hash of title and text: if they were changed, only the files are updated.
- **The text** links the epics by number and has no closing words.

## HTTP

JSON in and out. An error is `{"error": "one sentence that says what to do"}` with a fitting status. Bodies are limited to 1 MB, audio to 25 MB.
Each part registers its own routes in its own file of `internal/server`, so that tickets do not meet in one file.

| Call | Does |
|---|---|
| `GET /api/health` | `{"ok": true, "speech": bool, "llm": "claude", "github": bool, "llm_sends_to": "Anthropic", "demo": true}`; `speech` is true when the whisper.cpp server answers; `github` is true when a token is set or a stand-in is used, without asking GitHub whether the token is valid; `llm_sends_to` names who gets the words for the model and is missing when they stay on this machine; `demo` is missing unless this is `ideamill demo` |
| `GET /api/sessions`, `POST /api/sessions` | list without messages, create `{title, mode, repo}`. An entry of the list has `quick_state`, the state of the newest run as `GET .../quick` says it, if there was one |
| `GET /api/sessions/{id}`, `PATCH /api/sessions/{id}` | read, change title, mode, repo or archived |
| `GET /api/sessions/{id}/step` | `{running, name, began, problem}`: what works for this session now. `name` is `interview`, `plan`, `code`, `assumptions`, `requirements`, `design`, `review` or `improve` for a step of the page, `quick` for a run through all steps, `settle` for the open questions, `feedback`, or `changes` for those of the plan; it is empty if nothing runs. `began` is missing then. `problem` is the sentence of the last step if it ended with an error, or without all of its work, and nobody received the answer. It is said once and is missing otherwise. 404 without the session |
| `POST /api/sessions/{id}/step/stop` | ends the step of the page that runs. Nothing of it is stored, except for improving, which stores its best revision so far; the call that started the step answers 409 then, and that of improving as always. `quick` has a route of its own, and `feedback` and `changes` end with their request: this one leaves them alone. Returns the same as `GET` but no `problem`, also if nothing runs, and can still say `running` until the step has ended. 404 without the session |
| `POST /api/sessions/{id}/messages` | `{text}`; runs one round, returns the session. 409 while the model works for this session, 502 if the model fails; both change nothing |
| `POST /api/sessions/{id}/quick` | `{text, repo}`, `repo` is optional; sets the mode `autonomous` and the repo, starts a run through all steps up to the improved specification and answers at once with 202 and the `Quick` of the run. In a session with a plan the text changes that plan, see "Changing the plan in the chat". Without `text` the newest run goes on where it ended, with the repo that it began with. 400 for a wrong repo, without `text` also if there is no run or `repo` is another one, 404 without the session, 409 while the model works for this session, and without `text` if the run is `ready` or `dropped`, 429 if two runs work already, 503 without a model; all of them change nothing. See "One run for all steps" |
| `GET /api/sessions/{id}/quick` | the `Quick` of the newest run: its state, and each step with its times and its sentence. `state` is empty if there was none. Only if it is `ready` there are also `decisions`, see [Your decisions](#your-decisions), and `target`, `{repo, public, problem}`: where the issues would go, with an empty `repo` without one. `public` says whether everybody can read it and is missing if nobody knows; `problem` is the sentence about a missing token or another reason why no issue can be created. 404 without the session |
| `POST /api/sessions/{id}/quick/decisions` | `{plan_sha256, spec_sha256, questions, assumptions}`, all of it as `decisions` of `GET .../quick` has it; stores what is accepted, starts a run that writes it into the plan and improves the specification, and answers as `POST .../quick`. 409 if anything is different now or the run is not `ready`: then nothing is stored |
| `POST /api/sessions/{id}/quick/stop` | ends that run; what was stored stays. Returns the same as `GET`, also if nothing runs, and can still say `running` until the step has ended |
| `POST /api/sessions/{id}/notes?name=FILE` | the body is the `.txt`, `.md`, `.vtt` or `.srt` file itself, at most 1 MB; without `name` it is pasted text. Removes time stamps, then does the same as `messages` with the text. 400 without text, 413 above 1 MB, 415 for another ending |
| `POST /api/sessions/{id}/repo` | `{repo}`; reads that repo, makes it the repo of the session and returns the session. A project on GitLab or in Jira is only made the repo of the session, without a call; 400 if it is not on the server of `--gitlab-url` or `--jira-url`. 404 if GitHub shows no such repo, also for a private one without a token; 502, 503 or 504 if GitHub refuses, has reached its limit or is too slow. An error changes nothing |
| `GET /api/speech` | `{command, model, hint}`: how to start the speech server. `command` has the host and port of `--whisper`, `model` is the address of the file of the model, and `hint` is a sentence for the person. In `ideamill demo` the first two are empty. It does not look whether a server answers: `speech` of `GET /api/health` says that |
| `POST /api/transcribe` | WAV in the field `file`; returns `{text}` in one line. 503 with the command that starts a server if none answers |
| `POST /api/sessions/{id}/plan` | `{}`; makes the plan from the brief, replaces the present one and returns the session. 409 without a scope in the brief, while the model works for this session, or if the plan changed meanwhile; 502 if the model fails, 504 after 30 minutes; all of them change nothing. |
| `POST /api/sessions/{id}/plan` | `{instruction}`; asks the model what the instruction changes and returns `{plan_sha256, changes, left_out}`: proposals for the plan with that hash, and `{wish, why}` for each part of the instruction that was not done. `left_out` is never null. It stores nothing. 400 without a plan or with an empty instruction, 409 while the model works for this session, 502 if the model fails, 504 if it is too slow |
| `POST /api/sessions/{id}/settle` | `{answers, again}`, both optional; returns `{session, questions, settled, failed}`. `questions` are the ones that are still open, each with `id`, `question`, `answer`, `reason`, `for` (`small` or `person`) and the keys of its `tickets`. Questions that ask the same are one entry, whose answer closes all of them; `settled` is how many were settled now. Without `answers` the model recommends an answer for each open question that has none in `recommendations` of the session, or with `again` `true` for all of them, and in the mode `autonomous` the small ones are settled; if they cannot be written into the tickets, the status is still 200, with a sentence in `failed`. With `answers`, a list of the same form, exactly these answers of the person are stored and written into the tickets; `id` and `answer` are needed. The `id` can also be one of `settled` in the session with `by` `ideamill`: then the answer replaces that one. Sending `questions` back as they came takes all recommendations. What stays open then comes with its stored recommendation, or without one, because no model is asked for it. 400 for `again` together with `answers`, for an empty, doubled or too long answer (500 characters) and for a correction that says the same, 404 without a plan, 409 if one of the questions is neither open nor settled by Ideamill, if the plan or the mode changed meanwhile, or while the model works for this session, 422 if the answers do not fit into the tickets, 502 if the model fails, 503 without a model if one is needed, 504 if it is too slow; none of them changes the plan or an answer. See above |
| `POST /api/sessions/{id}/evidence` | `{repo, allow}`, both optional: the repo that the page showed, and the tick for a private repo; reads the code that the plan touches, stores what it proves and the specifications of the repo in `code` and returns the session. `allow: false` takes the yes back. 403 if the repo is private and nobody allowed it: no code was read, and only `private` and `allowed` are stored. 404 without a plan; 409 for a project on GitLab or in Jira, if no names of files were read, if the session has another repo, while the model works for this session, or if the plan changed meanwhile; 404, 502, 503 or 504 if GitHub refuses, has reached its limit or is too slow; 502 if the model fails, 504 if it is too slow. These errors change nothing. See above |
| `POST /api/sessions/{id}/assumptions` | `{plan_sha256}`, optional: the plan that the page showed; compares the technical assumptions of the brief with the code, stores the result in `checks` and returns the session. Without an assumption no model is asked. If no code may be read, all of them are `unknown` with status 200. 404 without a plan; 409 while the model works for this session, or if the plan or the repo is another one; the errors of GitHub and of the model are those of `evidence` and change nothing. See above |
| `POST /api/sessions/{id}/assumptions/confirm` | `{statements}`: the numbers of one or more assumptions, such as `["S4"]`; makes decisions of them word for word, all or none, stores a message of the person that says so, and returns the session. No model is asked. 400 without a number, 404 without the session or if one of them is not an assumption of the brief, 409 while another step works for this session; these errors change nothing. See "Statements" |
| `POST /api/sessions/{id}/plan/changes` | `{plan_sha256, changes}`; applies the changes that the person took over, all or none, and returns the session. Like `PUT` it saves a plan with errors too. 404 without a plan, 409 if the plan has another hash or while the model works for this session, 422 if a change does not fit the plan |
| `PUT /api/sessions/{id}/plan?plan_sha256=HASH` | the body is the whole plan as the person edited it; saves it, also with errors, and returns the session. 409 if the saved plan does not have that hash; without a hash it replaces every plan |
| `GET /api/sessions/{id}/spec` | `{plan_sha256, spec_sha256, spec, problems}`: the requirements of the present plan. `problems` is what `plan.CheckSpec` and `plan.CheckDesignEvidence` find; they do not block the approval. 404 without a plan or if the plan has no specification |
| `POST /api/sessions/{id}/spec` | `{plan_sha256}`; lets the model word the criteria that have no requirement or only a plain one, and correct requirements that a new answer of the person contradicts, stores the specification and returns the same as `GET`. If the model fails or there is none, plain requirements are stored for the rest, and the answer is still 200, with a sentence in `failed`. If the person stops the step or the program ends, nothing is stored; closing the page does not end it. A changed specification takes the approval back. 400 without a plan hash, 404 without a plan, 409 if the plan has another hash, if the plan or the specification changed meanwhile, or while the model works for this session; these errors change nothing. See above |
| `POST /api/sessions/{id}/design` | `{plan_sha256}`; lets the model write the technical design of the plan, stores it in the specification and returns the same as `GET /spec`. If the model fails twice or there is none, nothing is stored, and the answer is still 200, with a sentence in `failed`. A new design takes the approval back. 400 without a plan hash, 404 without a plan or without requirements, 409 if the plan has another hash, if the plan or the specification changed meanwhile, or while the model works for this session; these errors change nothing. See above |
| `PUT /api/sessions/{id}/spec` | `{plan_sha256, spec_sha256, spec, taken_out}`; `spec_sha256` is the one that the page showed, empty if there was none. `taken_out` is optional: the number of a requirement that `spec` leaves out -> the reason. Completes the specification, sets the depth of its design, stores it, also with problems, and returns the same as `GET`. 400 without a plan hash or `spec`, if a number is too high, if a reason is blank, or if `taken_out` names a requirement that is not stored or that `spec` still has, 404 without a plan, 409 if the plan or the stored specification is another one |
| `DELETE /api/sessions/{id}/no_requirement/{statement}` | no body; `statement` is a number such as `S4`. Says that this decision needs a requirement, although the model said that it is not about the program, and returns the session. The gap counts again, and the model cannot put the decision back into the list. The approval stays. 404 without the session or without an entry for that statement |
| `DELETE /api/sessions/{id}/details/{requirement}` | no body; `requirement` is a number such as `R5`. Says that nobody needs this requirement, which the model called a careful detail, and returns the session. The gap counts again, and the model cannot put the requirement back into the list. The approval stays. 404 without the session or without an entry that counts for that requirement |
| `GET /api/sessions/{id}/trace` | `{plan_sha256, spec_sha256, links, gaps, needed, covered}` for the saved plan and its specification: how each statement leads to a requirement, a ticket, a test and an issue, and what is missing. It changes nothing. 404 without a plan or if the plan has no specification. See above |
| `GET /api/sessions/{id}/quality` | `{plan_sha256, spec_sha256, score, threshold, categories, findings, failed, review_outdated, checks}` for the saved plan and its specification, computed at each call, with the findings of its review if there is one: how good the whole is, and for each lost point why and what to write instead. A finding with `waits` costs nothing until its question is answered. `checks` has every mandatory check: `{name, text, ok, reasons}`, each reason with `place` and `text`. `review_outdated` is true if the last review was for an older text. It changes nothing. 404 without a plan or if the plan has no specification. See above |
| `POST /api/sessions/{id}/review` | `{plan_sha256}`; lets the model of the review look for gaps in the saved specification, stores what it proved in `reviews` and returns the same as `GET /quality`. It keeps the approval. 400 without a plan hash, 404 without a plan or without requirements, 409 if the plan has another hash, if the plan or the specification changed meanwhile, or while the model works for this session, 422 if the specification has a problem that makes valid files impossible, 502 if the model fails, 503 without a model, 504 if it is too slow; all of them store nothing. See above |
| `POST /api/sessions/{id}/improve` | `{plan_sha256}`; improves the saved specification until it is good enough, stores the best revision and returns the same as `GET /quality` with `{stop, rounds, calls, asked, changed, refused}`: why it ended, the improvements, the calls of the model, the number of new questions or open points, and whether the plan or the specification is another one now, which takes the approval back. `refused` is one sentence if a part or all of an improvement was refused, and is missing otherwise. If the model fails later than in the first review, the answer is still 200 with `stop` `failed`. 400 without a plan hash, 404 without a plan or without requirements, 409 if the plan has another hash, if the plan or the specification changed meanwhile, if a statement was confirmed meanwhile that the result words in another way, or while the model works for this session, 502 if the first review fails, 503 without a model, 504 if it is too slow; all of them store nothing. See above |
| `GET /api/sessions/{id}/improve` | `{running, round, limit, calls}`: how far that call is; `running` is false without one. 404 without the session |
| `POST /api/sessions/{id}/improve/stop` | ends that call, which then stores the best revision so far and answers. Returns the same as `GET`, also if nothing runs |
| `GET /api/sessions/{id}/revisions` | `{revisions}`: the [reports](#comparing-revisions) of the session, the newest first, each with its `hash`; an empty list if there is none. With `?a=HASH&b=HASH` the difference from a to b: `{before, after, change, categories, findings, requirements, design}`, where `findings` has `gone`, `new` and `still`, and `requirements` and `design` have `added`, `changed` and `removed`. It changes nothing. 400 if one of the two is missing, 404 if the session has no revision with that hash |
| `GET /api/sessions/{id}/readiness` | `{plan, plan_sha256, spec_sha256, approved, problems, scores, waves}`, all about the same plan; without `spec_sha256` if the plan has no specification; see below. 404 without a plan |
| `POST /api/sessions/{id}/approve` | `{plan_sha256, spec_sha256}`; approves exactly this plan with its requirements and returns the session. `spec_sha256` is needed if the plan has a specification, and is left out otherwise. 404 without a plan, 409 if the plan or the specification has another hash, 422 if the plan has errors |
| `GET /api/sessions/{id}/openspec.zip` | the saved plan as OpenSpec files in a ZIP archive; needs no approval and changes nothing. `proposal.md` of a specification that is not ready says DRAFT and the failed checks. 404 without a plan, 422 if it has errors, if it has no specification and no criterion with a condition and a result, or if its specification has a problem that makes valid files impossible, such as a change of a requirement that the repo does not have. See above |
| `POST /api/sessions/{id}/publish` | `{dry_run, plan_sha256, repo}`, all three as the page showed them; returns the `tracker.Result` with `repo` and `public`, and with `warning` if the specification is not ready for a release. 409 before any call to the tracker without an approval of that hash, if the session has another plan, another repo or none, if its project is on another GitLab or Jira server, or while it is being published; 422 with the names of the fields if the project in Jira requires some that Ideamill cannot fill; 503 without a token, 404 if the tracker shows no such repo, 502, 503 or 504 if it refuses, has reached its limit or is too slow. See below |
| `GET /api/sessions/{id}/newrepo` | `{owner}`: the login of the owner of the token, to whom a new repo would belong if the person names nobody else. It only reads, with the client that cannot write. 404 without the session, 503 without a token, 502 if GitHub does not say it |
| `POST /api/sessions/{id}/newrepo` | `{plan_sha256, owner, name, private, license, confirmed}`; creates that repo with its first files, makes it the repo of the session and returns `{repo, private, commit}`. After an error the same call goes on. Without `private` it is private. 400 without `confirmed: true` or with a wrong name or licence; before any call to GitHub 409 unless exactly this plan is approved, if the session has a repo, issues or another unfinished new repo, or while it is being published, and 422 for the same reasons as `openspec.zip`; 409 too if the name exists, or if the new repo is gone, became public or has a commit of somebody else; 503 without a token, 502, 503 or 504 if GitHub refuses, has reached its limit or is too slow. See above |
| `POST /api/sessions/{id}/release` | `{plan_sha256, repo, keys}`, as the page showed them; gives these tickets to Proofmill and returns `{released, already, not_released}`. 400 without keys; before any call to GitHub 409 for a project on GitLab or in Jira and unless exactly this plan is published in this repo, or while the session is being published or released, 409 with all reasons if a mandatory check fails, then with the header `Ideamill-Lacking: decisions=5, points=0, others=2`, and 422 if a key is an epic, unknown or not `ready`; 503 without a token, 502, 503 or 504 if GitHub refuses, has reached its limit or is too slow. See above |
| `POST /api/sessions/{id}/specification` | `{plan_sha256, repo}`, as the page showed them; opens or updates the pull request with the OpenSpec files and returns `{number, branch, commit, created, edited}`; `edited` means that a person changed its text, which stays. Before any call to GitHub 409 unless exactly this plan is published in this repo, or while the session is being published or released, and 422 for the same reasons as `openspec.zip`; 409 too if the branch has a commit of somebody else, if the repo is empty or has these files already; 503 without a token, 404 if GitHub shows no such repo, 502, 503 or 504 if GitHub refuses, has reached its limit or is too slow. See above |
| `POST /api/sessions/{id}/progress` | `{}`; reads from GitHub what became of the published issues, stores it and returns `{progress}` of the session. It writes nothing to GitHub, and calls it only if the plan has published issues. 409 for a project on GitLab or in Jira, if the issues are in another repo than the session names, or if repo or issues changed meanwhile; 404 if GitHub shows no such repo; 502, 503 or 504 if GitHub refuses, has reached its limit or is too slow. An error changes nothing. See above |
| `POST /api/sessions/{id}/feedback` | `{text, ticket}`, with an empty `ticket` for the whole, or `{text, answers}` with the number of the feedback whose question the text answers; runs one round, stores the words with what the model made of them and returns the session. 400 without text or with both `ticket` and `answers`; 404 if the plan has no such ticket or the session no such feedback; 409 before the session is published, if that feedback has no open question, or while the model works for this session; 502 if the model fails. An error changes nothing. See above |
| `PUT /api/sessions/{id}/doubles` | `{plan_sha256, repo, key, number, choice}`; stores what to do with the ticket `key` that looks like the issue `number`: `create`, `leave` or `link`. Returns the session and does not call GitHub. 400 for another choice, 404 without a plan or such a ticket, 409 if the session has another plan or repo, if the ticket has an issue already, or while the session is being published |
| `GET /api/backlog` | `{proposals}`, the oldest first. Each is a `Proposal` with the `text` of each of its `sources`, and with `repo` and `session_title` of its session, both empty if that cannot be read |
| `POST /api/backlog` | `{}`; looks for proposals with `improve.Propose` and returns the same as `GET`. Without news no model is asked. 409 while another look runs, 502 if the model fails, 503 without a model; all of them change nothing |
| `POST /api/backlog/{id}/accept` | `{}`; opens the session of the proposal and returns the proposal with the id of that session in `started`. A second call returns the same one. 404 without such a proposal, 409 if it is rejected or if its old session is gone. See above |
| `POST /api/backlog/{id}/reject` | `{reason}`; returns the proposal with the reason in `why`. 400 without a reason or with one of more than 2,000 characters, 404 without such a proposal, 409 if it is accepted |
| `POST /api/backlog/{id}/later`, `POST /api/backlog/{id}/back` | `{}`; puts the proposal off, or takes a rejection or putting off back, and returns the proposal. 404 without such a proposal, 409 if it is accepted; `later` also if it is rejected |
| `GET /api/watch` | `{working, repos, log}`: each repo with published tickets or with settings, as `{repo, on, every, calls, open, publish, last, next, used}`, where `used` is the calls of today and `next` is missing while it is off; the log has the newest look first, as `{repo, started, ended, calls, result, problem, found}` |
| `PUT /api/watch` | `{repo, on, every, calls, open, publish}`; stores the settings of that repo and returns the same as `GET`. A switch that is left out is off. 400 for limits outside of 1 to 200 calls and 1 to 50 proposals, 404 for a repo that `GET` does not name |
| `POST /api/watch/stop` | `{}`; ends what runs, turns everything off and returns the same as `GET`. 500 if that could not be stored; it is stopped all the same until the program ends |
| `GET /api/lessons` | `{rules, comparison}`. Each rule, the oldest first, is a `Rule` with `before` and `after`, each `{at_once, stuck}`. `comparison` has `at_once` and `stuck`, each with `tickets`, the averages `score`, `build` and `acceptance`, and the counts `missing` and `causes` |
| `POST /api/lessons` | `{}`; lets the model propose rules and returns the same as `GET`. 409 while another look runs or without enough results, 502 if the model fails, 503 without a model; all of them change nothing |
| `POST /api/lessons/{id}/accept`, `POST /api/lessons/{id}/reject`, `POST /api/lessons/{id}/off` | `{}`; decides about a rule and returns the same as `GET`. 404 without such a rule, 409 if 20 are accepted already, if a rule to be rejected was accepted before, or if a rule to be turned off is not accepted |

`plan_sha256` is the SHA-256 of the plan in Go's JSON encoding. The server computes it and the page sends back the one it showed.
`spec_sha256` is the same for the specification of the plan; a missing list counts as an empty one.

In the answer of `readiness`, `problems` is what `plan.Check` finds: `{key, text}`. Each of them is an error that blocks the approval, but
not saving. `scores` has `{key, score, result, problems}` of `readiness.CheckSized` for each ticket, in the order of the plan; these problems
are only warnings. `CheckSized` is `readiness.Check`, and a ticket of the size `large` also loses the points for `build`, with a text that says
how to split it, so it is not `ready` and cannot be released. `waves` holds the keys of the tickets in the waves of `plan.Order` and is empty while errors allow no order. The page
draws and approves the plan of this answer. `approve` checks both hashes and the errors again under the lock of the session.

The page shows each proposed change with what is there now and what would be there, and the buttons "Take over" and "Leave it". After
the last decision it sends the changes that were taken over in one call. It asks only when no edits are unsaved, and it drops
proposals that belong to another plan than the saved one. Above the changes it shows `left_out` under "Not done", each wish with its reason.
Without changes "Not done" stands there alone, and only if `left_out` is empty too does the page say that nothing would change. `left_out`
is not sent back.

`publish` reads the repo anew each time: `public` is true if GitHub says `private: false` or GitLab `visibility: public`, or if Jira shows the project without a token, and an answer without
that field is an error. The time
limit grows with the plan: 5 minutes, and 3 seconds for each label, issue and link. The call ends when the browser goes away. The page shows the
dry run first, says who can read the text, and creates nothing before it has shown both for the present plan and repo. While it works it reads
the session every 2 seconds; an issue with a number is done, and a ticket that was left out is not counted. For each double the dry run shows
"looks like #12", or "looks like SHOP-12", with three buttons; after a click the page stores the choice and runs the dry run again. If some issues exist and the stage is not `published`, it offers "Go on", which sends
the same call again.

The page calls `progress` when a session with published issues is opened, when its publishing ends, and every 5 minutes while it stays open.
If that fails, it says why and keeps the last known states with their time.

Notes may be UTF-8, UTF-16 with a byte order mark, or Windows-1252. Of `name` only the ending counts. The file is never written to the
disk; the session keeps its text as a message of the person.

## Settings

Flags of `ideamill serve`, each with an environment variable: `--listen` (`127.0.0.1:8480`, `IDEAMILL_LISTEN`), `--data`
(`./data`, `IDEAMILL_DATA`), `--llm` (`claude`, `IDEAMILL_LLM`), `--llm-url`
(empty, `IDEAMILL_LLM_URL`), `--model` (`IDEAMILL_MODEL`), `--review-model` (empty, `IDEAMILL_REVIEW_MODEL`), `--whisper`
(`http://127.0.0.1:8178`, `IDEAMILL_WHISPER`), `--whisper-remote` (off, `IDEAMILL_WHISPER_REMOTE`), `--gitlab-url` (empty, `IDEAMILL_GITLAB_URL`), `--gitlab-ca` (empty, `IDEAMILL_GITLAB_CA`),
`--jira-url` (empty, `IDEAMILL_JIRA_URL`), `--jira-ca` (empty, `IDEAMILL_JIRA_CA`),
`--rubric` (empty, `IDEAMILL_RUBRIC`), `--spec-rounds` (empty, `IDEAMILL_SPEC_ROUNDS`),
`--outside-port` (empty, `IDEAMILL_OUTSIDE_PORT`).
Keys only from the environment: `IDEAMILL_GITHUB_TOKEN`, `IDEAMILL_GITLAB_TOKEN`, `IDEAMILL_JIRA_TOKEN`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`.
`--llm anthropic` needs `ANTHROPIC_API_KEY` and `--model`, `--llm openai` needs `--model`; without them `serve` does not start and names
what is missing.

`--llm-url` is the address of the server for `--llm openai`, such as `http://localhost:11434/v1` for Ollama. Empty means
`https://api.openai.com/v1`. `OPENAI_API_KEY` belongs to the scheme, host and port of this address and goes nowhere else: redirects are
not followed and no proxy is used. With a key, plain `http` is only allowed to `localhost` or a loopback IP. A local server needs no key.
The page says that the words for the model stay on this machine only for `fake`, and for `openai` at `localhost` or a loopback IP. An
Ollama model whose name ends in `-cloud` or `:cloud` runs at `ollama.com`, so the page names that host.

`--review-model` names another model of the same provider for the [review](#another-look-at-the-specification) of a specification; empty means the
one of `--model`. With `--llm fake` it is a file of answers of its own. `serve` does not start with a model that it cannot use, nor with one
that sends the words to another machine, such as `big:cloud` of Ollama, while those for `--model` stay here: the page names the place by `--model`.

`--gitlab-url` is the address of the GitLab server; empty means `https://gitlab.com`. Plain `http` is only allowed to `localhost` or a loopback IP.
`--gitlab-ca` is a PEM file with the private certificate of that server, trusted beside those of the system. `serve` does not start with an
address or a file that it cannot use. `--jira-url` and `--jira-ca` are the same for the Jira server, but an empty address means that there is none.

`--rubric` is a JSON file with the points for the quality of a specification, see [above](#quality-of-a-specification); empty means the
embedded one. It is read once at the start. `serve` does not start if the points do not add up to 100, and names the sum. It also refuses
an unknown category or severity, a negative number, and a file in which the threshold or a deduction is missing.

`--spec-rounds` is how often a run [improves](#improving-a-specification) a specification at most, from 0 to 20. Empty means 3, and 0 turns it off. `serve` does not start
with another value.

`--outside-port` is the port under which a browser reaches Ideamill, when it is another one than that of `--listen`, such as the published port
of a container. The check of `Host` and `Origin` accepts it beside the port of `--listen`, for the same names of hosts, and the address printed
at the start has it. Empty means no other port. `serve` does not start with anything but a whole number from 1 to 65535.

`ideamill doctor` takes the same flags. It checks model, speech, GitHub and the data folder, prints for each what to do and ends with 1 if
one needs something. It does not check GitLab, Jira, the rubric, `--spec-rounds` and `--outside-port`. It always reports all four, also when `serve` would not start. It asks no paid question, creates no data folder and
shows no key. Each call has a limit of at most 10 seconds. `claude` is only looked up in `PATH`; `anthropic` and `openai` are asked about
their models, but only about that of `--model`. Speech that is turned off counts as fine. [container.md](container.md) describes the start with Docker Compose.

`ideamill bench` takes only `--llm`, `--llm-url` and `--model` of these, and `--out`, `--case` and `--compare`. With `--llm fake` it uses the
recorded answers of its cases and of its good specifications and not `--model`. With `--case` it plants no defects.

`ideamill demo` takes only `--listen`, which must be `localhost` or a loopback IP, and reads no setting, key or token from the environment. It
serves the page with a prepared idea, the recorded answers and the GitHub in memory. It stores its session in a new temporary folder (below
`TMPDIR`, if that is set) and removes it at the end. There is no speech and no Jira, and a project on gitlab.com is refused. The answers fit
only the prepared idea, which is opened from the step by step page, and not a Quick start. They are used up in the order of the steps; a new start brings them back. The terminal and the page say that it is a
demo, and the page opens no link to another host.
For this `server.Config` has two fields without a flag. `Demo` is what `GET /api/health` returns. `GitHubURL` is the address of a stand-in for
GitHub: `server.Run` refuses everything but plain `http` to a loopback IP, and the stand-in gets a made-up token, never the one in
`IDEAMILL_GITHUB_TOKEN`. Between two writes to it there is no pause.

Recordings stay on this machine: `serve` refuses a `--whisper` that is neither `localhost` nor a loopback IP unless `--whisper-remote`
is set. An empty `--whisper` turns speech off. A recording is held in memory only, never on the disk or in the log.

Before each recording the page asks `GET /api/health` with `missingSpeech` of `web/speech.mjs`, which every page with a microphone button can
use. Only `"speech": false` stops it: then no microphone is asked for, and `showHint` shows what `GET /api/speech` says. An error, or no answer
within 2 seconds, lets the person speak. A recording that was not written down stays in the memory of the page, for its session and its field,
until its words came, a new recording starts or the person discards it. The chat also asks when it is opened, to show its button as off.
