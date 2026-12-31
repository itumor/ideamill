package doctor

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	modelKey = "dummy"
	token    = "fake"
)

// world is a machine on which every part is there. A test takes one away.
type world struct {
	settings Settings
	outside  outside
	env      map[string]string
	api      http.HandlerFunc // Anthropic and a server like that of OpenAI
	github   http.HandlerFunc
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{env: map[string]string{
		"ANTHROPIC_API_KEY": modelKey, "OPENAI_API_KEY": modelKey, github.TokenVariable: token,
	}}
	w.api = func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/models/m" && r.Header.Get("X-Api-Key") == modelKey:
			io.WriteString(rw, `{"id":"m"}`)
		case r.URL.Path == "/v1/models" && r.Header.Get("Authorization") == "Bearer "+modelKey:
			io.WriteString(rw, `{"data":[{"id":"m:latest"}]}`)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
	}
	w.github = func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/user" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
		io.WriteString(rw, `{"id":5,"login":"octocat"}`)
	}
	serve := func(h func() http.HandlerFunc) string {
		s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { h()(rw, r) }))
		t.Cleanup(s.Close)
		return s.URL
	}
	api := serve(func() http.HandlerFunc { return w.api })
	hub := serve(func() http.HandlerFunc { return w.github })
	whisper := serve(func() http.HandlerFunc { return func(http.ResponseWriter, *http.Request) {} })
	w.settings = Settings{
		LLM: "claude", Model: "m", LLMURL: api + "/v1", Whisper: whisper, Data: t.TempDir(),
		Getenv: func(k string) string { return w.env[k] },
	}
	w.outside = outside{
		anthropic: api, github: []github.Option{github.WithBaseURL(hub)}, limit: 10 * time.Second,
		lookPath: func(string) (string, error) { return "/bin/claude", nil },
	}
	return w
}

// run returns the results by part and the printed text.
func (w *world) run(t *testing.T) (map[string]Result, string, bool) {
	t.Helper()
	results := check(t.Context(), w.settings, w.outside)
	var out bytes.Buffer
	all, err := Print(&out, results)
	if err != nil {
		t.Fatal(err)
	}
	byPart := map[string]Result{}
	for _, r := range results {
		byPart[strings.ToLower(r.Part)] = r
		if !strings.Contains(out.String(), r.Part) {
			t.Errorf("%s is not printed:\n%s", r.Part, out.String())
		}
	}
	if len(results) != 4 || len(byPart) != 4 {
		t.Errorf("got %d results, want one for each of the four parts", len(results))
	}
	for _, secret := range []string{modelKey, token} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("the output shows a key:\n%s", out.String())
		}
	}
	return byPart, out.String(), all
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func TestDoctorAllThere(t *testing.T) {
	for _, llm := range []string{"", "claude", "anthropic", "openai", "fake"} {
		w := newWorld(t)
		w.settings.LLM = llm
		if _, out, all := w.run(t); !all {
			t.Errorf("%q: something is missing:\n%s", llm, out)
		}
		entries, err := os.ReadDir(w.settings.Data)
		if err != nil || len(entries) != 0 {
			t.Errorf("the data folder was changed: %v, %v", entries, err)
		}
	}
}

// Each group takes one part away. The other three must still be there.
func TestDoctorMissing(t *testing.T) {
	type missing struct {
		name string
		take func(*testing.T, *world)
		want []string // what the text says
	}
	for part, cases := range map[string][]missing{
		"model": {
			{"no Claude Code", func(_ *testing.T, w *world) {
				w.outside.lookPath = func(string) (string, error) { return "", errors.New("not found") }
			}, []string{"container has no Claude Code", "ANTHROPIC_API_KEY", "local model"}},
			{"refused by serve", func(_ *testing.T, w *world) {
				w.settings.LLM, w.settings.ModelErr = "anthropic", errors.New("needs a key")
			}, []string{"needs a key", "ANTHROPIC_API_KEY", "--model"}},
			{"wrong key", func(_ *testing.T, w *world) {
				w.settings.LLM, w.api = "anthropic", status(401)
			}, []string{"refuses the key", "ANTHROPIC_API_KEY"}},
			{"unknown model", func(_ *testing.T, w *world) {
				w.settings.LLM, w.api = "anthropic", status(404)
			}, []string{"does not know the model m", "IDEAMILL_MODEL"}},
			{"Anthropic is away", func(_ *testing.T, w *world) {
				w.settings.LLM, w.outside.anthropic = "anthropic", "http://127.0.0.1:1"
			}, []string{"cannot be reached"}},
			{"a redirect", func(_ *testing.T, w *world) {
				w.settings.LLM = "openai"
				w.api = func(rw http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/v1/models" {
						t.Errorf("the redirect to %s was followed", r.URL.Path)
					}
					http.Redirect(rw, r, "/other", http.StatusFound)
				}
			}, []string{"status 302", "--llm-url"}},
			{"local model is away", func(_ *testing.T, w *world) {
				w.settings.LLM, w.settings.LLMURL = "openai", "http://127.0.0.1:1/v1"
			}, []string{"http://127.0.0.1:1/v1", "host.docker.internal"}},
			{"no answer in time", func(_ *testing.T, w *world) {
				w.settings.LLM, w.outside.limit = "openai", 200*time.Millisecond
				w.api = func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
			}, []string{"no answer within 200ms"}},
		},
		"speech": {
			{"no server", func(_ *testing.T, w *world) { w.settings.Whisper = "http://127.0.0.1:1" },
				[]string{"http://127.0.0.1:1", "whisper-server"}},
			{"another machine", func(_ *testing.T, w *world) { w.settings.Whisper = "http://192.0.2.1:8178" },
				[]string{"--whisper-remote"}},
			{"no address", func(_ *testing.T, w *world) { w.settings.Whisper = "rubbish" },
				[]string{"IDEAMILL_WHISPER"}},
		},
		"github": {
			{"no token", func(_ *testing.T, w *world) { delete(w.env, github.TokenVariable) },
				[]string{github.TokenVariable, "public_repo"}},
			{"wrong token", func(_ *testing.T, w *world) { w.github = status(401) },
				[]string{github.TokenVariable, "new token"}},
			{"GitHub is away", func(_ *testing.T, w *world) {
				w.outside.github = []github.Option{github.WithBaseURL("http://127.0.0.1:1")}
			}, []string{"https://api.github.com"}},
		},
		"data": {
			{"no folder", func(t *testing.T, w *world) {
				w.settings.Data = filepath.Join(w.settings.Data, "none")
				t.Cleanup(func() {
					if _, err := os.Stat(w.settings.Data); err == nil {
						t.Error("doctor created the folder")
					}
				})
			}, []string{"none does not exist", "IDEAMILL_DATA"}},
			{"a file", func(t *testing.T, w *world) {
				w.settings.Data = writeFile(t, w.settings.Data, "file")
			}, []string{"is no folder"}},
			{"sessions cannot be written", func(t *testing.T, w *world) {
				writeFile(t, w.settings.Data, "sessions")
			}, []string{"cannot be written"}},
		},
	} {
		t.Run(part, func(t *testing.T) {
			for _, tt := range cases {
				t.Run(tt.name, func(t *testing.T) {
					w := newWorld(t)
					tt.take(t, w)
					results, out, all := w.run(t)
					if all {
						t.Error("nothing is reported as missing")
					}
					for name, r := range results {
						if r.OK != (name != part) {
							t.Errorf("%s: ok is %v", name, r.OK)
						}
					}
					if results[part].Do == "" {
						t.Error("it does not say what to do")
					}
					for _, want := range tt.want {
						if !strings.Contains(out, want) {
							t.Errorf("%q is missing in:\n%s", want, out)
						}
					}
				})
			}
		})
	}
}

func writeFile(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDoctorHints(t *testing.T) {
	w := newWorld(t)
	w.settings.LLM, w.settings.Model, w.settings.Whisper = "openai", "other", ""
	_, out, all := w.run(t)
	if !all || !strings.Contains(out, "does not list the model other") || !strings.Contains(out, "turned off") {
		t.Errorf("ok %v:\n%s", all, out)
	}
}

func TestPrintKeepsControlCharactersOut(t *testing.T) {
	var out bytes.Buffer
	if _, err := Print(&out, []Result{{Part: "GitHub", OK: true, Found: "a\x1b[2J\nb"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("got %q", out.String())
	}
}
