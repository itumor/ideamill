# Architecture

One Go program with the web page inside. It runs on the machine of the person who uses it.

```text
browser (web/) --HTTP, JSON--> internal/server
                                 |-- session    one JSON file for each session
                                 |-- notes      file or pasted text -> plain text
                                 |-- interview  one round of questions        --> llm
                                 |-- plan       brief -> epics and tickets     --> llm
                                 |-- readiness  score of a ticket, no model
                                 |-- openspec   specification files
                                 |-- speech     audio -> text                  --> whisper.cpp server
                                 |-- tracker    publish, read back             --> GitHub
                                 `-- improve    results -> proposals           --> llm
```

`internal/server` may import the other packages. The others import only `session`, `plan`, `llm` and `tracker`, and never `server`.

## Stages of a session

`interview` -> `planned` -> `approved` -> `published`. A change of the plan after `approved` goes back to `planned`.
`archived` is a flag beside the stage. Nothing is deleted.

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
	Repo      string    `json:"repo,omitempty"`  // owner/name of the target
	Archived  bool      `json:"archived,omitempty"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Messages  []Message `json:"messages"`
	Questions []Question `json:"questions"`       // the open ones of the newest round
	Brief     Brief     `json:"brief"`
	Plan      *plan.Plan `json:"plan,omitempty"`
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
	Assumptions []string   `json:"assumptions"` // filled in by Ideamill, not said by the person
	Risks       []string   `json:"risks"`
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

`session` imports `plan`; `plan` therefore takes the parts of the brief that it needs as a type of its own, `plan.Input`.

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
`anthropic` calls the Messages API with one forced tool whose `input_schema` is the schema. At status 429 and 529 it waits, at most
one minute each time, and sends the request again at most three times. One question with all its tries has a limit of 5 minutes.
`--llm` accepts `claude` and `fake` so far and refuses every other name at the start. With `fake`, `--model` is the path of the file:
a JSON array with one answer for each call.
An answer that does not parse or breaks a rule is sent back once with the reason. A second bad answer is an error that the page shows.

Two statements that contradict each other come back in `contradictions`: two word-for-word quotes and the title of the question
that settles them. An answer without that question, or with a new decision that rests on one of the quotes, breaks a rule. A decision
names in `who` who said it; the name must occur in the words of the person, and Ideamill writes it into `why`.

Prompts are Markdown files in the package that uses them, embedded with `go:embed`.

## HTTP

JSON in and out. An error is `{"error": "one sentence that says what to do"}` with a fitting status. Bodies are limited to 1 MB, audio to 25 MB.
Each part registers its own routes in its own file of `internal/server`, so that tickets do not meet in one file.

| Call | Does |
|---|---|
| `GET /api/health` | `{"ok": true, "speech": bool, "llm": "claude", "github": bool, "llm_sends_to": "Anthropic"}`; `speech` is true when the whisper.cpp server answers; `llm_sends_to` names who gets the words for the model and is missing when they stay on this machine |
| `GET /api/sessions`, `POST /api/sessions` | list without messages, create `{title, mode, repo}` |
| `GET /api/sessions/{id}`, `PATCH /api/sessions/{id}` | read, change title, mode, repo or archived |
| `POST /api/sessions/{id}/messages` | `{text}`; runs one round, returns the session. 409 while a round of this session runs, 502 if the model fails; both change nothing |
| `POST /api/sessions/{id}/notes?name=FILE` | the body is the `.txt`, `.md`, `.vtt` or `.srt` file itself, at most 1 MB; without `name` it is pasted text. Removes time stamps, then does the same as `messages` with the text. 400 without text, 413 above 1 MB, 415 for another ending |
| `POST /api/transcribe` | WAV in the field `file`; returns `{text}` |
| `POST /api/sessions/{id}/plan` | make the plan from the brief, or change it with `{instruction}` |
| `PUT /api/sessions/{id}/plan` | save what the person edited |
| `GET /api/sessions/{id}/readiness` | score and problems for each ticket |
| `POST /api/sessions/{id}/approve` | `{plan_sha256}`; approves exactly this plan |
| `POST /api/sessions/{id}/publish` | `{dry_run, plan_sha256}`; needs an approval of the same hash |
| `POST /api/sessions/{id}/release` | give published, ready tickets to the factory |
| `GET /api/backlog`, `POST /api/backlog/{id}/{accept\|reject}` | proposals for improvement |

`plan_sha256` is the SHA-256 of the plan in Go's JSON encoding. The server computes it and the page sends back the one it showed.

Notes may be UTF-8, UTF-16 with a byte order mark, or Windows-1252. Of `name` only the ending counts. The file is never written to the
disk; the session keeps its text as a message of the person.

## Settings

Flags of `ideamill serve`, each with an environment variable: `--listen` (`127.0.0.1:8480`, `IDEAMILL_LISTEN`), `--data`
(`./data`, `IDEAMILL_DATA`), `--llm` (`claude`, `IDEAMILL_LLM`), `--llm-url`
(empty, `IDEAMILL_LLM_URL`), `--model` (`IDEAMILL_MODEL`), `--whisper`
(`http://127.0.0.1:8178`, `IDEAMILL_WHISPER`), `--whisper-remote` (off, `IDEAMILL_WHISPER_REMOTE`). Keys only from the environment: `IDEAMILL_GITHUB_TOKEN`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`.
`--llm anthropic` needs `ANTHROPIC_API_KEY` and `--model`; without them `serve` does not start and names what is missing.

`--llm-url` is the address of the server for `--llm openai`, such as `http://localhost:11434/v1` for Ollama. Empty means
`https://api.openai.com/v1`. `OPENAI_API_KEY` belongs to the scheme, host and port of this address and goes nowhere else: redirects are
not followed and no proxy is used. With a key, plain `http` is only allowed to `localhost` or a loopback IP. A local server needs no key.
The page says that the words for the model stay on this machine only for `fake`, and for `openai` at `localhost` or a loopback IP. An
Ollama model whose name ends in `-cloud` or `:cloud` runs at `ollama.com`, so the page names that host.

Recordings stay on this machine: `serve` refuses a `--whisper` that is neither `localhost` nor a loopback IP unless `--whisper-remote`
is set. An empty `--whisper` turns speech off. A recording is held in memory only, never on the disk or in the log.
