package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

func reviewIt(s *Server, id, hash string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/review", `{"plan_sha256": "`+hash+`"}`)
}

func qualityNow(t *testing.T, s *Server, id string) qualityReport {
	t.Helper()
	return answer[qualityReport](t, call(s, "GET", "/api/sessions/"+id+"/quality", ""), http.StatusOK)
}

func found(quote, against string) session.ReviewFinding {
	return session.ReviewFinding{
		Category: quality.Scope, Severity: quality.Major, Place: "R1", Quote: quote, Against: against,
		Wrong: "Both cannot hold.", Write: "Write one of them.", Asks: "Which one?",
	}
}

func foundAll(t *testing.T, findings ...session.ReviewFinding) string {
	t.Helper()
	return text(t, map[string]any{"findings": findings})
}

const (
	always = "The system SHALL send a mail at any hour."
	never  = "The system SHALL send no mail at night."
)

// contradicting returns a session whose first two requirements contradict each other.
func contradicting(t *testing.T, s *Server) (id string, stored specReport) {
	t.Helper()
	id, stored = specified(t, s)
	next := stored.Spec
	next.Requirements[0].Text, next.Requirements[1].Text = always, never
	return id, answer[specReport](t, putSpec(t, s, id, stored.Hash, stored.SpecHash, next), http.StatusOK)
}

// has reports whether the report has a finding of the review with this quote. Go quotes the same requirements.
func has(report qualityReport, quote string) bool {
	return slices.ContainsFunc(report.Findings, func(f quality.Finding) bool {
		return f.Wrong == "Both cannot hold." && strings.Contains(f.Evidence, quote)
	})
}

func TestReviewDropsUnknownQuotes(t *testing.T) {
	s := fakeServer(t, foundAll(t, found("Nobody ever said this", ""), found(always, "Nobody ever said this")))
	id, stored := contradicting(t, s)
	before := qualityNow(t, s, id)
	got := answer[qualityReport](t, reviewIt(s, id, stored.Hash), http.StatusOK)
	if got.Score != before.Score || len(got.Findings) != len(before.Findings) || has(got, "Nobody ever said this") {
		t.Errorf("score %d with %d findings, want %d with %d", got.Score, len(got.Findings), before.Score, len(before.Findings))
	}
	if review, ok := read(t, s, id).Reviews[stored.SpecHash]; !ok || review.Findings == nil || len(review.Findings) != 0 {
		t.Errorf("stored %+v, want a review without findings", review)
	}
}

func TestReviewIgnoresScore(t *testing.T) {
	s := fakeServer(t, `{"score": 3, "threshold": 1, "findings": []}`,
		strings.Replace(foundAll(t, found(always, never)), `"category"`, `"score": 1, "lost": 90, "category"`, 1))
	id, stored := contradicting(t, s)
	before := qualityNow(t, s, id)
	if got := answer[qualityReport](t, reviewIt(s, id, stored.Hash), http.StatusOK); got.Score != before.Score || got.Threshold != before.Threshold {
		t.Errorf("score %d of %d, want %d of %d", got.Score, got.Threshold, before.Score, before.Threshold)
	}
	// A finding costs what the rubric says, whatever number stands in it.
	got := answer[qualityReport](t, reviewIt(s, id, stored.Hash), http.StatusOK)
	i := slices.IndexFunc(got.Findings, func(f quality.Finding) bool {
		return strings.Contains(f.Evidence, always) && strings.Contains(f.Evidence, never)
	})
	if i < 0 {
		t.Fatalf("the finding is not in the report: %+v", got.Findings)
	}
	if cost := int(s.rubric.Deductions[quality.Major]); got.Findings[i].Lost > cost {
		t.Errorf("it costs %d, more than the %d of the rubric", got.Findings[i].Lost, cost)
	}
}

func TestReviewStoresContradiction(t *testing.T) {
	s := fakeServer(t, foundAll(t, found(always, never)))
	id, stored := contradicting(t, s)
	answer[session.Session](t, approveBoth(s, id, stored.Hash, stored.SpecHash), http.StatusOK)
	got := answer[qualityReport](t, reviewIt(s, id, stored.Hash), http.StatusOK)
	if got.SpecHash != stored.SpecHash || !has(got, always) || !has(got, never) {
		t.Errorf("the report has no such finding: %+v", got.Findings)
	}
	wantStage(t, s, id, session.StageApproved, 1) // a review changes nothing that was approved
	review := read(t, s, id).Reviews[stored.SpecHash]
	if review.Plan != stored.Hash || len(review.Findings) != 1 || review.Findings[0] != found(always, never) {
		t.Errorf("stored %+v", review)
	}
	if again := qualityNow(t, s, id); again.Score != got.Score || !has(again, never) {
		t.Error("GET quality has another report")
	}
}

func TestReviewLapsesWithPlan(t *testing.T) {
	s := fakeServer(t, foundAll(t, found(always, never)))
	id, stored := contradicting(t, s)
	answer[qualityReport](t, reviewIt(s, id, stored.Hash), http.StatusOK)

	// The specification stays equal with this change.
	p := goodPlan()
	p.Summary = "Plants get enough water."
	save(t, s, id, p)
	if now := getSpec(t, s, id); now.Hash == stored.Hash || now.SpecHash != stored.SpecHash {
		t.Fatalf("the test needs another plan with an equal specification: %+v", now)
	}
	if has(qualityNow(t, s, id), always) {
		t.Error("the finding counts for another plan")
	}

	save(t, s, id, goodPlan())
	now := getSpec(t, s, id)
	if !has(qualityNow(t, s, id), always) {
		t.Error("the finding does not count after the change was taken back")
	}
	now.Spec.Requirements[1].Text = "The system SHALL send mails also at night."
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, now.Spec), http.StatusOK)
	if has(qualityNow(t, s, id), never) {
		t.Error("the finding counts for another specification")
	}
}

func TestReviewRefused(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, `{}`, `{}`)
	model := s.provider
	s.provider = nobody{t}
	id := scoped(t, s)
	wantError(t, reviewIt(s, unknownID, "abc"), http.StatusNotFound)
	wantError(t, reviewIt(s, id, "abc"), http.StatusNotFound) // no plan
	save(t, s, id, goodPlan())
	wantError(t, reviewIt(s, id, ""), http.StatusBadRequest)
	wantError(t, reviewIt(s, id, "abc"), http.StatusConflict)
	hash := report(t, s, id).Hash
	wantError(t, reviewIt(s, id, hash), http.StatusNotFound) // no specification
	stored := answer[specReport](t, putSpec(t, s, id, hash, "", plan.Spec{}), http.StatusOK)

	s.provider = model
	wantError(t, reviewIt(s, id, hash), http.StatusBadGateway) // two bad answers
	s.provider = nil
	wantError(t, reviewIt(s, id, hash), http.StatusServiceUnavailable)
	s.provider = nobody{t}
	stored.Spec.Requirements[0].Text = "It works."
	answer[specReport](t, putSpec(t, s, id, hash, stored.SpecHash, stored.Spec), http.StatusOK)
	wantError(t, reviewIt(s, id, hash), http.StatusUnprocessableEntity) // no valid files
	if got := read(t, s, id).Reviews; len(got) != 0 {
		t.Errorf("stored %+v", got)
	}
}

// What a person saves while the model works wins.
func TestReviewChangedMeanwhile(t *testing.T) {
	s := fakeServer(t, foundAll(t, found(always, never)))
	id, stored := contradicting(t, s)
	g := newGate(s)
	running := make(chan *httptest.ResponseRecorder, 1)
	go func() { running <- reviewIt(s, id, stored.Hash) }()
	<-g.started
	wantError(t, reviewIt(s, id, stored.Hash), http.StatusConflict) // one at a time
	next := stored.Spec
	next.Requirements[0].Critical = true
	answer[specReport](t, putSpec(t, s, id, stored.Hash, stored.SpecHash, next), http.StatusOK)
	close(g.open)
	wantError(t, <-running, http.StatusConflict)
	if got := read(t, s, id).Reviews; len(got) != 0 {
		t.Errorf("stored %+v", got)
	}
}

func TestReviewModelIsAsked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "review.json")
	if err := os.WriteFile(file, []byte("["+foundAll(t, found(always, never))+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := fakeServer(t).cfg
	cfg.ReviewModel = file
	s := newServer(cfg, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	s.provider = nobody{t} // the model of the other steps
	id, stored := contradicting(t, s)
	if got := answer[qualityReport](t, reviewIt(s, id, stored.Hash), http.StatusOK); !has(got, never) {
		t.Errorf("the answer of the other model is not there: %+v", got.Findings)
	}
}

func TestReviewModelRefusedAtStart(t *testing.T) {
	none := func(string) string { return "" }
	local := Config{LLM: "openai", LLMURL: "http://localhost:11434/v1", Model: "small"}
	for _, tt := range []struct {
		name, model string
		cfg         Config
		want        string // in the error, or "" for none
	}{
		{"empty", "", local, ""},
		{"local", "other", local, ""},
		{"claude", "other", Config{}, ""},
		{"the words would leave this machine", "big:cloud", local, "ollama.com"},
		{"no file of answers", filepath.Join(t.TempDir(), "none.json"), Config{LLM: "fake", Model: fakeServer(t).cfg.Model}, "none.json"},
	} {
		tt.cfg.ReviewModel = tt.model
		err := CheckProvider(tt.cfg, none)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "--review-model")) {
			t.Errorf("%s: error %v, want %q", tt.name, err, tt.want)
		}
	}
}
