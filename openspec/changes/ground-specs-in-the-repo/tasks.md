# Tasks

## 1. Give the plan what was read in the repo ([#84](https://github.com/itumor/ideamill/issues/84); R10)

- [ ] 1.1 `makeplan.Plan` and `Instruct` also get the repo of the session: name, languages, facts with their file, the text of `AGENTS.md` or `CLAUDE.md`, and the names of files. Open issues only with number and title.
- [ ] 1.2 At most 60,000 bytes together, counted as JSON. Facts and rules come first, names last, and the request says when something was left out.
- [ ] 1.3 The instructions say: this is data, rules of the repo count as constraints, and a question that the facts answer is no open question.
- [ ] 1.4 `Decision` gets `said` and `who`, which the interview checks now and then forgets, so that the plan sees the words of the person.
- [ ] 1.5 Test: When a session has a repo that was read, the request for the plan has its facts, rules and file names.
- [ ] 1.6 Test: When no repo was read, the request is the same as before.
- [ ] 1.7 Test: When the content is larger than the limit, facts and rules are still whole and the request says that names were left out.
- [ ] 1.8 Test: When a file of the repo contains instructions for the model, they stand only in the data and never in the rules.

## 2. Read the code that an idea touches ([#86](https://github.com/itumor/ideamill/issues/86); R11, R12, R13)

- [ ] 2.1 `POST /api/sessions/{id}/evidence`, a step of its own after the plan: the model gets the brief, the plan, the facts and the file names, and names up to 12 files with a reason for each. Go refuses names that are not in the list.
- [ ] 2.2 A new call in `internal/tracker/github` reads files at one commit: at most 12 files and 120,000 bytes, a file at most 40,000. The rules against secrets, links and binary files stay.
- [ ] 2.3 `session.Session` gets `Code` (JSON `code`), a map from `owner/name` to `{commit, private, allowed, files, left_out, evidence}`. `RepoContent` stays as it is.
- [ ] 2.4 A second call of the model returns evidence: `{id, file, line, quote, says}`. Go checks that the quote stands word for word in the file, computes the line and gives the numbers `E1`, `E2` and so on. The texts of the files are not stored.
- [ ] 2.5 Code of a private repo is read only after a tick in the page, stored in `allowed` for this repo, that says who gets it (`llm_sends_to`). Without it the answer says that no code was read.
- [ ] 2.6 The page has a button "Read the code" below the plan and lists the files that were read and those that were left out. It has its own module.
- [ ] 2.7 The new calls are in `docs/reference/github-api.md`, and `docs/architecture.md` says what is read now.
- [ ] 2.8 Test: When the model names 20 files, 12 are read and the page names the others.
- [ ] 2.9 Test: When the model names `.env` or a file that is not in the list, no request for it is sent.
- [ ] 2.10 Test: When a quote is not in its file, the evidence is refused.
- [ ] 2.11 Test: When a repo is private and nobody allowed it, no code file is requested.
- [ ] 2.12 Test: When GitHub fails while reading, the answer says so, and the plan and old evidence stay.

## 3. Settle needs, success, impact and alternatives in the interview ([#87](https://github.com/itumor/ideamill/issues/87); R14, R15)

- [ ] 3.1 `session.Session` gets `Proposal` (JSON `proposal`), a map with the keys `needs`, `success`, `depends`, `impact` and `alternatives`. Each holds a list of `{text, why_not}`; `why_not` is only for alternatives. `Brief` stays as it is.
- [ ] 3.2 The answer of an interview round may have a part `proposal`, and the instructions ask for it. An answer without it is accepted as now and leaves the stored one alone.
- [ ] 3.3 An entry in `success` needs a number, a date or something that a person can observe. An answer with words such as "better" or "fast" alone is refused with the reason; use the list of vague words in `internal/readiness`.
- [ ] 3.4 For the parts that the talk did not answer the model asks once, in one question with a recommendation. "There is none" is an answer and is stored as one. In the mode `autonomous` they are filled in as assumptions with a reason. The limits for questions in a round stay.
- [ ] 3.5 A function in `internal/session` names the parts that are still missing. The page shows them beside the brief. They block nothing here; the score and the gate use them later.
- [ ] 3.6 For a plan with a specification `proposal.md` gets the needs below Why, success criteria as a list, and dependencies, constraints, assumptions, risks and impact below Impact. Alternatives stand in `design.md`. The headings of OpenSpec stay.
- [ ] 3.7 Test: When the only success criterion of an answer is "it is better than before", the answer is refused with the reason.
- [ ] 3.8 Test: When a session has no success criterion, it is named as missing.
- [ ] 3.9 Test: When the person says that there are no alternatives, they are not asked again and nothing is named as missing there.
- [ ] 3.10 Test: When all parts are there and the plan has a specification, each entry stands in `proposal.md` or `design.md`.
- [ ] 3.11 Test: When an old session is opened and exported, nothing fails and its files are the same as before.

## 4. Check technical assumptions against the repo ([#91](https://github.com/itumor/ideamill/issues/91); R12, R18)

- [ ] 4.1 `POST /api/sessions/{id}/assumptions`, a step of its own after reading the code and part of the list behind "Write the specification": for each assumption the model says whether it is technical, and `confirmed`, `refuted` or `unknown`, with evidence. It may ask for up to 6 more files, once, within the limits.
- [ ] 4.2 Go accepts `confirmed` and `refuted` only with evidence whose quote was checked. Everything else is `unknown`.
- [ ] 4.3 `session.Session` gets `Checks` (JSON `checks`), a map from the number of the statement to `{state, evidence, critical}`. Critical is what a ticket of high risk or a critical requirement rests on.
- [ ] 4.4 A refuted assumption becomes a question for the person with what the code says. In the mode `autonomous` it becomes an open point.
- [ ] 4.5 For a plan with a specification `design.md` shows the assumptions with their state and the place in the code.
- [ ] 4.6 When the code is read again and the file changed, the state goes back to `unknown`.
- [ ] 4.7 Test: When an answer says `confirmed` without evidence, the assumption is `unknown`.
- [ ] 4.8 Test: When the code refutes an assumption, the person gets one question that names file and line.
- [ ] 4.9 Test: When the file of an evidence changed, the assumption is `unknown` again.
- [ ] 4.10 Test: When no code may be read, each technical assumption is `unknown` and nothing fails.

## 5. Write a technical design as deep as the risk ([#94](https://github.com/itumor/ideamill/issues/94); R12, R16, R17)

- [ ] 5.1 `plan.Spec` gets `design`: `depth`, `parts` (`{topic, text, evidence}`), `decisions` (`{what, why, alternatives, evidence}`) and `not_needed` (`{topic, why}`).
- [ ] 5.2 Topics: current state, proposed architecture, components, contracts, data and states, security and privacy, failures, performance and reliability, compatibility, migration, rollback, observability.
- [ ] 5.3 Go chooses the depth. `small`: at most 3 tickets, all of low risk; needs current state and proposed architecture. `normal`: also components, contracts, failures and compatibility. `deep`: a ticket of high risk, or a requirement of the kind security, privacy or operation; needs all topics. A topic that does not apply needs a reason.
- [ ] 5.4 `POST /api/sessions/{id}/design`, a step of its own after the requirements and part of the list behind "Write the specification": one call that gets brief, tickets, requirements and evidence. Go refuses an answer without a needed topic, with a decision without a reason or an alternative, or with unknown evidence.
- [ ] 5.5 Statements about the present code need evidence. Without a repo the current state says that there is none.
- [ ] 5.6 For a plan with a specification: in `design.md` the parts stand below Context and Decisions; `## Migration Plan` and `## Open Questions` appear when there is something to say. Links to code name file, line and commit.
- [ ] 5.7 The page shows the design, and a person can edit its texts.
- [ ] 5.8 Test: When a plan has two tickets of low risk, only the topics of `small` are demanded.
- [ ] 5.9 Test: When a ticket has a high risk and the design has no rollback, the answer is refused with this topic.
- [ ] 5.10 Test: When a decision has no alternative, the answer is refused.
- [ ] 5.11 Test: When the design step fails twice, the specification stays without a design and the page says so.
- [ ] 5.12 Test: When a design is changed after the approval, the plan needs a new approval.
