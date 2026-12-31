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

func writeIt(s *Server, id, hash string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/spec", `{"plan_sha256": "`+hash+`"}`)
}

// wording is an answer with one requirement for each criterion.
func wording(t *testing.T, criteria ...plan.Criterion) string {
	t.Helper()
	list := []plan.Requirement{}
	for _, c := range criteria {
		list = append(list, plan.Requirement{
			Name: c.Ticket + " " + c.Text, Kind: "functional", Text: "The page SHALL do it.",
			Scenarios: []plan.Scenario{{Name: "It works", When: []string{"somebody looks"}, Then: []string{"it is there"}, Of: []plan.Criterion{c}}},
		})
	}
	return text(t, map[string]any{"requirements": list})
}

func criteriaOf(p plan.Plan) []plan.Criterion {
	list := []plan.Criterion{}
	for _, ticket := range p.Tickets {
		for _, words := range ticket.Acceptance {
			list = append(list, plan.Criterion{Ticket: ticket.Key, Text: words})
		}
	}
	return list
}

func plainScenarios(spec plan.Spec) int {
	n := 0
	for _, r := range spec.Requirements {
		for _, one := range r.Scenarios {
			if one.Plain {
				n++
			}
		}
	}
	return n
}

func TestWriteSpec(t *testing.T) {
	s := fakeServer(t, wording(t, criteriaOf(goodPlan())...))
	id, hash := ready(t, s)
	got := answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK)
	if got.Failed != "" || got.Hash != hash || len(got.Problems) != 0 || len(got.Spec.Requirements) != 4 || plainScenarios(got.Spec) != 0 {
		t.Errorf("answer %+v", got)
	}
	if stored := getSpec(t, s, id); text(t, stored) != text(t, got.specReport) {
		t.Errorf("stored %+v, answered %+v", stored, got)
	}
	wantStage(t, s, id, session.StagePlanned, 1) // the first specification takes the approval back
	if read(t, s, id).LastScenarios["R1"] != 1 {
		t.Error("the numbers of the scenarios are not kept")
	}

	// Nothing is open, so no model is asked and the approval stays.
	s.provider = nobody{t}
	answer[session.Session](t, approveBoth(s, id, hash, got.SpecHash), http.StatusOK)
	if again := answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK); again.SpecHash != got.SpecHash || again.Failed != "" {
		t.Errorf("the second run answers %+v", again)
	}
	wantStage(t, s, id, session.StageApproved, 1)
}

func TestFailedSpecStepStoresPlainScenarios(t *testing.T) {
	hushLog(t)
	for name, without := range map[string]bool{"the model fails": false, "no model": true} {
		t.Run(name, func(t *testing.T) {
			s := fakeServer(t) // has no answer
			if without {
				s.provider = nil
			}
			id, hash := planned(t, s)
			got := answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK)
			if !strings.Contains(got.Failed, "Plain requirements were stored") {
				t.Errorf("failed is %q", got.Failed)
			}
			stored := getSpec(t, s, id)
			if len(stored.Problems) != 0 || plainScenarios(stored.Spec) != 4 {
				t.Errorf("stored %+v", stored)
			}
			if now := read(t, s, id); now.Plan == nil || plan.Hash(*now.Plan) != hash {
				t.Error("the plan changed")
			}
		})
	}
}

func TestWritingSpecAgainGivesNoOldNumber(t *testing.T) {
	all := criteriaOf(goodPlan())
	s := fakeServer(t, wording(t, all...), wording(t, all[3]))
	id, first := specified(t, s) // R1 to R4 are plain
	got := answer[writtenSpec](t, writeIt(s, id, first.Hash), http.StatusOK)
	if ids := requirementIDs(got.Spec); !slices.Equal(ids, []string{"R5", "R6", "R7", "R8"}) {
		t.Fatalf("requirements %v", ids)
	}
	// A person takes R8 out, so its criterion is plain again and gets worded once more.
	put := answer[specReport](t, putSpec(t, s, id, got.Hash, got.SpecHash, plan.Spec{Requirements: got.Spec.Requirements[:3]}), http.StatusOK)
	if ids := requirementIDs(put.Spec); !slices.Equal(ids, []string{"R5", "R6", "R7", "R9"}) {
		t.Fatalf("requirements %v", ids)
	}
	got = answer[writtenSpec](t, writeIt(s, id, first.Hash), http.StatusOK)
	if ids := requirementIDs(got.Spec); !slices.Equal(ids, []string{"R5", "R6", "R7", "R10"}) {
		t.Errorf("requirements %v", ids)
	}
}

func TestWriteSpecRefused(t *testing.T) {
	s := fakeServer(t)
	s.provider = nobody{t}
	id := scoped(t, s)
	wantError(t, writeIt(s, id, "abc"), http.StatusNotFound) // no plan
	wantError(t, writeIt(s, unknownID, "abc"), http.StatusNotFound)
	save(t, s, id, goodPlan())
	wantError(t, writeIt(s, id, ""), http.StatusBadRequest)
	wantError(t, writeIt(s, id, "abc"), http.StatusConflict)
	wantError(t, call(s, "GET", "/api/sessions/"+id+"/spec", ""), http.StatusNotFound) // nothing was stored
}

// What a person saves while the model works wins.
func TestWriteSpecChangedMeanwhile(t *testing.T) {
	changes := map[string]func(t *testing.T, s *Server, id, hash string){
		"the plan": func(t *testing.T, s *Server, id, _ string) {
			p := goodPlan()
			p.Summary = "Another summary"
			save(t, s, id, p)
		},
		"the specification": func(t *testing.T, s *Server, id, hash string) {
			answer[specReport](t, putSpec(t, s, id, hash, "", plan.Spec{}), http.StatusOK)
		},
	}
	for name, edit := range changes {
		t.Run(name, func(t *testing.T) {
			s := fakeServer(t, wording(t, criteriaOf(goodPlan())...))
			id, hash := planned(t, s)
			g := newGate(s)
			running := make(chan *httptest.ResponseRecorder, 1)
			go func() { running <- writeIt(s, id, hash) }()
			<-g.started
			wantError(t, writeIt(s, id, hash), http.StatusConflict) // one at a time
			edit(t, s, id, hash)
			before := text(t, read(t, s, id))
			close(g.open)
			wantError(t, <-running, http.StatusConflict)
			if text(t, read(t, s, id)) != before {
				t.Error("the refused result changed the session")
			}
		})
	}
}

func TestWriteSpecModuleIsServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/writespec.mjs", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "startWriteSpec") {
		t.Errorf("status %d", w.Code)
	}
	if w := do(testServer(), newRequest("GET", "/writespec.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served with status %d", w.Code)
	}
}
