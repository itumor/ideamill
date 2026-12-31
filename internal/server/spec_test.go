package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func putSpec(t *testing.T, s *Server, id, hash, specHash string, spec plan.Spec) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "PUT", "/api/sessions/"+id+"/spec", text(t, map[string]any{"plan_sha256": hash, "spec_sha256": specHash, "spec": spec}))
}

func getSpec(t *testing.T, s *Server, id string) specReport {
	t.Helper()
	return answer[specReport](t, call(s, "GET", "/api/sessions/"+id+"/spec", ""), http.StatusOK)
}

func approveBoth(s *Server, id, hash, specHash string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/approve", `{"plan_sha256": "`+hash+`", "spec_sha256": "`+specHash+`"}`)
}

// specified returns a session with the repo octo/shop, a plan and the plain requirements of it.
func specified(t *testing.T, s *Server) (id string, stored specReport) {
	t.Helper()
	id, hash := planned(t, s)
	return id, answer[specReport](t, putSpec(t, s, id, hash, "", plan.Spec{}), http.StatusOK)
}

func requirementIDs(spec plan.Spec) []string {
	ids := []string{}
	for _, r := range spec.Requirements {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestNoSpecApprovesAndPublishesAsBefore(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := planned(t, s)
	if body := call(s, "GET", "/api/sessions/"+id+"/readiness", "").Body.String(); strings.Contains(body, "spec_sha256") {
		t.Errorf("readiness names a specification: %s", body)
	}
	wantError(t, approveBoth(s, id, hash, "abc"), http.StatusConflict) // there is none
	wantStage(t, s, id, session.StagePlanned, 0)
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	wantStage(t, s, id, session.StagePublished, 1)
	if len(h.issues) != 3 {
		t.Errorf("%d issues, want 3", len(h.issues))
	}
}

func TestSpecChangeTakesApprovalBack(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, now := specified(t, s)
	hash := now.Hash
	for i, stage := range []string{session.StageApproved, session.StagePublished} {
		answer[session.Session](t, approveBoth(s, id, hash, now.SpecHash), http.StatusOK)
		change(t, s, id, func(v *session.Session) { v.Stage = stage })

		// An equal specification keeps the approval, also with a missing list.
		same := getSpec(t, s, id).Spec
		same.Requirements[0].Scenarios[0].Given = nil
		if got := answer[specReport](t, putSpec(t, s, id, hash, now.SpecHash, same), http.StatusOK); got.SpecHash != now.SpecHash {
			t.Errorf("an equal specification has another hash")
		}
		wantStage(t, s, id, stage, 1)

		next := getSpec(t, s, id).Spec
		next.Requirements[0].Text = "The list SHALL be complete" + strings.Repeat("!", i+1)
		now = answer[specReport](t, putSpec(t, s, id, hash, now.SpecHash, next), http.StatusOK)
		wantStage(t, s, id, session.StagePlanned, 1)
		if report(t, s, id).Approved {
			t.Errorf("a change after %s keeps the approval", stage)
		}
		wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
	}
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
	if got := report(t, s, id).SpecHash; got != now.SpecHash {
		t.Errorf("readiness has the hash %q, want %q", got, now.SpecHash)
	}
	answer[session.Session](t, approveBoth(s, id, hash, now.SpecHash), http.StatusOK)
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	wantStage(t, s, id, session.StagePublished, 1)
}

// The first specification of an approved plan is a change too.
func TestFirstSpecTakesApprovalBack(t *testing.T) {
	s := sessionServer(t)
	withHub(t, s)
	id, hash := ready(t, s)
	answer[specReport](t, putSpec(t, s, id, hash, "", plan.Spec{}), http.StatusOK)
	wantStage(t, s, id, session.StagePlanned, 1)
	wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
}

func TestSpecChangedWhilePublishing(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withHub(t, s)
	id, now := specified(t, s)
	answer[session.Session](t, approveBoth(s, id, now.Hash, now.SpecHash), http.StatusOK)
	edited := false
	h.before = func(call string) {
		if call == "POST /issues" && !edited {
			edited = true
			next := now.Spec
			next.Requirements[0].Critical = true
			if w := putSpec(t, s, id, now.Hash, now.SpecHash, next); w.Code != http.StatusOK {
				t.Errorf("status %d: %s", w.Code, w.Body)
			}
		}
	}
	wantError(t, publish(s, id, now.Hash, "octo/shop", false), http.StatusConflict)
	wantStage(t, s, id, session.StagePlanned, 1)
}

func TestApproveOtherSpecHashRefused(t *testing.T) {
	s := sessionServer(t)
	id, first := specified(t, s)
	next := first.Spec
	next.Requirements[0].Name = "Another name"
	now := answer[specReport](t, putSpec(t, s, id, first.Hash, first.SpecHash, next), http.StatusOK)
	for _, other := range []string{"", "abc", first.SpecHash} {
		wantError(t, approveBoth(s, id, now.Hash, other), http.StatusConflict)
		wantStage(t, s, id, session.StagePlanned, 0)
	}
	wantError(t, approve(s, id, now.Hash), http.StatusConflict) // without the field
	wantStage(t, s, id, session.StagePlanned, 0)
	answer[session.Session](t, approveBoth(s, id, now.Hash, now.SpecHash), http.StatusOK)
	wantStage(t, s, id, session.StageApproved, 1)
}

func TestRewordedCriterionMovesSpec(t *testing.T) {
	s := sessionServer(t)
	id, before := specified(t, s)
	if got := requirementIDs(before.Spec); !slices.Equal(got, []string{"R1", "R2", "R3", "R4"}) {
		t.Fatalf("requirements %v", got)
	}
	const words = "The list shows 5 plants"
	p := goodPlan()
	p.Tickets[0].Acceptance[0] = words
	saved := save(t, s, id, p)
	if _, ok := saved.Specs[before.Hash]; ok || len(saved.Specs) != 1 {
		t.Errorf("the session has %d specifications, want only the one of the new plan", len(saved.Specs))
	}

	got := getSpec(t, s, id)
	if got.Hash != plan.Hash(p) || len(got.Problems) != 0 {
		t.Errorf("got %+v", got)
	}
	carried := false
	for _, r := range got.Spec.Requirements {
		for _, one := range r.Scenarios {
			carried = carried || slices.Contains(one.Of, plan.Criterion{Ticket: "send", Text: words})
		}
	}
	if !carried {
		t.Errorf("no scenario carries the new words: %+v", got.Spec)
	}
	for _, r := range before.Spec.Requirements[1:] {
		if !slices.ContainsFunc(got.Spec.Requirements, func(now plan.Requirement) bool { return text(t, now) == text(t, r) }) {
			t.Errorf("%s did not stay as it was: %+v", r.ID, got.Spec)
		}
	}
	if slices.Contains(requirementIDs(got.Spec), "R1") {
		t.Error("R1 stands for something else now")
	}
}

// A plan that is made anew takes over what still fits, and the numbers go on.
func TestNewPlanMovesSpec(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := scoped(t, s)
	p := goodPlan()
	p.Tickets[0].Acceptance = []string{"Something else"}
	save(t, s, id, p)
	answer[specReport](t, putSpec(t, s, id, plan.Hash(p), "", plan.Spec{}), http.StatusOK)
	answer[session.Session](t, makeIt(s, id), http.StatusOK)
	if got := requirementIDs(getSpec(t, s, id).Spec); !slices.Equal(got, []string{"R2", "R3", "R4", "R5"}) {
		t.Errorf("requirements %v", got)
	}
}

func TestSpecGetAndPut(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	path := "/api/sessions/" + id + "/spec"
	wantError(t, call(s, "GET", path, ""), http.StatusNotFound) // no plan
	wantError(t, putSpec(t, s, id, "abc", "", plan.Spec{}), http.StatusNotFound)
	save(t, s, id, goodPlan())
	hash := plan.Hash(goodPlan())
	wantError(t, call(s, "GET", path, ""), http.StatusNotFound) // no specification
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/spec", ""), http.StatusNotFound)
	wantError(t, putSpec(t, s, unknownID, hash, "", plan.Spec{}), http.StatusNotFound)
	for _, body := range []string{``, `{}`, `{"plan_sha256": "` + hash + `"}`, `{"spec": {}}`, `{"other": 1}`} {
		wantError(t, call(s, "PUT", path, body), http.StatusBadRequest)
	}
	wantError(t, putSpec(t, s, id, hash, "", plan.Spec{Last: 1 << 40}), http.StatusBadRequest)
	wantError(t, putSpec(t, s, id, "abc", "", plan.Spec{}), http.StatusConflict)
	wantError(t, putSpec(t, s, id, hash, "abc", plan.Spec{}), http.StatusConflict)
	wantError(t, call(s, "GET", path, ""), http.StatusNotFound) // nothing was stored

	w := putSpec(t, s, id, hash, "", plan.Spec{})
	if strings.Contains(w.Body.String(), "null") {
		t.Errorf("a list is missing: %s", w.Body)
	}
	first := answer[specReport](t, w, http.StatusOK)
	if first.Hash != hash || first.SpecHash == "" || len(first.Spec.Requirements) != 4 || len(first.Problems) != 0 {
		t.Errorf("answer %+v", first)
	}
	if got := getSpec(t, s, id); text(t, got) != text(t, first) {
		t.Errorf("GET %+v, PUT %+v", got, first)
	}

	// Problems are reported, but they keep nobody from saving and approving.
	next := getSpec(t, s, id).Spec
	next.Requirements[1].Text = "It works"
	second := answer[specReport](t, putSpec(t, s, id, hash, first.SpecHash, next), http.StatusOK)
	if len(second.Problems) != 1 || second.Problems[0].Key != "R2" || second.SpecHash == first.SpecHash {
		t.Errorf("answer %+v", second)
	}
	for _, old := range []string{"", first.SpecHash} {
		wantError(t, putSpec(t, s, id, hash, old, first.Spec), http.StatusConflict)
	}
	if got := getSpec(t, s, id); got.SpecHash != second.SpecHash {
		t.Errorf("a refused call changed the specification: %+v", got)
	}
	answer[session.Session](t, approveBoth(s, id, hash, second.SpecHash), http.StatusOK)
}

func TestSpecNumbersAreNeverGivenAgain(t *testing.T) {
	s := sessionServer(t)
	id, now := specified(t, s)
	put := func(spec plan.Spec) {
		t.Helper()
		now = answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, spec), http.StatusOK)
	}
	want := func(last int, ids ...string) {
		t.Helper()
		if got := requirementIDs(now.Spec); !slices.Equal(got, ids) || now.Spec.Last != last {
			t.Fatalf("requirements %v with last %d, want %v with %d", got, now.Spec.Last, ids, last)
		}
	}
	old := now.Spec.Requirements[3]

	// R4 is left out and last is lower: its criterion gets a new number.
	put(plan.Spec{Last: 1, Requirements: now.Spec.Requirements[:3]})
	want(5, "R1", "R2", "R3", "R5")

	// R4 comes back: it is something new.
	put(plan.Spec{Requirements: append(slices.Clone(now.Spec.Requirements[:3]), old)})
	want(6, "R1", "R2", "R3", "R6")
	if got := now.Spec.Requirements[3].Scenarios[0].ID; got != "R6.1" {
		t.Errorf("the scenario has the number %s, want R6.1", got)
	}

	// The plan loses its tickets and gets them back.
	p := goodPlan()
	p.Tickets = nil
	save(t, s, id, p)
	now = getSpec(t, s, id)
	want(6)
	save(t, s, id, goodPlan())
	now = getSpec(t, s, id)
	want(10, "R7", "R8", "R9", "R10")
}

func TestScenarioNumbersAreNeverGivenAgain(t *testing.T) {
	s := sessionServer(t)
	id, now := specified(t, s)
	// put stores R1 with these scenarios and returns the numbers that they have then.
	put := func(ids ...string) []string {
		t.Helper()
		next := getSpec(t, s, id).Spec
		first := next.Requirements[0].Scenarios[0]
		next.Requirements[0].Scenarios = nil
		for _, number := range ids {
			one := first
			one.ID, one.Name = number, "Case "+number
			next.Requirements[0].Scenarios = append(next.Requirements[0].Scenarios, one)
		}
		now = answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, next), http.StatusOK)
		got := []string{}
		for _, one := range now.Spec.Requirements[0].Scenarios {
			got = append(got, one.ID)
		}
		return got
	}
	for _, step := range []struct{ send, want []string }{
		{[]string{"R1.1", "R1.2"}, []string{"R1.1", "R1.2"}},
		{[]string{"R1.1"}, []string{"R1.1"}},
		{[]string{"R1.1", "R1.2"}, []string{"R1.1", "R1.3"}}, // R1.2 was something else
	} {
		if got := put(step.send...); !slices.Equal(got, step.want) {
			t.Fatalf("%v became %v, want %v", step.send, got, step.want)
		}
	}

	// It holds too when the plan changed between the two.
	put("R1.1")
	p := goodPlan()
	p.Summary = "Another summary"
	save(t, s, id, p)
	now = getSpec(t, s, id)
	if got := put("R1.1", "R1.3"); !slices.Equal(got, []string{"R1.1", "R1.4"}) {
		t.Errorf("after a change of the plan: %v, want R1.1 and R1.4", got)
	}
}
