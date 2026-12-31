# Decisions

| Question | Decision | Why |
|---|---|---|
| Fork a spec tool? | No, a product of its own | None of them has voice, a page for people, ticket quality or a way to hand over work |
| Interview and split into tickets | Method of [Matt Pocock's skills](../third_party/mattpocock-skills/README.md), in prompts of our own | The skills publish by themselves and expect a terminal agent. We need JSON and an approval in between |
| Specifications | File format of [OpenSpec](reference/openspec-format.md), written by us | Files stay readable by its tools. The program needs Node, so it is an optional check and not a requirement |
| Spec Kit | Only its idea of written project rules, as constraints in the brief | Its documents and its Python program are more than one person with an idea needs |
| SpecFact | Not used | It exports one issue for each change proposal. We need many linked tickets from one idea |
| Eino, LangGraph | Not used | A round is one model call with a schema. A framework is worth its weight when calls branch and pause; the session file already keeps the state |
| Speech to text | whisper.cpp server on the same machine | Speech stays on the machine. The Web Speech API of a browser may send it to a server |
| Spoken answers | `speechSynthesis` of the browser | Nothing to install. Piper is now GPL-3.0 and could come later as a separate service |
| Backend and page | Go standard library, JavaScript modules without a build | Proofmill's workers have no network and cannot download packages |
| Storage | One JSON file for each session | One person, few sessions, easy to read and to copy. A database comes when several people share a server |
| Order of tickets | Links "blocked by" on GitHub, and the label `after:KEY` for Proofmill | People see the first, the factory obeys the second |
| Publish and release | Two approvals | Creating a ticket is not the permission to build it |
