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

func takeOut(t *testing.T, s *Server, id string, now specReport, spec plan.Spec, reasons map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "PUT", "/api/sessions/"+id+"/spec", text(t, map[string]any{
		"plan_sha256": now.Hash, "spec_sha256": now.SpecHash, "spec": spec, "taken_out": reasons,
	}))
}

func TestCorrectedStepIsInTheDownload(t *testing.T) {
	const step = "the corrected step is there"
	s := sessionServer(t)
	id, now := specified(t, s)
	next := getSpec(t, s, id).Spec
	next.Requirements[0].Scenarios[0].Then = []string{step}
	next.Requirements[0].Edited = true
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, next), http.StatusOK)
	found := false
	for name, file := range unpacked(t, download(s, id)) {
		found = found || strings.HasSuffix(name, "/spec.md") && strings.Contains(file, step)
	}
	if !found {
		t.Error("no spec.md has the new step")
	}
}

func TestEditedMarkIsNotLost(t *testing.T) {
	s := fakeServer(t, wording(t, criteriaOf(goodPlan())[1:]...))
	id, now := specified(t, s)
	next := getSpec(t, s, id).Spec
	next.Requirements[0].Text, next.Requirements[0].Edited = "It SHALL be mine.", true
	now = answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, next), http.StatusOK)

	next = getSpec(t, s, id).Spec
	next.Requirements[0].Edited = false
	same := answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, next), http.StatusOK)
	if !same.Spec.Requirements[0].Edited || same.SpecHash != now.SpecHash {
		t.Errorf("the mark is lost: %+v", same.Spec.Requirements[0])
	}

	written := answer[writtenSpec](t, writeIt(s, id, now.Hash), http.StatusOK)
	if written.Failed != "" || plainScenarios(written.Spec) != 1 {
		t.Errorf("answer %+v", written)
	}
	if got := written.Spec.Requirements[0]; text(t, got) != text(t, now.Spec.Requirements[0]) {
		t.Errorf("the corrected requirement became %+v", got)
	}
}

func TestTakenOutRequirementLeavesPlainScenarios(t *testing.T) {
	all := criteriaOf(goodPlan())
	s := fakeServer(t, wording(t, all...))
	id, hash := planned(t, s)
	now := answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK).specReport
	gone := now.Spec.Requirements[0]
	next := now.Spec
	next.Requirements = slices.Clone(next.Requirements[1:])
	got := answer[specReport](t, takeOut(t, s, id, now, next, map[string]string{gone.ID: " Nobody needs it "}), http.StatusOK)

	if slices.Contains(requirementIDs(got.Spec), gone.ID) {
		t.Errorf("%s is still there", gone.ID)
	}
	lost := gone.Scenarios[0].Of[0]
	for _, c := range all {
		plain := []bool{}
		for _, r := range got.Spec.Requirements {
			for _, one := range r.Scenarios {
				if slices.Contains(one.Of, c) {
					plain = append(plain, one.Plain)
				}
			}
		}
		if !slices.Equal(plain, []bool{c == lost}) {
			t.Errorf("the criterion %+v is in scenarios with plain = %v", c, plain)
		}
	}
	kept := read(t, s, id).TakenOut[gone.ID]
	if kept.Reason != "Nobody needs it" || !slices.Equal(kept.Criteria, []plan.Criterion{lost}) {
		t.Errorf("the session keeps %+v", kept)
	}
}

func TestTakingOutIsRefused(t *testing.T) {
	s := sessionServer(t)
	id, now := specified(t, s)
	without := now.Spec
	without.Requirements = slices.Clone(without.Requirements[1:])
	for name, tt := range map[string]struct {
		spec    plan.Spec
		reasons map[string]string
	}{
		"blank reason":    {without, map[string]string{"R1": " \n"}},
		"still there":     {now.Spec, map[string]string{"R1": "why"}},
		"never was there": {without, map[string]string{"R1": "why", "R99": "why"}},
	} {
		t.Run(name, func(t *testing.T) {
			wantError(t, takeOut(t, s, id, now, tt.spec, tt.reasons), http.StatusBadRequest)
			if getSpec(t, s, id).SpecHash != now.SpecHash || len(read(t, s, id).TakenOut) != 0 {
				t.Error("something was stored")
			}
		})
	}
	wantStage(t, s, id, session.StagePlanned, 0)
}

func TestRequirementsModuleIsServed(t *testing.T) {
	if w := do(testServer(), newRequest("GET", "/requirements.mjs", nil)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "startRequirements") {
		t.Errorf("status %d", w.Code)
	}
	if w := do(testServer(), newRequest("GET", "/requirements.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the tests are served: status %d", w.Code)
	}
}
