# Ideamill

**Say what you want to build. Get tickets that people and coding agents can work on.**

You say one sentence in the browser. Ideamill challenges the idea or accepts it, writes down what it assumes, and splits it into a roadmap, epics
and tickets that know what they wait for. You approve, and it creates them on GitHub, GitLab or Jira.
[Proofmill](https://github.com/itumor/proofmill) can then build those on GitHub. Later Ideamill reads what became of the tickets and
proposes the next ones.

```text
voice or text -> brief -> roadmap, epics, tickets -> your approval -> GitHub issues -> Proofmill
                  ^                                                                       |
                  +------------------ what worked, what did not <-------------------------+
```

> **Status:** Quick start works, and so does the interview by typing or speaking, and making, approving and publishing the plan in the page
> and giving its tickets to Proofmill.
> Proofmill builds Ideamill from the [issues](https://github.com/itumor/ideamill/issues) of this repo.

## Quick start

You need Go 1.26 or newer, and Claude Code with a login as the model. In a copy of this repo:

```bash
go run ./cmd/ideamill serve     # prints the address of the page, usually http://127.0.0.1:8480
go run ./cmd/ideamill doctor    # in another terminal: says what is missing
```

With a key or a local model instead of Claude Code:

```bash
go run ./cmd/ideamill serve --llm anthropic --model NAME    # with ANTHROPIC_API_KEY
go run ./cmd/ideamill serve --llm openai --llm-url http://localhost:11434/v1 --model NAME    # Ollama
```

Open the address. The first page is **Quick start**: type what you want in one sentence, name a repo if you have one, and press **Send**. In the end you see
the roadmap, and one button creates the issues.

- **It decides itself** what your sentence leaves out, the epics and tickets with their order, and small open questions. Each assumption stands there with its reason.
- **It never does without you:** approve, write to GitHub, or give a ticket to a factory. What is about money, law, personal data or access stays open for you, with a recommendation. **Accept all recommendations** settles all of it with one press.
- **Its limits:** it asks nothing, so it can understand you wrongly, and a plan is only as good as the model. Read the assumptions before you press the button.

Speaking needs a speech server, and publishing needs a token for GitHub. The [guide](docs/guide.md) leads from nothing to tickets, and says
which words leave your machine.

## Step by step

Do you want to answer questions and decide each step? **Step by step** in the side bar leads there, and **Details** opens the idea of a Quick start in it.

## Other ways to start

`docker compose up` is there to start Ideamill and the speech server together at <http://localhost:8480>. It needs a key or a local model, and was
not tried as a whole yet: see [Start with Docker Compose](docs/container.md).

To try it without a model, a microphone or GitHub, run `go run ./cmd/ideamill demo` and open the address that it prints. Press **Step by step** and open
the prepared idea: the recorded answers fit only that one, not a Quick start. It has a GitHub that lives in memory. Nothing goes to the internet, and nothing is left after it ends.

## Read more

- [Guide](docs/guide.md): from the installation to tickets, and answers to common problems
- [Roadmap](docs/roadmap.md): epics, milestones and what is left out
- [Architecture](docs/architecture.md): packages, data and the API
- [Container](docs/container.md): start with one command, your data, what was not tried
- [Benchmark](docs/benchmark.md): measure whether the specifications got better or worse
- [Decisions](docs/decisions.md): what was chosen, and what was not
- [AGENTS.md](AGENTS.md): rules for everybody who changes this repo

Licence: [Apache-2.0](LICENSE). Contains [skills by Matt Pocock](third_party/mattpocock-skills/README.md) under MIT.
