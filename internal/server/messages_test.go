package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

const askRound = `{
	"say": "That can mean many things.", "against": "A shared list may be enough.", "verdict": "ask", "reason": "", "exists": "",
	"questions": [
		{"title": "Who", "text": "Is it for your own team first?", "recommended": "Only for your own team."},
		{"title": "Where", "text": "Should it live in the chat?", "recommended": "In the chat you use."}
	],
	"brief": {"problem": "Plants die.", "users": "", "outcome": "", "in_scope": [], "out_of_scope": [], "constraints": [],
		"decisions": [], "assumptions": ["The team has a chat."], "risks": [], "terms": []}
}`

const readyRound = `{
	"say": "Clear and small. Go.", "against": "", "verdict": "ready", "reason": "", "exists": "", "questions": [],
	"brief": {"problem": "Plants die.", "users": "One team", "outcome": "No plant dies in a month.",
		"in_scope": ["One reminder each Monday"], "out_of_scope": ["An app"], "constraints": [],
		"decisions": [{"what": "Only for the own team", "why": "Start small", "said": "Only for your own team."}],
		"assumptions": ["The team has a chat."], "risks": ["Nobody reads it"], "terms": []}
}`

// fakeServer is a server with --llm fake and these answers.
func fakeServer(t *testing.T, answers ...string) *Server {
	t.Helper()
	file := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(file, []byte("["+strings.Join(answers, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Listen: testListen, Data: t.TempDir(), LLM: "fake", Model: file}
	return newServer(cfg, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
}

func say(s *Server, id, text string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"text": text}) // cannot fail
	return call(s, "POST", "/api/sessions/"+id+"/messages", string(body))
}

func read(t *testing.T, s *Server, id string) session.Session {
	t.Helper()
	return answer[session.Session](t, call(s, "GET", "/api/sessions/"+id, ""), http.StatusOK)
}

// hushLog keeps expected errors out of the output of the tests.
func hushLog(t *testing.T) *bytes.Buffer {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &out
}

func TestMessagesTwoRounds(t *testing.T) {
	s := fakeServer(t, askRound, readyRound)
	id := create(t, s, `{"title": "Plants"}`).ID

	first := answer[session.Session](t, say(s, id, "Something with reminders"), http.StatusOK)
	if len(first.Messages) != 2 || first.Messages[0].Text != "Something with reminders" || first.Messages[1].Role != "ideamill" {
		t.Fatalf("messages %+v", first.Messages)
	}
	if len(first.Questions) != 2 || first.Brief.Problem != "Plants die." || len(first.Brief.Decisions) != 0 {
		t.Errorf("after the first round: %+v", first)
	}

	// As the page words it.
	second := answer[session.Session](t, say(s, id, "Yes to all:\n- Who: Only for your own team.\n- Where: In the chat you use."), http.StatusOK)
	if len(second.Messages) != 4 || len(second.Questions) != 0 || second.Title != "Plants" {
		t.Errorf("after the second round: %+v", second)
	}
	want := session.Brief{
		Problem: "Plants die.", Users: "One team", Outcome: "No plant dies in a month.",
		InScope: []string{"One reminder each Monday"}, OutOfScope: []string{"An app"}, Constraints: []string{},
		Decisions:   []session.Decision{{What: "Only for the own team", Why: "Start small"}},
		Assumptions: []string{"The team has a chat."}, Risks: []string{"Nobody reads it"}, Terms: []session.Term{},
	}
	if !reflect.DeepEqual(second.Brief, want) {
		t.Errorf("brief %+v, want %+v", second.Brief, want)
	}
	if got := read(t, s, id); !reflect.DeepEqual(got, second) {
		t.Errorf("stored %+v, answered %+v", got, second)
	}
}

// gate is a model that waits in each call until the test lets it go on.
type gate struct {
	llm.Provider
	started chan struct{}
	open    chan struct{}
}

func (g gate) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	g.started <- struct{}{}
	select {
	case <-g.open:
		return g.Provider.Complete(ctx, r)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newGate(s *Server) gate {
	g := gate{s.provider, make(chan struct{}, 8), make(chan struct{})}
	s.provider = g
	return g
}

func TestMessagesSecondWhileRunning(t *testing.T) {
	s := fakeServer(t, askRound, askRound, readyRound)
	id := create(t, s, `{"title": "Plants"}`).ID
	other := create(t, s, `{"title": "Other"}`).ID
	g := newGate(s)

	running := make(chan *httptest.ResponseRecorder, 2)
	go func() { running <- say(s, id, "first") }()
	<-g.started
	wantError(t, say(s, id, "second"), http.StatusConflict)
	// The model does not hold the lock of the session, and another session is free.
	answer[session.Session](t, call(s, "PATCH", "/api/sessions/"+id, `{"title": "Renamed"}`), http.StatusOK)
	go func() { running <- say(s, other, "elsewhere") }()
	<-g.started
	close(g.open)
	for range 2 {
		if w := <-running; w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
	}

	got := read(t, s, id)
	if len(got.Messages) != 2 || got.Messages[0].Text != "first" || len(got.Questions) != 2 || got.Title != "Renamed" {
		t.Errorf("after the refused message: %+v", got)
	}
	again := answer[session.Session](t, say(s, id, "Only for your own team."), http.StatusOK)
	if len(again.Messages) != 4 || again.Messages[2].Text != "Only for your own team." {
		t.Errorf("after sending it again: %+v", again.Messages)
	}
}

func TestMessagesModelFails(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, askRound, `{}`, `{}`, readyRound)
	id := create(t, s, `{"title": "Plants"}`).ID
	before := answer[session.Session](t, say(s, id, "Reminders"), http.StatusOK)

	wantError(t, say(s, id, "Only for your own team."), http.StatusBadGateway) // two bad answers
	if got := read(t, s, id); !reflect.DeepEqual(got, before) {
		t.Errorf("the session changed: %+v, before %+v", got, before)
	}
	answer[session.Session](t, say(s, id, "Only for your own team."), http.StatusOK) // the session is free again
	wantError(t, say(s, id, "more"), http.StatusBadGateway)                          // no answer left
}

func TestMessagesBadInput(t *testing.T) {
	s := fakeServer(t)
	id := create(t, s, `{"title": "Plants"}`).ID
	path := "/api/sessions/" + id + "/messages"
	for _, body := range []string{``, `{}`, `{"text": ""}`, `{"text": " \n"}`, `{"text": 1}`, `{"text": "a", "role": "ideamill"}`} {
		wantError(t, call(s, "POST", path, body), http.StatusBadRequest)
	}
	for _, id := range []string{unknownID, "short", "..%2Fsecret"} {
		wantError(t, call(s, "POST", "/api/sessions/"+id+"/messages", `{"text": "a"}`), http.StatusNotFound)
	}
	s.provider = nil
	wantError(t, say(s, id, "a"), http.StatusServiceUnavailable)
	if got := read(t, s, id); len(got.Messages) != 0 {
		t.Errorf("messages %+v", got.Messages)
	}
}

func TestMessagesEndWithProgram(t *testing.T) {
	out := hushLog(t)
	s := fakeServer(t, askRound)
	life, end := context.WithCancel(t.Context())
	defer end()
	s.life = life
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- say(s, id, "first") }()
	<-g.started
	end()
	wantError(t, <-done, http.StatusBadGateway)
	if out.Len() != 0 {
		t.Errorf("a normal end is logged: %s", out)
	}
}

func TestMessagesDeadline(t *testing.T) {
	s := fakeServer(t, askRound)
	id := create(t, s, `{"title": "Plants"}`).ID
	w := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	enough := time.Now().Add(2 * modelTimeout)
	s.handler().ServeHTTP(w, newRequest("POST", "/api/sessions/"+id+"/messages", strings.NewReader(`{"text": "a"}`)))
	if w.Code != http.StatusOK || !w.read.After(enough) || !w.write.After(enough) {
		t.Errorf("status %d, read until %v, write until %v, want both after %v", w.Code, w.read, w.write, enough)
	}
}

func TestProviderChoice(t *testing.T) {
	file := fakeServer(t, askRound).cfg.Model
	for _, tt := range []struct {
		llm, model string
		want       llm.Provider // only the type counts
		problem    string
	}{
		{"", "", &llm.Claude{}, ""},
		{"claude", "opus", &llm.Claude{}, ""},
		{"fake", file, &llm.Fake{}, ""},
		{"fake", "", nil, "--model"},
		{"fake", file + ".missing", nil, "--model"},
		{"Claude", "", nil, "--llm"},
		{"openai", "", nil, "--llm"},
	} {
		cfg := Config{Listen: "127.0.0.1:0", Data: filepath.Join(t.TempDir(), "data"), LLM: tt.llm, Model: tt.model}
		got, err := newProvider(cfg)
		if tt.problem == "" {
			if err != nil || reflect.TypeOf(got) != reflect.TypeOf(tt.want) {
				t.Errorf("%q: got %T and error %v, want %T", tt.llm, got, err, tt.want)
			}
			if c, ok := got.(*llm.Claude); ok && c.Model != tt.model {
				t.Errorf("%q: model %q, want %q", tt.llm, c.Model, tt.model)
			}
			continue
		}
		if err == nil || got != nil || !strings.Contains(err.Error(), tt.problem) {
			t.Errorf("%q with model %q: got %v and error %v, want an error about %s", tt.llm, tt.model, got, err, tt.problem)
		}
		// Run refuses it before it touches anything.
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := Run(ctx, cfg, io.Discard); err == nil || !strings.Contains(err.Error(), tt.problem) {
			t.Errorf("Run with %q: error %v", tt.llm, err)
		}
		cancel()
		if _, err := os.Stat(cfg.Data); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Run with %q made the data folder", tt.llm)
		}
	}
}

func TestInterviewModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/interview.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/interview.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
