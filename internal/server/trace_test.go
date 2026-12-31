package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/trace"
)

func TestTraceCall(t *testing.T) {
	s := sessionServer(t)
	path := func(id string) string { return "/api/sessions/" + id + "/trace" }
	wantError(t, call(s, "GET", path("0123456789abcdef"), ""), http.StatusNotFound)
	wantError(t, call(s, "GET", path(scoped(t, s)), ""), http.StatusNotFound) // no plan
	id, _ := planned(t, s)
	wantError(t, call(s, "GET", path(id), ""), http.StatusNotFound) // no specification

	id, stored := specified(t, s)
	w := call(s, "GET", path(id), "")
	got := answer[traceReport](t, w, http.StatusOK)
	if got.Hash != stored.Hash || got.SpecHash != stored.SpecHash {
		t.Errorf("hashes %q and %q, want %q and %q", got.Hash, got.SpecHash, stored.Hash, stored.SpecHash)
	}
	if !slices.ContainsFunc(got.Links, func(l trace.Link) bool { return l.Requirement == "R1" && l.Ticket != "" }) {
		t.Errorf("R1 leads to no ticket: %+v", got.Links)
	}
	// Plain requirements name no statement, so the scope item of the brief has none.
	if !slices.ContainsFunc(got.Gaps, func(g trace.Gap) bool {
		return g.Kind == trace.NotSpecified && slices.Equal(g.Numbers, []string{"S1"})
	}) {
		t.Errorf("no gap for S1: %+v", got.Gaps)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plan_sha256", "spec_sha256", "links", "gaps"} {
		if _, ok := body[name]; !ok {
			t.Errorf("the answer has no %s", name)
		}
	}
	if again := getSpec(t, s, id); again.SpecHash != stored.SpecHash {
		t.Error("the call changed the specification")
	}
}
