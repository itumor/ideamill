# From an idea to a ready specification

What happens between the first sentence and the first ticket that a factory builds, in simple words. The rules in full stand in
[architecture.md](architecture.md), and how the results are measured in [benchmark.md](benchmark.md).

## The way

| Step | What happens | Who does it |
|---|---|---|
| Interview | You say what you want, and Ideamill asks what is missing. A finished brief says the problem, the scope and what was decided | model and you |
| Plan | The brief becomes epics and tickets. Each ticket has acceptance criteria that can be checked with yes or no | model |
| Open questions | What the plan left open gets a recommended answer. In the mode `autonomous` Ideamill settles the small ones itself, and you see each answer with its reason below the plan, where you can correct it. All others wait for you there, under **Still to decide**. Improvement can bring new ones, which are settled in the same way | model and you, and Go checks that the answer stands in the tickets and nothing else is lost |
| Reading | Ideamill reads the code that the plan touches and keeps quotes as evidence. Assumptions are compared with the code | model, and Go checks each quote |
| Requirements | Each criterion is worded as a scenario of a requirement: GIVEN, WHEN, THEN and a test. A decision that is not about the program is listed with the reason, and so is a careful detail that nobody asked for | model, and Go checks that none is lost |
| Design | How it will be built, short for a small plan and complete for a risky one | model |
| Review | A look at the finished text by a model that does not know how it was made. After a change by hand it has to be reviewed again | model, and Go drops what it cannot prove |
| Improvement | What was found is corrected, and the best version stays. What only you can decide becomes a question | model, and Go refuses a change that loses something |
| Trace | Each statement is followed to its requirement, ticket, test and issue | Go |
| Score and gate | The specification gets points, and the mandatory checks run | Go |
| Files and issues | OpenSpec files, and issues that can be built without any other text | Go |

The steps up to the improvement can also run by themselves from one message: in the chat **Quick start**, the first page of Ideamill, or without a page with `POST /api/sessions/{id}/quick`. Such a run asks nothing,
settles small open questions with its own recommendation, leaves open what only you can decide, such as money or who may see something, and says for each step in one sentence what came out. It ends early if Ideamill advises against the idea, or if the
interview, the plan or the requirements fail. **Go on** in the chat, or the same call without a text, goes on where such a run ended, also after a stop or a restart, and does
not repeat what is done. Another message in the same chat changes the plan that is there, and the steps after it run again. See [One run for all steps](architecture.md#one-run-for-all-steps).

An idea without a repo skips reading the code. You approve the plan with its specification before any issue is written. In **Quick start** one button under the
roadmap does both: it approves exactly what the card shows and creates the issues, and before them a new repo if you have none and confirmed its name and who can read it. Giving tickets to a factory is a second approval.

## The numbers

Everything has a number, so that one place can point to another. Go gives them, never a model. Except for evidence, a number is never given to
something else in the same session.

| Number | Means |
|---|---|
| `S3` | a statement: one entry of the brief, such as the outcome or a decision |
| `R1` | a requirement: one thing that the system SHALL do |
| `R1.2` | the second scenario of `R1`. It names the criteria that it shows, word for word, and how it is tested |
| `E1` | evidence: a quote from the code with its file and line. A new reading of the code counts from 1 again |

`traceability.md` among the OpenSpec files has a row for each scenario, from `S3` over `R1` and `R1.2` to the ticket and the test. The issue
of a ticket shows the same numbers.

## The score

The score goes from 0 to 100. A specification starts with all points, and each finding takes some away: 4 for a major one, 1 for a
minor one, and a blocker takes all points of its category.

| Category | Points | Asks |
|---|---|---|
| Intent | 15 | Is it clear why, for whom, and how success is seen? |
| Scope | 10 | Is it clear what belongs to it and what does not? |
| Repository | 10 | Does what is said about the code rest on evidence? |
| Design | 15 | Does the design say everything that this plan needs? |
| Specification | 20 | Are the requirements complete, clear and not double? |
| Acceptance | 15 | Can somebody check them with yes or no? |
| Tasks | 10 | Can the tickets be built as they are written? |
| Trace | 5 | Does everything lead from a statement to a ticket? |

Without a repo the other categories share its 10 points. The same holds for a repo that Ideamill has just created, until a file or a commit of somebody
else is found there: then the code has to be read. No model gives points: a model can only name a finding with a quote that proves
it, and the rubric says what that costs. At least 90 points are needed.

One gap costs points once. If improving asked you about a finding, the open question costs the points. The finding stays in the list and says that
it waits for an answer. If the gap is still there after your answer, the finding costs its points again. A question that stands in the interview and in a ticket counts once.

## The gate

The gate decides whether a factory may get a ticket. It opens only if every mandatory check passes:

- The plan has a specification with at least 90 points.
- Every confirmed statement that asks for something has a requirement, and every critical requirement has a text and scenarios. A decision that is not
  about what the program does needs none. The page lists each below the requirements with the reason. If you disagree, press **It needs a requirement**.
- A requirement that nobody asked for is a gap, unless it is only a careful detail that protects something you confirmed, such as "a name with signs of
  HTML is shown as plain text". The page lists each below the requirements under **Added by Ideamill** with the reason. If you disagree, press **Nobody needs this**:
  then it is a gap again, and Ideamill does not put it back into the list.
- Every critical scenario has a condition, a result and a test, in words of its own.
- There is a success criterion.
- No question and no open point is left. The page lists the open questions of the tickets and of the improvement under **Still to decide**, with a recommended
  answer for each, and takes your answers. `POST /api/sessions/{id}/settle` does the same for a program.
- No critical assumption is refuted or unknown. A small choice is no such assumption: when Ideamill settled a small question by itself, nobody has to confirm the answer,
  and it costs no points. You see each one and can correct it. If the answer is about the code that exists, or has other words by now, it counts as an assumption.
- The trace has no critical gap, the plan has no errors, and the OpenSpec files are valid.
- The specification was not changed after its review. If it was, its points say little, because the findings belong to the older text.
  Press **Review again** beside the score. When the change is taken back, the old review counts again. A specification that was never
  reviewed is not held back by this.

**The score never outweighs a check.** With 96 points and one critical scenario without a test the gate stays closed. There is no switch to
go around it. The page names each reason with its place, and **Build** offers no ticket but says what is missing first. Publishing issues is still possible then, but no factory gets one.

Two kinds of ideas stop here on purpose. If the idea is incomplete, or if two wishes exclude each other, Ideamill asks. While the question
is open, the gate is closed and repeats the question. After the answer the same plan can get through.

## The proof

`go test ./internal/bench -run TestWay -v` takes each case of the benchmark the whole way, with recorded answers and a GitHub in memory. It
needs no network, no model and no key, and takes a few seconds. It fails if a good case misses one of these targets:

- Every acceptance criterion of the recorded plan is in the plan, in a numbered scenario, in the files and in the issue of its ticket. One that got lost is named.
- Every requirement leads to a ticket and a test, and every confirmed statement to both.
- No question is open, and the OpenSpec files pass their check.
- The score is at least 90, and the gate is open.

The incomplete idea and the contradicting wishes have to stop at the gate with their questions, and a specification with a high score and one
failed check has to be refused.

The exports of two real sessions of 2026-12-31 left criteria out. `go test ./internal/bench -run TestWayRealCases -v` prints each of their 25
criteria with its requirement and its number.

The recorded answers were written for the test, so the proof says that Ideamill loses nothing on the way and that the gate does what it
should. It does not say how good the answers of a model are. For that see [Repeat the proof with a real model](benchmark.md#repeat-the-proof-with-a-real-model).
