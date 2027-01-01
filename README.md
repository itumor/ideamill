# Ideamill

**Say what you want to build. Get tickets that people and coding agents can work on.**

You talk to Ideamill in the browser. It asks back, challenges the idea or accepts it, writes down what you decided,
and splits it into a roadmap, epics and tickets that know what they wait for. You approve, and it creates them on GitHub, GitLab or Jira.
[Proofmill](https://github.com/itumor/proofmill) can then build those on GitHub. Later Ideamill reads what became of the tickets and
proposes the next ones.

```text
voice or text -> interview -> brief -> roadmap, epics, tickets -> your approval -> GitHub issues -> Proofmill
                     ^                                                                                 |
                     +------------------------ what worked, what did not <-----------------------------+
```

> **Status:** the interview by typing or speaking works, and so does making, approving and publishing the plan in the page
> and giving its tickets to Proofmill.
> Proofmill builds Ideamill from the [issues](https://github.com/itumor/ideamill/issues) of this repo.

## Start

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

Speaking needs a speech server, and publishing needs a token for GitHub. **The [guide](docs/guide.md) leads from nothing to tickets**, and says
which words leave your machine.

`docker compose up` is there to start Ideamill and the speech server together at <http://localhost:8480>. It needs a key or a local model, and was
not tried as a whole yet: see [Start with Docker Compose](docs/container.md).

To try it without a model, a microphone or GitHub, run `go run ./cmd/ideamill demo` and open the address that it prints. It has a prepared idea,
recorded answers and a GitHub that lives in memory. Nothing goes to the internet, and nothing is left after it ends.

## Read more

- [Guide](docs/guide.md): from the installation to tickets, and answers to common problems
- [Roadmap](docs/roadmap.md): epics, milestones and what is left out
- [Architecture](docs/architecture.md): packages, data and the API
- [Container](docs/container.md): start with one command, your data, what was not tried
- [Benchmark](docs/benchmark.md): measure whether the specifications got better or worse
- [Decisions](docs/decisions.md): what was chosen, and what was not
- [AGENTS.md](AGENTS.md): rules for everybody who changes this repo

Licence: [Apache-2.0](LICENSE). Contains [skills by Matt Pocock](third_party/mattpocock-skills/README.md) under MIT.
