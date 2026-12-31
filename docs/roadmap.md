# Roadmap

The long plan. Each ticket is an issue; the issues say what is done. A ticket starts when those that it waits for are merged.

| Milestone | What a person can do then |
|---|---|
| **M1 Talk to it** | Speak or type an idea, get challenged, and end with a brief. |
| **M2 From brief to plan** | A roadmap, epics and tickets with order and a score, edited and approved in the browser. |
| **M3 Tickets on GitHub** | Approved plans become linked issues, and ready ones go to Proofmill. |
| **M4 It improves the product** | Results and feedback become proposals for the next tickets. |
| **M5 More places** | Other models, GitLab, Jira, a container, and a guide. |

## Foundation: one program, sessions and models

M1, epic [#1](https://github.com/itumor/ideamill/issues/1). One command starts the page. Sessions survive a restart. A model answers in a fixed form.

| Ticket | What it does | Waits for |
|---|---|---|
| [#8](https://github.com/itumor/ideamill/issues/8) | Start the program and show an empty page | nothing |
| [#9](https://github.com/itumor/ideamill/issues/9) | Keep sessions in files | nothing |
| [#10](https://github.com/itumor/ideamill/issues/10) | Ask Claude Code for an answer in a fixed form | nothing |
| [#12](https://github.com/itumor/ideamill/issues/12) | Create and open sessions in the page | [#8](https://github.com/itumor/ideamill/issues/8), [#9](https://github.com/itumor/ideamill/issues/9) |

## Talk: an interview by voice or text that challenges the idea

M1, epic [#2](https://github.com/itumor/ideamill/issues/2). A person speaks, hears questions with a recommended answer, and ends with a brief or an honest no.

| Ticket | What it does | Waits for |
|---|---|---|
| [#13](https://github.com/itumor/ideamill/issues/13) | Lead one round of an interview that challenges the idea | [#9](https://github.com/itumor/ideamill/issues/9), [#10](https://github.com/itumor/ideamill/issues/10) |
| [#18](https://github.com/itumor/ideamill/issues/18) | Hold the interview in the page | [#12](https://github.com/itumor/ideamill/issues/12), [#13](https://github.com/itumor/ideamill/issues/13) |
| [#14](https://github.com/itumor/ideamill/issues/14) | Turn speech into text on this machine | [#8](https://github.com/itumor/ideamill/issues/8) |
| [#21](https://github.com/itumor/ideamill/issues/21) | Speak instead of typing | [#18](https://github.com/itumor/ideamill/issues/18), [#14](https://github.com/itumor/ideamill/issues/14) |
| [#26](https://github.com/itumor/ideamill/issues/26) | Hear the answer and talk without hands | [#21](https://github.com/itumor/ideamill/issues/21) |
| [#22](https://github.com/itumor/ideamill/issues/22) | Choose how much Ideamill decides itself | [#18](https://github.com/itumor/ideamill/issues/18) |
| [#23](https://github.com/itumor/ideamill/issues/23) | Start from notes or the transcript of a meeting | [#18](https://github.com/itumor/ideamill/issues/18) |

## Plan: roadmap, epics and tickets

M2, epic [#3](https://github.com/itumor/ideamill/issues/3). The brief becomes a long plan and small tickets that know their order, with a score that no model can talk up.

| Ticket | What it does | Waits for |
|---|---|---|
| [#15](https://github.com/itumor/ideamill/issues/15) | Check a plan without a model | [#9](https://github.com/itumor/ideamill/issues/9) |
| [#19](https://github.com/itumor/ideamill/issues/19) | Say whether a ticket is ready to be built | [#15](https://github.com/itumor/ideamill/issues/15) |
| [#24](https://github.com/itumor/ideamill/issues/24) | Make a roadmap, epics and tickets from the brief | [#13](https://github.com/itumor/ideamill/issues/13), [#19](https://github.com/itumor/ideamill/issues/19) |
| [#27](https://github.com/itumor/ideamill/issues/27) | See, change and approve the plan | [#18](https://github.com/itumor/ideamill/issues/18), [#24](https://github.com/itumor/ideamill/issues/24) |
| [#29](https://github.com/itumor/ideamill/issues/29) | Change the plan by talking | [#27](https://github.com/itumor/ideamill/issues/27) |
| [#30](https://github.com/itumor/ideamill/issues/30) | Write the specification in the format of OpenSpec | [#27](https://github.com/itumor/ideamill/issues/27) |
| [#25](https://github.com/itumor/ideamill/issues/25) | Know the repo before asking | [#18](https://github.com/itumor/ideamill/issues/18), [#11](https://github.com/itumor/ideamill/issues/11) |

## Publish: GitHub issues and the way into Proofmill

M3, epic [#4](https://github.com/itumor/ideamill/issues/4). An approved plan becomes linked issues exactly once. A second approval gives them to the factory.

| Ticket | What it does | Waits for |
|---|---|---|
| [#11](https://github.com/itumor/ideamill/issues/11) | Talk to GitHub from Go | nothing |
| [#20](https://github.com/itumor/ideamill/issues/20) | Create the issues of a plan exactly once | [#11](https://github.com/itumor/ideamill/issues/11), [#15](https://github.com/itumor/ideamill/issues/15) |
| [#31](https://github.com/itumor/ideamill/issues/31) | Publish from the page | [#27](https://github.com/itumor/ideamill/issues/27), [#20](https://github.com/itumor/ideamill/issues/20) |
| [#32](https://github.com/itumor/ideamill/issues/32) | Give ready tickets to Proofmill | [#31](https://github.com/itumor/ideamill/issues/31) |
| [#33](https://github.com/itumor/ideamill/issues/33) | Find issues that already say the same | [#31](https://github.com/itumor/ideamill/issues/31) |
| [#34](https://github.com/itumor/ideamill/issues/34) | Create the repo for a new product | [#31](https://github.com/itumor/ideamill/issues/31), [#30](https://github.com/itumor/ideamill/issues/30) |
| [#35](https://github.com/itumor/ideamill/issues/35) | Bring the specification into the repo | [#31](https://github.com/itumor/ideamill/issues/31), [#30](https://github.com/itumor/ideamill/issues/30) |

## Improve: learn from results and keep the backlog alive

M4, epic [#5](https://github.com/itumor/ideamill/issues/5). Ideamill sees what became of its tickets and proposes the next ones. A person decides.

| Ticket | What it does | Waits for |
|---|---|---|
| [#36](https://github.com/itumor/ideamill/issues/36) | See what became of the tickets | [#32](https://github.com/itumor/ideamill/issues/32) |
| [#39](https://github.com/itumor/ideamill/issues/39) | Say what is wrong with the result | [#36](https://github.com/itumor/ideamill/issues/36) |
| [#41](https://github.com/itumor/ideamill/issues/41) | Propose the next tickets from results and feedback | [#39](https://github.com/itumor/ideamill/issues/39), [#24](https://github.com/itumor/ideamill/issues/24) |
| [#42](https://github.com/itumor/ideamill/issues/42) | Decide about proposals in one backlog | [#41](https://github.com/itumor/ideamill/issues/41) |
| [#44](https://github.com/itumor/ideamill/issues/44) | Look for improvements by itself, within limits | [#42](https://github.com/itumor/ideamill/issues/42), [#31](https://github.com/itumor/ideamill/issues/31) |
| [#43](https://github.com/itumor/ideamill/issues/43) | Write better tickets after failures | [#41](https://github.com/itumor/ideamill/issues/41) |

## Reach: more models and trackers

M5, epic [#6](https://github.com/itumor/ideamill/issues/6). The same flow with other models, GitLab and Jira.

| Ticket | What it does | Waits for |
|---|---|---|
| [#16](https://github.com/itumor/ideamill/issues/16) | Use Claude with an API key | [#10](https://github.com/itumor/ideamill/issues/10) |
| [#17](https://github.com/itumor/ideamill/issues/17) | Use OpenAI, Ollama and other servers with that API | [#10](https://github.com/itumor/ideamill/issues/10) |
| [#37](https://github.com/itumor/ideamill/issues/37) | Publish to GitLab | [#32](https://github.com/itumor/ideamill/issues/32) |
| [#40](https://github.com/itumor/ideamill/issues/40) | Publish to Jira Cloud and Data Center | [#37](https://github.com/itumor/ideamill/issues/37) |

## Ship: container, guide and a proof from end to end

M5, epic [#7](https://github.com/itumor/ideamill/issues/7). Somebody else can start it in five minutes, and a test shows the whole way from idea to tickets.

| Ticket | What it does | Waits for |
|---|---|---|
| [#38](https://github.com/itumor/ideamill/issues/38) | Prove the whole way from an idea to tickets | [#32](https://github.com/itumor/ideamill/issues/32), [#14](https://github.com/itumor/ideamill/issues/14) |
| [#28](https://github.com/itumor/ideamill/issues/28) | Start everything with one command | [#21](https://github.com/itumor/ideamill/issues/21), [#16](https://github.com/itumor/ideamill/issues/16), [#17](https://github.com/itumor/ideamill/issues/17) |
| [#45](https://github.com/itumor/ideamill/issues/45) | Explain it to somebody new | [#38](https://github.com/itumor/ideamill/issues/38), [#26](https://github.com/itumor/ideamill/issues/26), [#44](https://github.com/itumor/ideamill/issues/44) |

## Left out for now

- Accounts, teams and a hosted service. One person on one machine comes first; storage and login change when several people share a server.
- Recording whole meetings. A transcript can be imported.
- Audio straight into a model. Text can be read and corrected first.
- Linear and Azure DevOps. The way that GitLab and Jira take can be used for them.
- Releasing to a factory without a person.
