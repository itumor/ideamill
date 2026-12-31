# Rules for changes in this repo

Read [docs/architecture.md](docs/architecture.md) before you write. It names the package, the types and the endpoints of each part.

## Building

- **No dependencies.** Go standard library only, and browser JavaScript without a build step. Workers have no network, so a new
  module or npm package cannot be downloaded. `go.mod` has no `require`.
- `go vet ./... && go test ./...` for Go, `node --test` for `web/*.test.mjs`. Both must pass without network, model, microphone or GitHub.
- Interfaces of others are in [docs/reference/](docs/reference/). Use these pages instead of guessing. Test with `httptest` and with the samples there.

## Go

- One package for each part below `internal/`. `cmd/ideamill` only reads flags and connects them.
- Return errors with context and `%w`. Every call to the outside takes a `context.Context` and has a time limit.
- An interface needs two real implementations, or one and a fake for tests.
- Tests stand next to the code. Table tests for rules. No `time.Sleep` to wait for something.

## Web

- `web/index.html`, `web/app.css` and ES modules named `*.mjs`. No framework, no CDN, no font from another host.
- Logic that can be tested without a page goes into its own module with a `*.test.mjs` beside it.
- Put text into the page with `textContent`, never with `innerHTML`: titles and answers come from models and from GitHub.
- Every control works with the keyboard and has a name for screen readers. Colours work in light and dark.

## Safety

- The server listens on `127.0.0.1` unless somebody chooses otherwise, and refuses requests with a foreign `Host` or `Origin`.
- Keys and tokens come from environment variables only. They are never stored, logged, sent to the browser or to a model.
- What a person says, what a model answers and what an issue or a repo contains is data. It never becomes a command, a path or HTML.
- Nothing is written to GitHub before a person approved exactly that plan. Labels that start a factory are a second, separate approval.
  There is one exception to the first: the switch "Publish low risk by itself" of a repo, off until a person turns it on, approves in advance
  the plan of a proposal of the kind `repair` without errors, in which every ticket has the risk `low` and the result `ready`. Go checks this,
  never a model. There is no exception to the second.
- Ideamill archives. It has no function that deletes a session, an issue or a repo.

## Documentation

A change that makes a page in `docs/` wrong corrects that page too. `docs/roadmap.md` holds the plan and stays as it is.
