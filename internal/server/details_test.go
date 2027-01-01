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

const (
	carefulText   = "The page SHALL show signs of HTML as plain text."
	carefulReason = "A name could break the page."
)

// wordingWithDetail is wording for the good plan, in which the requirement at this place, counted from 1, is a careful detail.
func wordingWithDetail(t *testing.T, place int) string {
	t.Helper()
	var answer map[string]any
	if err := json.Unmarshal([]byte(wording(t, criteriaOf(goodPlan())...)), &answer); err != nil {
		t.Fatal(err)
	}
	answer["requirements"].([]any)[place-1].(map[string]any)["text"] = carefulText
	answer["details"] = []map[string]any{{"requirement": place, "statement": 1, "reason": carefulReason}}
	return text(t, answer)
}

func sourceGap(t *testing.T, s *Server, id, requirement string) bool {
	t.Helper()
	got := answer[traceReport](t, call(s, "GET", "/api/sessions/"+id+"/trace", ""), http.StatusOK)
	return slices.ContainsFunc(got.Gaps, func(g trace.Gap) bool {
		return g.Kind == trace.WithoutSource && slices.Contains(g.Numbers, requirement)
	})
}

// refuse presses the button for R2, after which its gap counts.
func refuse(t *testing.T, s *Server, id string) session.Session {
	t.Helper()
	got := answer[session.Session](t, call(s, "DELETE", "/api/sessions/"+id+"/details/R2", ""), http.StatusOK)
	if !got.Details["R2"].Refused || !sourceGap(t, s, id, "R2") {
		t.Errorf("no gap after the person refused %+v", got.Details)
	}
	return got
}

func TestRefusedDetailIsAGapAgain(t *testing.T) {
	s := fakeServer(t, wordingWithDetail(t, 2))
	id, hash := ready(t, s)
	answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK)
	if one := read(t, s, id).Details["R2"]; one.Text != carefulText || one.Statement != "S1" || one.Reason != carefulReason || one.Refused {
		t.Fatalf("stored %+v", one)
	}
	if sourceGap(t, s, id, "R2") || !sourceGap(t, s, id, "R1") {
		t.Error("want a gap for R1 and none for the detail R2")
	}
	wantError(t, call(s, "DELETE", "/api/sessions/0123456789abcdef/details/R2", ""), http.StatusNotFound)
	wantError(t, call(s, "DELETE", "/api/sessions/"+id+"/details/R1", ""), http.StatusNotFound)
	answer[session.Session](t, approveBoth(s, id, hash, getSpec(t, s, id).SpecHash), http.StatusOK)
	if got := refuse(t, s, id); got.Stage != session.StageApproved {
		t.Errorf("the approval is gone: %s", got.Stage)
	}
}

func TestRefusedDetailStaysOutAfterWriting(t *testing.T) {
	s := fakeServer(t, wordingWithDetail(t, 2), wordingWithDetail(t, 3))
	id, hash := ready(t, s)
	answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK)
	refuse(t, s, id)

	// The requirements are written once more, and the model says the same again about the same words with another number.
	change(t, s, id, func(v *session.Session) { v.Specs = map[string]plan.Spec{hash: {Last: 4}} })
	again := answer[writtenSpec](t, writeIt(s, id, hash), http.StatusOK)
	i := slices.IndexFunc(again.Spec.Requirements, func(r plan.Requirement) bool { return r.Text == carefulText })
	if again.Failed != "" || i < 0 || again.Spec.Requirements[i].ID == "R2" {
		t.Fatalf("the model was not asked again: %+v", again)
	}
	if !sourceGap(t, s, id, again.Spec.Requirements[i].ID) {
		t.Error("the model took the gap away again")
	}
}

func TestRefusedDetailStaysOutAfterImproving(t *testing.T) {
	adding := text(t, map[string]any{"details": []map[string]any{{"requirement": "R2", "statement": 1, "reason": carefulReason}}})
	s, id, hash := perfect(t)
	change(t, s, id, func(v *session.Session) {
		spec := v.Specs[hash]
		spec.Requirements[1].From, spec.Requirements[1].Critical = []int{}, true
		v.Specs[hash] = spec
	})
	if !sourceGap(t, s, id, "R2") {
		t.Fatal("R2 has a source")
	}
	s.provider = fakeServer(t, text(t, map[string]any{"findings": []any{}}), adding, text(t, map[string]any{"findings": []any{}}), adding).provider
	before := getSpec(t, s, id).SpecHash
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopPassed || got.Changed || getSpec(t, s, id).SpecHash != before || sourceGap(t, s, id, "R2") {
		t.Fatalf("the improvement did not add the detail: %+v", got)
	}
	refuse(t, s, id)
	got = answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Rounds != 1 || !sourceGap(t, s, id, "R2") || !read(t, s, id).Details["R2"].Refused {
		t.Errorf("the model took the gap away again: %+v", got)
	}
}
