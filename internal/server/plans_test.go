package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const reminder = "One reminder each Monday"

// goodPlan has no errors and no warnings for the scope reminder.
func goodPlan() plan.Plan {
	ticket := func(key string, after ...string) plan.Ticket {
		return plan.Ticket{
			Key: key, Epic: "remind", Title: "Ticket " + key, Goal: "The team can use " + key,
			Build:      []string{"The part " + key},
			Acceptance: []string{"The list shows 3 plants", "A name over 50 letters is refused"},
			Tests:      []string{"Add 3 plants and count them"}, NotIn: []string{"An app"},
			After: append([]string{}, after...), Risk: "low", Open: []string{}, Covers: []string{reminder},
		}
	}
	return plan.Plan{
		Summary:    "Plants get water.",
		Milestones: []plan.Milestone{{Key: "m1", Title: "First", Goal: "One team uses it"}},
		Epics:      []plan.Epic{{Key: "remind", Title: "Remind", Goal: "Nobody forgets", Milestone: "m1"}},
		Tickets:    []plan.Ticket{ticket("send", "store"), ticket("store")},
	}
}

func text(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func change(t *testing.T, s *Server, id string, edit func(*session.Session)) {
	t.Helper()
	store, err := s.sessions()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(id, func(v *session.Session) error { edit(v); return nil }); err != nil {
		t.Fatal(err)
	}
}

// scoped returns the id of a new session whose brief has the scope reminder.
func scoped(t *testing.T, s *Server) string {
	t.Helper()
	id := create(t, s, `{"title": "Plants"}`).ID
	change(t, s, id, func(v *session.Session) { v.Brief.InScope = []string{reminder, " "} })
	return id
}

func save(t *testing.T, s *Server, id string, p plan.Plan) session.Session {
	t.Helper()
	return answer[session.Session](t, call(s, "PUT", "/api/sessions/"+id+"/plan", text(t, p)), http.StatusOK)
}

func report(t *testing.T, s *Server, id string) planReport {
	t.Helper()
	return answer[planReport](t, call(s, "GET", "/api/sessions/"+id+"/readiness", ""), http.StatusOK)
}

func approve(s *Server, id, hash string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/approve", `{"plan_sha256": "`+hash+`"}`)
}

func makeIt(s *Server, id string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/plan", `{}`)
}

func wantStage(t *testing.T, s *Server, id, stage string, approvals int) {
	t.Helper()
	if got := read(t, s, id); got.Stage != stage || len(got.Approvals) != approvals {
		t.Errorf("stage %q with %d approvals, want %q with %d", got.Stage, len(got.Approvals), stage, approvals)
	}
}

func TestApproveOldHash(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	wantError(t, approve(s, id, "abc"), http.StatusNotFound) // no plan yet
	p := goodPlan()
	save(t, s, id, p)
	old := report(t, s, id).Hash
	p.Tickets[0].Title = "Another title"
	save(t, s, id, p)
	wantError(t, approve(s, id, old), http.StatusConflict)
	wantError(t, approve(s, id, ""), http.StatusBadRequest)
	wantStage(t, s, id, session.StagePlanned, 0)

	hash := report(t, s, id).Hash
	got := answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	if got.Stage != session.StageApproved || got.Approvals[hash].IsZero() || hash != plan.Hash(p) {
		t.Errorf("approved %+v", got)
	}
	wantError(t, approve(s, unknownID, hash), http.StatusNotFound)
}

func TestApprovePlanWithErrors(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	p := goodPlan()
	p.Tickets[1].After = []string{"send"} // a circle
	save(t, s, id, p)                     // an error does not keep the work from being saved
	got := report(t, s, id)
	if len(got.Problems) == 0 || len(got.Waves) != 0 || len(got.Scores) != 2 {
		t.Errorf("report %+v", got)
	}
	wantError(t, approve(s, id, got.Hash), http.StatusUnprocessableEntity)
	wantStage(t, s, id, session.StagePlanned, 0)

	// The brief can change after the plan was made.
	save(t, s, id, goodPlan())
	change(t, s, id, func(v *session.Session) { v.Brief.InScope = append(v.Brief.InScope, "New") })
	wantError(t, approve(s, id, report(t, s, id).Hash), http.StatusUnprocessableEntity)
}

func TestApprovePlanWithWarning(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	p := goodPlan()
	p.Tickets[0].Open = []string{"On which day?"}
	p.Tickets[0].Risk = ""
	save(t, s, id, p)
	got := report(t, s, id)
	if len(got.Problems) != 0 || len(got.Scores[0].Problems) != 2 {
		t.Fatalf("report %+v, want only two warnings", got)
	}
	answer[session.Session](t, approve(s, id, got.Hash), http.StatusOK)
	wantStage(t, s, id, session.StageApproved, 1)
}

func TestPlanChangeTakesApprovalBack(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	save(t, s, id, goodPlan())
	hash := report(t, s, id).Hash
	first := answer[session.Session](t, approve(s, id, hash), http.StatusOK)

	// The same plan keeps the approval, also with a missing list instead of an empty one.
	same := goodPlan()
	same.Tickets[0].Open = nil
	save(t, s, id, same)
	again := answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	if again.Stage != session.StageApproved || !again.Approvals[hash].Equal(first.Approvals[hash]) {
		t.Errorf("after the same plan: %+v", again)
	}

	for _, stage := range []string{session.StageApproved, session.StagePublished} {
		change(t, s, id, func(v *session.Session) { v.Stage = stage })
		if !report(t, s, id).Approved {
			t.Fatalf("not approved at the stage %s", stage)
		}
		answer[session.Session](t, approve(s, id, hash), http.StatusOK)
		wantStage(t, s, id, stage, 1)
		changed := goodPlan()
		changed.Tickets[0].Goal = "Something else works"
		save(t, s, id, changed)
		wantStage(t, s, id, session.StagePlanned, 1)
		if report(t, s, id).Approved {
			t.Errorf("a change after %s keeps the approval", stage)
		}
		save(t, s, id, goodPlan()) // the way back is a change too
		if report(t, s, id).Approved {
			t.Error("the old approval came back without a person")
		}
	}
}

func TestReadiness(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	path := "/api/sessions/" + id + "/readiness"
	wantError(t, call(s, "GET", path, ""), http.StatusNotFound)
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/readiness", ""), http.StatusNotFound)

	p := goodPlan()
	p.Tickets[0].Tests = nil
	save(t, s, id, p)
	got := report(t, s, id)
	p.Tickets[0].Tests = []string{}
	if !reflect.DeepEqual(got.Plan, p) || got.Hash != plan.Hash(p) || got.Approved {
		t.Errorf("report %+v", got)
	}
	if want := [][]string{{"store"}, {"send"}}; !reflect.DeepEqual(got.Waves, want) {
		t.Errorf("waves %v, want %v", got.Waves, want)
	}
	if len(got.Scores) != 2 || got.Scores[0].Key != "send" || got.Scores[0].Score != 90 || got.Scores[0].Problems[0].Part != "tests" || got.Scores[1].Score != 100 {
		t.Errorf("scores %+v", got.Scores)
	}

	save(t, s, id, plan.Plan{}) // the page expects lists, never null
	if body := call(s, "GET", path, "").Body.String(); strings.Contains(body, "null") {
		t.Errorf("body %s", body)
	}
}

func TestPlanSaveBadInput(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	path := "/api/sessions/" + id + "/plan"
	for _, body := range []string{``, `null`, `[]`, `{"tickets": 1}`, `{"other": 1}`} {
		wantError(t, call(s, "PUT", path, body), http.StatusBadRequest)
	}
	wantError(t, call(s, "PUT", "/api/sessions/"+unknownID+"/plan", `{}`), http.StatusNotFound)
	wantStage(t, s, id, session.StageInterview, 0)

	save(t, s, id, goodPlan())
	old := report(t, s, id).Hash
	changed := goodPlan()
	changed.Summary = "Edited elsewhere"
	answer[session.Session](t, call(s, "PUT", path+"?plan_sha256="+old, text(t, changed)), http.StatusOK)
	wantError(t, call(s, "PUT", path+"?plan_sha256="+old, text(t, goodPlan())), http.StatusConflict)
	if got := read(t, s, id).Plan.Summary; got != changed.Summary {
		t.Errorf("summary %q, want the one that was saved first", got)
	}
}

// planAnswers are the answers of the model for goodPlan: outline, tickets, the look at the whole.
func planAnswers(t *testing.T) []string {
	p := goodPlan()
	epic := map[string]any{"key": "remind", "title": "Remind", "goal": "Nobody forgets", "milestone": "m1", "covers": []string{reminder}}
	return []string{
		text(t, map[string]any{"summary": p.Summary, "milestones": p.Milestones, "epics": []any{epic}}),
		text(t, map[string]any{"tickets": p.Tickets}),
		`{"tickets": [], "remove": []}`,
	}
}

func TestPlanMadeFromBrief(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := scoped(t, s)
	w := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	enough := time.Now().Add(planTimeout)
	s.handler().ServeHTTP(w, newRequest("POST", "/api/sessions/"+id+"/plan", strings.NewReader(`{}`)))
	got := answer[session.Session](t, w.ResponseRecorder, http.StatusOK)
	if got.Stage != session.StagePlanned || got.Plan == nil || !reflect.DeepEqual(*got.Plan, goodPlan()) {
		t.Errorf("made %+v", got.Plan)
	}
	if !w.read.After(enough) || !w.write.After(enough) {
		t.Errorf("read until %v, write until %v, want both after %v", w.read, w.write, enough)
	}
	if stored := read(t, s, id); !reflect.DeepEqual(stored, got) {
		t.Errorf("stored %+v, answered %+v", stored, got)
	}
}

func TestPlanNotMade(t *testing.T) {
	out := hushLog(t)
	s := fakeServer(t)
	empty := create(t, s, `{"title": "Empty"}`).ID
	wantError(t, makeIt(s, empty), http.StatusConflict) // no scope
	wantError(t, makeIt(s, unknownID), http.StatusNotFound)
	id := scoped(t, s)
	wantError(t, call(s, "POST", "/api/sessions/"+id+"/plan", `{"instruction": "Split it"}`), http.StatusBadRequest)
	if out.Len() != 0 {
		t.Errorf("logged: %s", out)
	}
	wantError(t, makeIt(s, id), http.StatusBadGateway) // the model has no answer
	s.provider = nil
	wantError(t, makeIt(s, id), http.StatusServiceUnavailable)
	wantStage(t, s, id, session.StageInterview, 0)
}

func TestPlanChangedWhileMaking(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := scoped(t, s)
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- makeIt(s, id) }()
	<-g.started
	wantError(t, makeIt(s, id), http.StatusConflict)
	wantError(t, say(s, id, "More"), http.StatusConflict) // the brief stays as the model sees it
	mine := goodPlan()
	mine.Summary = "Mine"
	save(t, s, id, mine)
	close(g.open)
	wantError(t, <-done, http.StatusConflict)
	if got := read(t, s, id).Plan.Summary; got != "Mine" {
		t.Errorf("summary %q, want the one of the person", got)
	}
}

func TestPlanEndsWithProgram(t *testing.T) {
	out := hushLog(t)
	s := fakeServer(t, planAnswers(t)...)
	life, end := context.WithCancel(t.Context())
	defer end()
	s.life = life
	id := scoped(t, s)
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- makeIt(s, id) }()
	<-g.started
	end()
	wantError(t, <-done, http.StatusBadGateway)
	if out.Len() != 0 {
		t.Errorf("a normal end is logged: %s", out)
	}
}

func TestPlanModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/plan.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/plan.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
