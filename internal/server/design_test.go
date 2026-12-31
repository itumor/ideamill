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

func designIt(s *Server, id, hash string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/design", `{"plan_sha256": "`+hash+`"}`)
}

// smallDesign is an answer that fits goodPlan and the evidence E1.
func smallDesign(t *testing.T, words string) string {
	t.Helper()
	return text(t, map[string]any{
		"parts": []plan.DesignPart{
			{Topic: plan.TopicCurrentState, Text: "The shop has a list.", Evidence: []string{"E1"}},
			{Topic: plan.TopicArchitecture, Text: words, Evidence: []string{}},
		},
		"decisions":  []plan.DesignDecision{{What: "A timer", Why: "It is enough", Alternatives: []string{"A queue"}, Evidence: []string{"E1"}}},
		"not_needed": []plan.DesignSkip{},
	})
}

// proven returns a session with a plan, its plain requirements and one piece of evidence.
func proven(t *testing.T, s *Server) (id string, stored specReport) {
	t.Helper()
	id, stored = specified(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Code["octo/shop"] = session.Code{
			Commit: shopCommit, Files: []session.CodeFile{{Path: "list.go"}}, LeftOut: []session.CodeFile{},
			Evidence: []session.Evidence{{ID: "E1", File: "list.go", Line: 7, Quote: "type List", Says: "There is a list"}},
		}
	})
	return id, stored
}

// designed returns a session with a design, and the answer to the call that wrote it.
func designed(t *testing.T, s *Server) (id string, got writtenSpec) {
	t.Helper()
	id, stored := proven(t, s)
	got = answer[writtenSpec](t, designIt(s, id, stored.Hash), http.StatusOK)
	if got.Failed != "" || got.Spec.Design == nil || len(got.Problems) != 0 {
		t.Fatalf("no design: %+v", got)
	}
	return id, got
}

func designFile(t *testing.T, s *Server, id string) string {
	t.Helper()
	return unpacked(t, download(s, id))["openspec/changes/ideamill-"+id+"/design.md"]
}

func TestDesignIsStored(t *testing.T) {
	s := fakeServer(t, smallDesign(t, "A timer sends mails."))
	id, stored := proven(t, s)
	answer[session.Session](t, approveBoth(s, id, stored.Hash, stored.SpecHash), http.StatusOK)
	got := answer[writtenSpec](t, designIt(s, id, stored.Hash), http.StatusOK)
	if got.Spec.Design == nil || got.Spec.Design.Depth != plan.DepthSmall || got.SpecHash == stored.SpecHash || len(got.Spec.Requirements) != len(stored.Spec.Requirements) {
		t.Errorf("answer %+v", got)
	}
	wantStage(t, s, id, session.StagePlanned, 1) // a new design needs a new approval
	if code := read(t, s, id).DesignCode[stored.Hash]; code.Plan != stored.Hash || code.Commit != shopCommit || len(code.Evidence) != 1 {
		t.Errorf("the design rests on %+v", code)
	}

	// A new reading of the code gives other numbers, and the links stay.
	change(t, s, id, func(v *session.Session) { v.Code = nil })
	if file := designFile(t, s, id); !strings.Contains(file, "A timer sends mails.") || !strings.Contains(file, "/octo/shop/blob/"+shopCommit+"/list.go#L7") {
		t.Errorf("design.md is\n%s", file)
	}
}

func TestDesignThatFailsTwiceIsNotStored(t *testing.T) {
	log := hushLog(t)
	bad := strings.Replace(smallDesign(t, "A timer"), `"alternatives":["A queue"]`, `"alternatives":[]`, 1)
	s := fakeServer(t, bad, bad)
	id, stored := proven(t, s)
	got := answer[writtenSpec](t, designIt(s, id, stored.Hash), http.StatusOK)
	if !strings.Contains(got.Failed, "stays without a technical design") {
		t.Errorf("failed is %q", got.Failed)
	}
	if !strings.Contains(log.String(), "no alternative") {
		t.Errorf("the log does not say why: %s", log)
	}
	now := getSpec(t, s, id)
	if now.Spec.Design != nil || now.SpecHash != stored.SpecHash || got.SpecHash != stored.SpecHash {
		t.Errorf("stored %+v", now)
	}
	if len(read(t, s, id).DesignCode) != 0 {
		t.Error("the code of a design that is not there is stored")
	}
}

func TestFailedDesignKeepsTheOldOne(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, smallDesign(t, "A timer")) // has one answer
	id, first := designed(t, s)
	for _, provider := range []bool{true, false} {
		if !provider {
			s.provider = nil
		}
		got := answer[writtenSpec](t, designIt(s, id, first.Hash), http.StatusOK)
		if !strings.Contains(got.Failed, "stays as it was") || got.SpecHash != first.SpecHash {
			t.Errorf("answer %+v", got)
		}
	}
}

func TestChangedDesignNeedsNewApproval(t *testing.T) {
	s := fakeServer(t, smallDesign(t, "A timer"))
	id, now := designed(t, s)
	answer[session.Session](t, approveBoth(s, id, now.Hash, now.SpecHash), http.StatusOK)

	// An equal design keeps the approval, and Go sets the depth.
	same := getSpec(t, s, id).Spec
	same.Design.Depth = plan.DepthDeep
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, same), http.StatusOK)
	wantStage(t, s, id, session.StageApproved, 1)

	next := getSpec(t, s, id).Spec
	next.Design.Parts[1].Text = "A person knows it better"
	changed := answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, next), http.StatusOK)
	wantStage(t, s, id, session.StagePlanned, 1)
	if report(t, s, id).Approved || changed.SpecHash == now.SpecHash {
		t.Error("the changed design is approved")
	}
	wantError(t, approveBoth(s, id, now.Hash, now.SpecHash), http.StatusConflict) // the old hash
	answer[session.Session](t, approveBoth(s, id, now.Hash, changed.SpecHash), http.StatusOK)
	wantStage(t, s, id, session.StageApproved, 1)
}

// What a person saves is stored also with problems, which name what is wrong.
func TestEditedDesignWithProblems(t *testing.T) {
	s := fakeServer(t, smallDesign(t, "A timer"))
	id, now := designed(t, s)
	next := now.Spec
	next.Design.Decisions[0].Alternatives = nil
	next.Design.Parts[0].Evidence = []string{"E9"}
	got := answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, next), http.StatusOK)
	for _, words := range []string{"no alternative", `"E9"`} {
		if !slices.ContainsFunc(got.Problems, func(p plan.Problem) bool { return p.Key == plan.DesignKey && strings.Contains(p.Text, words) }) {
			t.Errorf("no problem has %q: %v", words, got.Problems)
		}
	}

	// Without a design nothing is left of it.
	next.Design = nil
	answer[specReport](t, putSpec(t, s, id, now.Hash, got.SpecHash, next), http.StatusOK)
	if v := read(t, s, id); len(v.DesignCode) != 0 {
		t.Errorf("left: %+v", v.DesignCode)
	}
}

func TestDesignMovesWithThePlan(t *testing.T) {
	s := fakeServer(t, smallDesign(t, "A timer"))
	id, old := designed(t, s)
	p := goodPlan()
	p.Tickets[0].Risk = "high"
	save(t, s, id, p)
	got := getSpec(t, s, id)
	if got.Hash == old.Hash || got.Spec.Design == nil || got.Spec.Design.Depth != plan.DepthDeep || got.Spec.Design.Parts[1].Text != "A timer" {
		t.Fatalf("got %+v", got.Spec.Design)
	}
	if !slices.ContainsFunc(got.Problems, func(p plan.Problem) bool { return strings.Contains(p.Text, "rollback") }) {
		t.Errorf("the missing topics are not named: %v", got.Problems)
	}
	v := read(t, s, id)
	if code := v.DesignCode[got.Hash]; len(v.DesignCode) != 1 || len(code.Evidence) != 1 || code.Plan != old.Hash {
		t.Errorf("the design rests on %+v", v.DesignCode)
	}

	// Whoever edits the design does it for the present plan.
	next := got.Spec
	next.Design.Parts[1].Text = "Another timer"
	answer[specReport](t, putSpec(t, s, id, got.Hash, got.SpecHash, next), http.StatusOK)
	if code := read(t, s, id).DesignCode[got.Hash]; code.Plan != got.Hash || len(code.Evidence) != 1 {
		t.Errorf("after an edit: %+v", code)
	}
}

func TestDesignRefused(t *testing.T) {
	s := fakeServer(t)
	s.provider = nobody{t}
	id := scoped(t, s)
	wantError(t, designIt(s, id, "abc"), http.StatusNotFound) // no plan
	wantError(t, designIt(s, unknownID, "abc"), http.StatusNotFound)
	save(t, s, id, goodPlan())
	wantError(t, designIt(s, id, ""), http.StatusBadRequest)
	wantError(t, designIt(s, id, "abc"), http.StatusConflict)
	wantError(t, designIt(s, id, report(t, s, id).Hash), http.StatusNotFound) // no requirements
}

// What a person saves while the model works wins.
func TestDesignChangedMeanwhile(t *testing.T) {
	s := fakeServer(t, smallDesign(t, "A timer"))
	id, stored := proven(t, s)
	g := newGate(s)
	running := make(chan *httptest.ResponseRecorder, 1)
	go func() { running <- designIt(s, id, stored.Hash) }()
	<-g.started
	wantError(t, designIt(s, id, stored.Hash), http.StatusConflict) // one at a time
	next := stored.Spec
	next.Requirements[0].Critical = true
	answer[specReport](t, putSpec(t, s, id, stored.Hash, stored.SpecHash, next), http.StatusOK)
	close(g.open)
	wantError(t, <-running, http.StatusConflict)
	if getSpec(t, s, id).Spec.Design != nil {
		t.Error("the refused design is stored")
	}
}

func TestDesignModuleIsServed(t *testing.T) {
	if w := do(testServer(), newRequest("GET", "/design.mjs", nil)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "startDesign") {
		t.Errorf("status %d", w.Code)
	}
}
