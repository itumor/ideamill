package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
)

const planta = "The family builds its own page instead of using Planta"

// wordingWithout is wording for the good plan with entries for the scope item S1 and the decision S2.
func wordingWithout(t *testing.T) string {
	t.Helper()
	var answer map[string]any
	if err := json.Unmarshal([]byte(wording(t, criteriaOf(goodPlan())...)), &answer); err != nil {
		t.Fatal(err)
	}
	answer["no_requirement"] = []map[string]any{
		{"statement": 1, "reason": "It is no decision."}, {"statement": 2, "reason": "It is about the choice of a tool."},
	}
	return text(t, answer)
}

// decided returns a server whose model gives wordingWithout twice, and a session with S2 after the first time.
func decided(t *testing.T) (s *Server, id, hash string) {
	t.Helper()
	s = fakeServer(t, wordingWithout(t), wordingWithout(t))
	id, hash = ready(t, s)
	change(t, s, id, func(v *session.Session) { v.Brief.Decisions = []session.Decision{{What: planta}} })
	if st := read(t, s, id).Statements["S2"]; st.Text != planta {
		t.Fatalf("S2 is %+v", st)
	}
	answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK)
	return s, id, hash
}

func gapFor(t *testing.T, s *Server, id, statement string) bool {
	t.Helper()
	got := answer[traceReport](t, call(s, "GET", "/api/sessions/"+id+"/trace", ""), http.StatusOK)
	return slices.ContainsFunc(got.Gaps, func(g trace.Gap) bool {
		return g.Kind == trace.NotSpecified && slices.Contains(g.Numbers, statement)
	})
}

func TestNoRequirementIsStored(t *testing.T) {
	s, id, _ := decided(t)
	got := read(t, s, id).NoRequirement
	if one := got["S2"]; len(got) != 1 || one.Text != planta || one.Reason != "It is about the choice of a tool." || one.Needed {
		t.Errorf("stored %+v, want only S2", got)
	}
	if gapFor(t, s, id, "S2") || !gapFor(t, s, id, "S1") {
		t.Error("want a gap for the scope item and none for the decision")
	}
}

func TestNeedsRequirementStays(t *testing.T) {
	s, id, hash := decided(t)
	path := func(id, statement string) string { return "/api/sessions/" + id + "/no_requirement/" + statement }
	wantError(t, call(s, "DELETE", path("0123456789abcdef", "S2"), ""), http.StatusNotFound)
	wantError(t, call(s, "DELETE", path(id, "S1"), ""), http.StatusNotFound)
	answer[session.Session](t, approveBoth(s, id, hash, getSpec(t, s, id).SpecHash), http.StatusOK)

	got := answer[session.Session](t, call(s, "DELETE", path(id, "S2"), ""), http.StatusOK)
	if !got.NoRequirement["S2"].Needed || got.Stage != session.StageApproved {
		t.Errorf("the answer has %+v in the stage %s", got.NoRequirement, got.Stage)
	}
	if !gapFor(t, s, id, "S2") {
		t.Error("no gap after the person asked for a requirement")
	}

	// The requirements are written once more, and the model says the same again.
	change(t, s, id, func(v *session.Session) { v.Specs = map[string]plan.Spec{} })
	if again := answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK); again.Failed != "" || plainScenarios(again.Spec) != 0 {
		t.Fatalf("the model was not asked again: %+v", again)
	}
	if !gapFor(t, s, id, "S2") {
		t.Error("the model took the gap away again")
	}
}
