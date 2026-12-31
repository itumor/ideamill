package server

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/jira"
)

// improvable returns a published session with the feedback F1. For each title the model proposes one step that rests on it.
func improvable(t *testing.T, titles ...string) (s *Server, id string) {
	t.Helper()
	s = fakeServer(t)
	id, _ = ready(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Stage = session.StagePublished
		v.AddFeedback(session.Feedback{Said: "The mail is late", Understood: "It comes too late."})
	})
	steps := []map[string]any{}
	for _, title := range titles {
		steps = append(steps, map[string]any{
			"session": id, "kind": "repair", "title": title, "reason": "It is late.", "use": "It is on time.", "size": "small", "sources": []string{"F1"},
		})
	}
	file := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(file, []byte("["+text(t, map[string]any{"proposals": steps})+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, err := newProvider(Config{LLM: "fake", Model: file})
	if err != nil {
		t.Fatal(err)
	}
	s.provider = provider
	return s, id
}

func look(s *Server) *httptest.ResponseRecorder { return call(s, "POST", "/api/backlog", `{}`) }

func backlogOf(t *testing.T, s *Server) []backlogEntry {
	t.Helper()
	return answer[backlogAnswer](t, call(s, "GET", "/api/backlog", ""), http.StatusOK).Proposals
}

// proposed is improvable after a look with one proposal, whose id it returns.
func proposed(t *testing.T) (s *Server, old, id string) {
	t.Helper()
	s, old = improvable(t, "Send in time")
	list := answer[backlogAnswer](t, look(s), http.StatusOK).Proposals
	if len(list) != 1 {
		t.Fatalf("proposals %+v", list)
	}
	return s, old, list[0].ID
}

func decide(s *Server, id, decision, body string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/backlog/"+id+"/"+decision, body)
}

func countSessions(t *testing.T, s *Server) int {
	t.Helper()
	return len(answer[[]sessionEntry](t, call(s, "GET", "/api/sessions", ""), http.StatusOK))
}

func TestBacklogLook(t *testing.T) {
	hushLog(t)
	s, old := improvable(t, "Send in time", "Send twice")
	if list := backlogOf(t, s); list == nil || len(list) != 0 {
		t.Errorf("before the look: %+v", list)
	}
	list := answer[backlogAnswer](t, look(s), http.StatusOK).Proposals
	if len(list) != 2 || list[0].Title != "Send in time" || list[1].Title != "Send twice" {
		t.Fatalf("the look gave %+v", list)
	}
	p := backlogOf(t, s)[0]
	if p.Session != old || p.Repo != "octo/shop" || p.SessionTitle != "Plants" || p.State != improve.StateProposed {
		t.Errorf("the proposal is %+v", p)
	}
	if len(p.Sources) != 1 || p.Sources[0].ID != "F1" || !strings.Contains(p.Sources[0].Text, "The mail is late") {
		t.Errorf("its sources are %+v", p.Sources)
	}

	// The model has no answer left: without news it is not asked, and with news it fails.
	answer[backlogAnswer](t, look(s), http.StatusOK)
	change(t, s, old, func(v *session.Session) { v.AddFeedback(session.Feedback{Said: "Still late"}) })
	wantError(t, look(s), http.StatusBadGateway)
	s.provider = nil
	wantError(t, look(s), http.StatusServiceUnavailable)
	if n := len(backlogOf(t, s)); n != 2 {
		t.Errorf("%d proposals after the errors", n)
	}
}

func TestBacklogOneLookAtATime(t *testing.T) {
	s, _ := improvable(t, "Send in time")
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- look(s) }()
	<-g.started
	wantError(t, look(s), http.StatusConflict)
	close(g.open)
	answer[backlogAnswer](t, <-done, http.StatusOK)
}

func TestBacklogAccept(t *testing.T) {
	s, old, id := proposed(t)
	got := answer[backlogEntry](t, decide(s, id, "accept", `{}`), http.StatusOK)
	if got.State != improve.StateAccepted || got.Started == "" || got.Started == old {
		t.Fatalf("accepted %+v", got)
	}
	sess := read(t, s, got.Started)
	if sess.Title != "Send in time" || sess.Mode != "assisted" || sess.Repo != "octo/shop" || sess.Stage != session.StageInterview {
		t.Errorf("the session is %+v", sess)
	}
	start, ok := sess.Start[id]
	if !ok || start.Session != old || start.Reason != "It is late." || len(start.Sources) != 1 || !strings.Contains(start.Sources[0].Text, "The mail is late") {
		t.Errorf("its start is %+v", sess.Start)
	}
	if len(sess.Messages) != 0 {
		t.Errorf("the person did not say %+v", sess.Messages)
	}
	if p := backlogOf(t, s)[0]; p.State != improve.StateAccepted || p.Started != got.Started {
		t.Errorf("stored %+v", p)
	}
	wantError(t, decide(s, id, "reject", `{"reason": "No"}`), http.StatusConflict)
	wantError(t, decide(s, id, "later", `{}`), http.StatusConflict)
	wantError(t, decide(s, id, "back", `{}`), http.StatusConflict)
	for _, unknown := range []string{unknownID, "short", "..%2Fsecret"} {
		wantError(t, decide(s, unknown, "accept", `{}`), http.StatusNotFound)
	}
}

func TestBacklogSecondClick(t *testing.T) {
	s, _, id := proposed(t)
	before := countSessions(t, s)
	const clicks = 8
	done := make(chan *httptest.ResponseRecorder, clicks)
	for range clicks {
		go func() { done <- decide(s, id, "accept", `{}`) }()
	}
	started := map[string]bool{}
	for range clicks {
		started[answer[backlogEntry](t, <-done, http.StatusOK).Started] = true
	}
	if n := countSessions(t, s) - before; n != 1 || len(started) != 1 {
		t.Errorf("%d clicks opened %d sessions: %v", clicks, n, started)
	}
}

// The program can end after the session was written and before the backlog knows of it.
func TestBacklogAcceptAfterACrash(t *testing.T) {
	s, _, id := proposed(t)
	file := filepath.Join(s.cfg.Data, "backlog", "backlog.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	first := answer[backlogEntry](t, decide(s, id, "accept", `{}`), http.StatusOK).Started
	if err := os.WriteFile(file, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if again := answer[backlogEntry](t, decide(s, id, "accept", `{}`), http.StatusOK).Started; again != first {
		t.Errorf("a retry opened %s beside %s", again, first)
	}
}

func TestBacklogReject(t *testing.T) {
	s, _, id := proposed(t)
	before := countSessions(t, s)
	for _, body := range []string{`{}`, `{"reason": " \n"}`, fmt.Sprintf(`{"reason": %q}`, strings.Repeat("x", improve.MaxReason+1))} {
		wantError(t, decide(s, id, "reject", body), http.StatusBadRequest)
	}
	got := answer[backlogEntry](t, decide(s, id, "reject", `{"reason": "Too <b>dear</b>"}`), http.StatusOK)
	if got.State != improve.StateRejected || got.Why != "Too <b>dear</b>" {
		t.Errorf("rejected %+v", got)
	}
	wantError(t, decide(s, id, "accept", `{}`), http.StatusConflict)
	if n := countSessions(t, s); n != before {
		t.Errorf("%d sessions, want %d", n, before)
	}
}

func TestBacklogTakeBack(t *testing.T) {
	s, _, id := proposed(t)
	answer[backlogEntry](t, decide(s, id, "reject", `{"reason": "Too dear"}`), http.StatusOK)

	// A new start of the program finds it with the reason.
	s = newServer(s.cfg, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	list := backlogOf(t, s)
	if len(list) != 1 || list[0].ID != id || list[0].State != improve.StateRejected || list[0].Why != "Too dear" {
		t.Fatalf("the rejected one is %+v", list)
	}
	got := answer[backlogEntry](t, decide(s, id, "back", `{}`), http.StatusOK)
	if got.State != improve.StateProposed || got.Why != "" {
		t.Errorf("taken back: %+v", got)
	}
	if got := answer[backlogEntry](t, decide(s, id, "accept", `{}`), http.StatusOK); got.Started == "" {
		t.Errorf("accepted after that: %+v", got)
	}
}

func TestBacklogPutOff(t *testing.T) {
	s, _, id := proposed(t)
	if got := answer[backlogEntry](t, decide(s, id, "later", `{}`), http.StatusOK); got.State != improve.StateLater {
		t.Errorf("put off: %+v", got)
	}
	if list := backlogOf(t, s); len(list) != 1 || list[0].State != improve.StateLater {
		t.Errorf("it cannot be found again: %+v", list)
	}
	if got := answer[backlogEntry](t, decide(s, id, "back", `{}`), http.StatusOK); got.State != improve.StateProposed {
		t.Errorf("taken back: %+v", got)
	}
}

func TestBacklogAcceptPublishesNothing(t *testing.T) {
	s, _, id := proposed(t)
	h := withHub(t, s) // counts every call to GitHub
	s.openGitHub = func() (*github.Reader, error) { t.Error("GitHub was opened"); return nil, os.ErrInvalid }
	s.openGitLab = func() (*gitlab.Client, error) { t.Error("GitLab was opened"); return nil, os.ErrInvalid }
	s.openJira = func() (*jira.Client, error) { t.Error("Jira was opened"); return nil, os.ErrInvalid }

	started := answer[backlogEntry](t, decide(s, id, "accept", `{}`), http.StatusOK).Started
	sess := read(t, s, started)
	if sess.Stage != session.StageInterview || sess.Plan != nil || len(sess.Approvals) != 0 || len(sess.Issues) != 0 {
		t.Errorf("the new session is past the interview: %+v", sess)
	}
	// With a plan it still needs the approval, as every session.
	change(t, s, started, func(v *session.Session) { v.Brief.InScope = []string{reminder} })
	save(t, s, started, goodPlan())
	wantError(t, publish(s, started, report(t, s, started).Hash, "octo/shop", false), http.StatusConflict)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestBacklogModuleIsServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/backlog.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/backlog.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
