# Ideamill

**Say what you want to build. Get tickets that people and coding agents can work on.**

You talk to Ideamill in the browser. It asks back, challenges the idea or accepts it, writes down what you decided,
and splits it into a roadmap, epics and tickets that know what they wait for. You approve, and it creates them on GitHub.
[Proofmill](https://github.com/itumor/proofmill) can then build them. Later Ideamill reads what became of the tickets and
proposes the next ones.

```text
voice or text -> interview -> brief -> roadmap, epics, tickets -> your approval -> GitHub issues -> Proofmill
                     ^                                                                                 |
                     +------------------------ what worked, what did not <-----------------------------+
```

> **Status:** planned, not built yet. Proofmill builds it from the [issues](https://github.com/itumor/ideamill/issues) of this repo.

## Read more

- [Roadmap](docs/roadmap.md): epics, milestones and what is left out
- [Architecture](docs/architecture.md): packages, data and the API
- [Decisions](docs/decisions.md): what was chosen, and what was not
- [AGENTS.md](AGENTS.md): rules for everybody who changes this repo

Licence: [Apache-2.0](LICENSE). Contains [skills by Matt Pocock](third_party/mattpocock-skills/README.md) under MIT.
