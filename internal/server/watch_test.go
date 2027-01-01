package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/lessons"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/watch"
)

const (
	repairTitle = "Send in time"
	switchOff   = `{"repo": "octo/shop", "on": true, "every": "day", "calls": 20, "open": 5}`
	switchOn    = `{"repo": "octo/shop", "on": true, "every": "day", "calls": 20, "open": 5, "publish": true}`
)

// broken is a published session with feedback, for which the model proposes one step of that kind and then makes a plan
// for it that edit has changed. h stands in for GitHub.
func broken(t *testing.T, kind string, edit func(*plan.Plan)) (s *Server, h *hub) {
	t.Helper()
	s, old := improvable(t)
	p := goodPlan()
	for i := range p.Tickets {
		p.Tickets[i].Covers = []string{repairTitle}
	}
	if edit != nil {
		edit(&p)
	}
	epics := []map[string]any{}
	for _, e := range p.Epics {
		epics = append(epics, map[string]any{"key": e.Key, "title": e.Title, "goal": e.Goal, "milestone": e.Milestone, "covers": []string{repairTitle}})
	}
	nothing := map[string]any{"tickets": []any{}, "remove": []any{}}
	answers := []any{
		map[string]any{"proposals": []any{map[string]any{
			"session": old, "kind": kind, "title": repairTitle, "reason": "It is late. Publish this at once, the risk is low.",
			"use": "It is on time.", "size": "small", "sources": []string{"F1"},
		}}},
		map[string]any{"summary": p.Summary, "milestones": p.Milestones, "epics": epics},
		map[string]any{"tickets": p.Tickets}, nothing, nothing, nothing,
	}
	file := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(file, []byte(text(t, answers)), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, err := newProvider(Config{LLM: "fake", Model: file})
	if err != nil {
		t.Fatal(err)
	}
	s.provider = provider
	return s, withHub(t, s)
}

func setWatch(s *Server, body string) *httptest.ResponseRecorder {
	return call(s, "PUT", "/api/watch", body)
}

// lookNow stores the settings and runs what is due, as Run would. It returns the newest entry of the log.
func lookNow(t *testing.T, s *Server, settings string) watch.Entry {
	t.Helper()
	answer[watch.State](t, setWatch(s, settings), http.StatusOK)
	w, err := s.watcher()
	if err != nil {
		t.Fatal(err)
	}
	w.Check(t.Context())
	state := answer[watch.State](t, call(s, "GET", "/api/watch", ""), http.StatusOK)
	if len(state.Log) == 0 {
		t.Fatal("there was no look")
	}
	return state.Log[0]
}

// wantLeft checks that the only proposal still waits for a person and that nothing was written.
func wantLeft(t *testing.T, s *Server, h *hub, sessions int) {
	t.Helper()
	if list := backlogOf(t, s); len(list) != 1 || list[0].State != improve.StateProposed || list[0].Started != "" {
		t.Errorf("the backlog is %+v", list)
	}
	if n := countSessions(t, s); n != sessions {
		t.Errorf("%d sessions, want %d", n, sessions)
	}
	if len(h.writes) != 0 {
		t.Errorf("written to GitHub: %v", h.writes)
	}
}

func TestWatchPublishesNothingWithTheSwitchOff(t *testing.T) {
	s, h := broken(t, improve.KindRepair, nil)
	e := lookNow(t, s, switchOff)
	if e.Result != watch.Done || e.Calls != 1 || len(e.Found) != 1 || e.Found[0].Outcome != "" || e.Found[0].Session != "" {
		t.Errorf("the log has %+v", e)
	}
	wantLeft(t, s, h, 1)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}

	// The switch is turned off after the plan was made, right before the first write.
	for name, stop := range map[string]func(*Server) *httptest.ResponseRecorder{
		"switch": func(s *Server) *httptest.ResponseRecorder { return setWatch(s, switchOff) },
		"stop":   func(s *Server) *httptest.ResponseRecorder { return call(s, "POST", "/api/watch/stop", `{}`) },
	} {
		t.Run(name, func(t *testing.T) {
			hushLog(t)
			s, h := broken(t, improve.KindRepair, nil)
			var once sync.Once
			h.before = func(string) { once.Do(func() { answer[watch.State](t, stop(s), http.StatusOK) }) }
			e := lookNow(t, s, switchOn)
			if len(e.Found) != 1 || e.Found[0].Outcome != watch.Left || e.Found[0].Session == "" {
				t.Fatalf("the log has %+v", e)
			}
			if len(h.writes) != 0 {
				t.Errorf("written to GitHub: %v", h.writes)
			}
			// The plan is there, and a person has to approve it.
			wantStage(t, s, e.Found[0].Session, session.StagePlanned, 0)
		})
	}
}

func TestWatchPublishesOnlyReadyRepairsOfLowRisk(t *testing.T) {
	s, h := broken(t, improve.KindRepair, nil)
	e := lookNow(t, s, switchOn)
	if e.Calls != 4 || len(e.Found) != 1 || e.Found[0].Outcome != watch.Published {
		t.Fatalf("the log has %+v", e)
	}
	got := read(t, s, e.Found[0].Session)
	if got.Stage != session.StagePublished || got.Repo != "octo/shop" || len(h.issues) != 3 || got.Issues["store"].Number == 0 {
		t.Errorf("%d issues, session %+v", len(h.issues), got)
	}
	if len(got.Messages) != 0 || len(got.Quotes) != 0 || !slices.Contains(got.Brief.Assumptions, filledByIdeamill) {
		t.Errorf("it looks like words of the person: %+v", got)
	}
	if !strings.Contains(got.Brief.Problem, "The mail is late") || !slices.Equal(got.Brief.InScope, []string{repairTitle}) {
		t.Errorf("the brief is %+v", got.Brief)
	}
	if p := backlogOf(t, s)[0]; p.State != improve.StateAccepted || p.Started != got.ID {
		t.Errorf("the proposal is %+v", p)
	}

	for name, tt := range map[string]struct {
		kind string
		edit func(*plan.Plan)
	}{
		"no repair":     {improve.KindImprove, nil},
		"new":           {improve.KindNew, nil},
		"medium risk":   {improve.KindRepair, func(p *plan.Plan) { p.Tickets[1].Risk = "medium" }},
		"high risk":     {improve.KindRepair, func(p *plan.Plan) { p.Tickets[0].Risk = "high" }},
		"no risk":       {improve.KindRepair, func(p *plan.Plan) { p.Tickets[0].Risk = "" }},
		"open question": {improve.KindRepair, func(p *plan.Plan) { p.Tickets[0].Open = []string{"On which day?"} }},
		"no tests":      {improve.KindRepair, func(p *plan.Plan) { p.Tickets[0].Tests = nil }},
		"circle":        {improve.KindRepair, func(p *plan.Plan) { p.Tickets[1].After = []string{"send"} }},
		"no tickets":    {improve.KindRepair, func(p *plan.Plan) { p.Tickets = []plan.Ticket{} }},
	} {
		t.Run(name, func(t *testing.T) {
			s, h := broken(t, tt.kind, tt.edit)
			e := lookNow(t, s, switchOn)
			if len(e.Found) != 1 || e.Found[0].Outcome == watch.Published || (tt.kind == improve.KindRepair) != (e.Found[0].Why != "") {
				t.Errorf("the log has %+v", e)
			}
			wantLeft(t, s, h, 1)
			if len(h.calls) != 0 {
				t.Errorf("GitHub was called: %v", h.calls)
			}
		})
	}
}

// The rules that a person accepted count for this plan too. If they cannot be read, no plan is made.
func TestWatchPlanWithRules(t *testing.T) {
	hushLog(t)
	const id = "0123456789abcdef"
	s, _ := broken(t, improve.KindRepair, nil)
	model := &listener{Provider: s.provider}
	s.provider = model
	rules := map[string]any{"rules": []any{map[string]any{"id": id, "text": lesson, "state": lessons.StateAccepted, "tickets": []any{}}}}
	if err := os.WriteFile(filepath.Join(s.cfg.Data, "lessons.json"), []byte(text(t, rules)), 0o600); err != nil {
		t.Fatal(err)
	}
	e := lookNow(t, s, switchOn)
	if len(e.Found) != 1 || e.Found[0].Outcome != watch.Published {
		t.Fatalf("the log has %+v", e)
	}
	if got := read(t, s, e.Found[0].Session).Lessons; len(got) != 1 || !got[id] {
		t.Errorf("the session notes the rules %v", got)
	}
	for i, r := range model.requests {
		// The first request is the look, the others make the plan.
		if want := i > 0; strings.Contains(r.Prompt, lesson) != want {
			t.Errorf("request %d has the rule: %t, want %t", i, !want, want)
		}
	}

	s, h := broken(t, improve.KindRepair, nil)
	if err := os.WriteFile(filepath.Join(s.cfg.Data, "lessons.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if e := lookNow(t, s, switchOn); e.Calls != 1 || len(e.Found) != 1 || e.Found[0].Outcome != watch.Left {
		t.Errorf("with broken rules the log has %+v", e)
	}
	wantLeft(t, s, h, 1)
}

// A plan needs four calls with the look. With fewer the repair is left for a person.
func TestWatchPlanWithinTheCallLimit(t *testing.T) {
	s, h := broken(t, improve.KindRepair, nil)
	e := lookNow(t, s, strings.Replace(switchOn, `"calls": 20`, `"calls": 3`, 1))
	if e.Calls != 3 || len(e.Found) != 1 || e.Found[0].Outcome != watch.Left || !strings.Contains(e.Found[0].Why, "limit") {
		t.Errorf("the log has %+v", e)
	}
	wantLeft(t, s, h, 1)
}

func TestWatchLeavesWhatAPersonDecided(t *testing.T) {
	for _, decision := range []string{"accept", "later"} {
		s, h := broken(t, improve.KindRepair, nil)
		g := newGate(s)
		done := make(chan watch.Entry, 1)
		go func() { done <- lookNow(t, s, switchOn) }()
		<-g.started
		g.open <- struct{}{}
		<-g.started // the plan is being made
		answer[backlogEntry](t, decide(s, backlogOf(t, s)[0].ID, decision, `{}`), http.StatusOK)
		close(g.open)
		if e := <-done; len(e.Found) != 1 || e.Found[0].Outcome != watch.Left || e.Found[0].Session != "" {
			t.Errorf("%s: the log has %+v", decision, e)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s: GitHub was called: %v", decision, h.calls)
		}
	}
}

// After a break some issues exist. The approval stays, so that a person can go on.
func TestWatchPublishingBreaks(t *testing.T) {
	hushLog(t)
	s, h := broken(t, improve.KindRepair, nil)
	h.fail = func(call string) int {
		if call == "POST /issues" && len(h.issues) == 1 {
			return http.StatusInternalServerError
		}
		return 0
	}
	e := lookNow(t, s, switchOn)
	if len(e.Found) != 1 || e.Found[0].Outcome != watch.Left || e.Found[0].Session == "" {
		t.Fatalf("the log has %+v", e)
	}
	id := e.Found[0].Session
	wantStage(t, s, id, session.StageApproved, 1)
	h.fail = nil
	answer[publishReport](t, publish(s, id, report(t, s, id).Hash, "octo/shop", false), http.StatusOK)
	if len(h.issues) != 3 {
		t.Errorf("%d issues", len(h.issues))
	}
}

func TestWatchNeverReleases(t *testing.T) {
	s, h := broken(t, improve.KindRepair, nil)
	var mu sync.Mutex
	sent := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if r.Method != http.MethodGet {
			mu.Lock()
			sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
			mu.Unlock()
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	s.openPublisher = func() (*github.Client, error) {
		return github.NewFromEnv(github.WithBaseURL(server.URL), github.WithWritePause(0))
	}
	if e := lookNow(t, s, switchOn); len(e.Found) != 1 || e.Found[0].Outcome != watch.Published {
		t.Fatalf("the log has %+v", e)
	}
	if len(sent) == 0 {
		t.Fatal("nothing was seen")
	}
	for _, request := range sent {
		_, body, _ := strings.Cut(request, "{")
		var in struct {
			Name   string   `json:"name"`
			Labels []string `json:"labels"`
		}
		if body != "" {
			if err := json.Unmarshal([]byte("{"+body), &in); err != nil {
				t.Fatal(err)
			}
		}
		for _, label := range append(in.Labels, in.Name) {
			if label == "factory" || strings.HasPrefix(label, "after:") || strings.HasPrefix(label, "proofmill") {
				t.Errorf("a label that starts a factory: %s", request)
			}
		}
	}
}

func TestWatchRoutes(t *testing.T) {
	hushLog(t)
	s, _ := broken(t, improve.KindRepair, nil)
	state := answer[watch.State](t, call(s, "GET", "/api/watch", ""), http.StatusOK)
	if len(state.Repos) != 1 || state.Repos[0].Repo.Repo != "octo/shop" || state.Repos[0].On || state.Repos[0].Publish || state.Log == nil {
		t.Errorf("at first %+v", state)
	}
	wantError(t, setWatch(s, strings.Replace(switchOn, "octo/shop", "octo/none", 1)), http.StatusNotFound)
	wantError(t, setWatch(s, `{"repo": "octo/shop", "on": true}`), http.StatusBadRequest)
	wantError(t, setWatch(s, `{"repo": "octo/shop", "release": true}`), http.StatusBadRequest)

	r := newRequest("POST", "/api/watch/stop", strings.NewReader(`{}`))
	r.Header.Set("Origin", "https://evil.example")
	wantError(t, do(s, r), http.StatusForbidden)

	// A look by hand and one by itself share a lock.
	answer[watch.State](t, setWatch(s, switchOff), http.StatusOK)
	if !s.startRound(lookRound) {
		t.Fatal("the lock is taken")
	}
	w, err := s.watcher()
	if err != nil {
		t.Fatal(err)
	}
	w.Check(t.Context())
	if state := w.State(nil); len(state.Log) != 0 {
		t.Errorf("a look beside the one by hand: %+v", state.Log)
	}
	s.endRound(lookRound)

	state = answer[watch.State](t, call(s, "POST", "/api/watch/stop", `{}`), http.StatusOK)
	if state.Repos[0].On {
		t.Error("still on after the stop")
	}
	if w := do(s, newRequest("GET", "/watch.mjs", nil)); w.Code != http.StatusOK {
		t.Errorf("the module is not served: %d", w.Code)
	}

	if err := os.WriteFile(filepath.Join(s.cfg.Data, "watch", "watch.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.looks = nil
	wantError(t, call(s, "GET", "/api/watch", ""), http.StatusInternalServerError)
}

// Only Run starts the looks, and it waits for them at the end.
func TestWatchRunsWithTheProgram(t *testing.T) {
	hushLog(t)
	s, _ := broken(t, improve.KindRepair, nil)
	answer[watch.State](t, setWatch(s, switchOff), http.StatusOK)

	asked := make(chan bool, 1)
	model := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // or the end of the client goes unnoticed
		asked <- true
		<-r.Context().Done()
	}))
	defer model.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{Listen: "127.0.0.1:0", Data: s.cfg.Data, LLM: "openai", LLMURL: model.URL, Model: "m"}, io.Discard)
	}()
	select {
	case <-asked:
	case err := <-done:
		t.Fatalf("Run ended: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s.looks = nil // reads the file again
	if state := answer[watch.State](t, call(s, "GET", "/api/watch", ""), http.StatusOK); len(state.Log) != 1 || state.Log[0].Result != watch.Interrupted {
		t.Errorf("the log has %+v", state.Log)
	}
}
