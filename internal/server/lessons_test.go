package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/lessons"
	"github.com/itumor/ideamill/internal/session"
)

const lesson = "Build one thing in each ticket."

// taught returns a server with a published session of three tickets, two of which got stuck. The model has the answers.
func taught(t *testing.T, answers ...string) (*Server, *listener) {
	t.Helper()
	s := fakeServer(t, answers...)
	model := &listener{Provider: s.provider}
	s.provider = model
	id := scoped(t, s)
	p := goodPlan()
	extra := p.Tickets[1]
	extra.Key, extra.Title = "count", "Ticket count"
	p.Tickets = append(p.Tickets, extra)
	save(t, s, id, p)
	change(t, s, id, func(v *session.Session) {
		v.Repo, v.Stage = "octo/shop", session.StagePublished
		for i, key := range []string{"send", "store", "count"} {
			v.Issues[key] = session.Issue{Repo: v.Repo, Number: i + 1}
		}
		v.Progress["send"] = session.Progress{State: session.ProgressStuck, Cause: session.CauseRefused}
		v.Progress["store"] = session.Progress{State: session.ProgressMerged, StuckBefore: session.CauseGivenUp}
		v.Progress["count"] = session.Progress{State: session.ProgressMerged}
	})
	return s, model
}

func ruleAnswer(t *testing.T, texts ...string) string {
	t.Helper()
	list := []map[string]any{}
	for _, one := range texts {
		list = append(list, map[string]any{"text": one, "tickets": []string{"octo/shop#1", "octo/shop#2", "octo/shop#3"}})
	}
	return text(t, map[string]any{"rules": list})
}

func lookForRules(s *Server) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/lessons", `{}`)
}

func rulesIn(t *testing.T, w *httptest.ResponseRecorder) []lessonEntry {
	t.Helper()
	return answer[lessonsAnswer](t, w, http.StatusOK).Rules
}

func decideRule(s *Server, id, decision string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/lessons/"+id+"/"+decision, `{}`)
}

func TestOnlyAcceptedRulesAreInTheRequest(t *testing.T) {
	const other = "Name a number in each criterion."
	answers := []string{ruleAnswer(t, lesson, other)}
	for range 4 {
		answers = append(answers, planAnswers(t)...)
	}
	s, model := taught(t, answers...)
	rules := rulesIn(t, lookForRules(s))
	if len(rules) != 2 || rules[0].State != lessons.StateProposed || len(rules[0].Tickets) != 3 {
		t.Fatalf("proposed %+v", rules)
	}
	first, second := rules[0].ID, rules[1].ID

	// made makes the plan of a new session and checks the rules in each request and in the session.
	made := func(about string, want []string, ids session.KeySet) string {
		t.Helper()
		id := scoped(t, s)
		from := len(model.requests)
		answer[session.Session](t, makeIt(s, id), http.StatusOK)
		if len(model.requests) == from {
			t.Fatalf("%s: no request", about)
		}
		for i, r := range model.requests[from:] {
			var data struct {
				Lessons []string `json:"lessons"`
			}
			if err := json.Unmarshal([]byte(r.Prompt), &data); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(data.Lessons, want) {
				t.Errorf("%s: request %d has the rules %q, want %q", about, i, data.Lessons, want)
			}
			for _, one := range []string{lesson, other} {
				if strings.Contains(r.System, one) || !slices.Contains(want, one) && strings.Contains(r.Prompt, one) {
					t.Errorf("%s: request %d has %q where it does not belong", about, i, one)
				}
			}
		}
		if got := read(t, s, id).Lessons; !reflect.DeepEqual(got, ids) {
			t.Errorf("%s: the session notes %v, want %v", about, got, ids)
		}
		return id
	}

	made("nobody decided", nil, session.KeySet{})
	rulesIn(t, decideRule(s, first, "accept"))
	rulesIn(t, decideRule(s, second, "reject"))
	id := made("one is accepted and one rejected", []string{lesson}, session.KeySet{first: true})
	if _, err := os.Stat(filepath.Join(s.cfg.Data, "lessons.json")); err != nil {
		t.Error(err)
	}

	// The tickets of that plan count after the rule, the old ones before it.
	change(t, s, id, func(v *session.Session) {
		v.Stage = session.StagePublished
		v.Issues["send"] = session.Issue{Repo: "octo/shop", Number: 7}
		v.Progress["send"] = session.Progress{State: session.ProgressMerged}
	})
	rule := rulesIn(t, call(s, "GET", "/api/lessons", ""))[0]
	if rule.Before != (lessons.Count{AtOnce: 1, Stuck: 2}) || rule.After != (lessons.Count{AtOnce: 1}) {
		t.Errorf("before %+v, after %+v", rule.Before, rule.After)
	}

	if got := rulesIn(t, decideRule(s, first, "off")); len(got) != 2 || got[0].State != lessons.StateOff {
		t.Errorf("turned off: %+v", got)
	}
	made("it is turned off", nil, session.KeySet{})
	rulesIn(t, decideRule(s, first, "accept"))
	made("it is on again", []string{lesson}, session.KeySet{first: true})
}

func TestLessonsErrors(t *testing.T) {
	hushLog(t)
	s, model := taught(t, ruleAnswer(t, lesson))
	id := rulesIn(t, lookForRules(s))[0].ID
	wantError(t, lookForRules(s), http.StatusBadGateway) // the model has no answer left
	wantError(t, decideRule(s, id, "off"), http.StatusConflict)
	wantError(t, decideRule(s, unknownID, "accept"), http.StatusNotFound)
	s.provider = nil
	wantError(t, lookForRules(s), http.StatusServiceUnavailable)
	s.provider = model

	empty := fakeServer(t)
	wantError(t, lookForRules(empty), http.StatusConflict) // no results
	if got := answer[lessonsAnswer](t, call(empty, "GET", "/api/lessons", ""), http.StatusOK); got.Rules == nil || len(got.Rules) != 0 {
		t.Errorf("without rules: %+v", got)
	}

	// A plan is not made silently without the rules that a person accepted.
	if err := os.WriteFile(filepath.Join(s.cfg.Data, "lessons.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	asked := len(model.requests)
	wantError(t, makeIt(s, scoped(t, s)), http.StatusInternalServerError)
	wantError(t, lookForRules(s), http.StatusInternalServerError)
	if len(model.requests) != asked {
		t.Error("the model was asked")
	}
}

func TestLessonsRule21IsRefused(t *testing.T) {
	s := fakeServer(t)
	list := []lessons.Rule{}
	for i := range lessons.MaxAccepted + 1 {
		state := lessons.StateAccepted
		if i == lessons.MaxAccepted {
			state = lessons.StateProposed
		}
		list = append(list, lessons.Rule{ID: strings.Repeat(string(rune('a'+i)), 16), Text: lesson, State: state})
	}
	if err := os.WriteFile(filepath.Join(s.cfg.Data, "lessons.json"), []byte(text(t, map[string]any{"rules": list})), 0o600); err != nil {
		t.Fatal(err)
	}
	w := decideRule(s, list[lessons.MaxAccepted].ID, "accept")
	if !strings.Contains(w.Body.String(), "Turn off a rule first") {
		t.Errorf("the answer is %s", w.Body)
	}
	wantError(t, w, http.StatusConflict)
	rulesIn(t, decideRule(s, list[0].ID, "off"))
	rulesIn(t, decideRule(s, list[lessons.MaxAccepted].ID, "accept"))
}

func TestLessonsOneLookAtATime(t *testing.T) {
	s, _ := taught(t, ruleAnswer(t, lesson))
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- lookForRules(s) }()
	<-g.started
	wantError(t, lookForRules(s), http.StatusConflict)
	close(g.open)
	rulesIn(t, <-done)
}

func TestLessonsModuleIsServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/lessons.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/lessons.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
