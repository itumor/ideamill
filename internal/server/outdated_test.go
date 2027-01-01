package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
)

const (
	nonsense      = "The moon is made of cheese."
	reviewItAgain = "Review the specification again"
)

// outdatedServer is a server with a gate and a model whose reviews find nothing.
func outdatedServer(t *testing.T) (*Server, *labelHub) {
	t.Helper()
	nothing := foundAll(t, []session.ReviewFinding{}...)
	s := fakeServer(t, nothing, nothing)
	s.gated = true
	return s, withLabelHub(t, s)
}

// reviewedSpec returns a session with 100 points and a review without findings.
func reviewedSpec(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id, hash = complete(t, s)
	answer[qualityReport](t, reviewIt(s, id, hash), http.StatusOK)
	wantOutdated(t, s, id, false)
	return id, hash
}

// redesign saves another text of the architecture as the page does, and returns the old one.
func redesign(t *testing.T, s *Server, id, text string) string {
	t.Helper()
	now := getSpec(t, s, id)
	parts := now.Spec.Design.Parts
	i := slices.IndexFunc(parts, func(part plan.DesignPart) bool { return part.Topic == plan.TopicArchitecture })
	if i < 0 {
		t.Fatal("the design has no architecture")
	}
	old := parts[i].Text
	parts[i].Text = text
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, now.Spec), http.StatusOK)
	return old
}

func wantOutdated(t *testing.T, s *Server, id string, want bool) {
	t.Helper()
	got := answer[map[string]any](t, call(s, "GET", "/api/sessions/"+id+"/quality", ""), http.StatusOK)
	if got["review_outdated"] != want {
		t.Errorf("review_outdated is %v, want %v", got["review_outdated"], want)
	}
	failed := slices.ContainsFunc(qualityNow(t, s, id).Checks, func(check quality.Mandatory) bool { return check.Name == quality.MustReview && !check.OK })
	if failed != want {
		t.Errorf("the check of the review fails: %v, want %v", failed, want)
	}
}

func wantReleased(t *testing.T, s *Server, id, hash string) {
	t.Helper()
	got := answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", "send", "store"), http.StatusOK)
	if len(got.Released) != 2 {
		t.Errorf("released %+v, want 2 tickets", got.Released)
	}
}

func TestOutdatedAfterDesignByHand(t *testing.T) {
	s, h := outdatedServer(t)
	id, hash := reviewedSpec(t, s)
	redesign(t, s, id, nonsense)
	wantPoints(t, s, id, 100) // the points alone would let it pass
	wantOutdated(t, s, id, true)
	publishComplete(t, s, h, id, hash)
	wantRefused(t, s, h, id, hash, reviewItAgain)
}

func TestOutdatedEndsWithNewReview(t *testing.T) {
	s, h := outdatedServer(t)
	id, hash := reviewedSpec(t, s)
	redesign(t, s, id, "A clock reads the list each Monday.")
	wantOutdated(t, s, id, true)
	if got := answer[qualityReport](t, reviewIt(s, id, hash), http.StatusOK); got.ReviewOutdated {
		t.Error("the answer of the review says that it is outdated")
	}
	wantOutdated(t, s, id, false)
	publishComplete(t, s, h, id, hash)
	wantReleased(t, s, id, hash)
}

func TestOutdatedEndsWhenTakenBack(t *testing.T) {
	s, h := outdatedServer(t)
	id, hash := reviewedSpec(t, s)
	old := redesign(t, s, id, nonsense)
	wantOutdated(t, s, id, true)
	redesign(t, s, id, old)
	wantOutdated(t, s, id, false)
	if got := len(read(t, s, id).Reviews); got != 1 {
		t.Errorf("%d reviews, want the old one alone", got)
	}
	publishComplete(t, s, h, id, hash)
	wantReleased(t, s, id, hash)
}

func TestNeverReviewedIsNotOutdated(t *testing.T) {
	s, h := outdatedServer(t)
	id, hash := complete(t, s)
	wantOutdated(t, s, id, false)
	redesign(t, s, id, "A clock reads the list each Monday.")
	wantOutdated(t, s, id, false)
	for _, check := range qualityNow(t, s, id).Checks {
		if check.Name == quality.MustReview {
			t.Errorf("there is a new check: %+v", check)
		}
	}
	publishComplete(t, s, h, id, hash)
	wantReleased(t, s, id, hash)
}

func TestOutdatedExportIsDraft(t *testing.T) {
	s, _ := outdatedServer(t)
	id, _ := reviewedSpec(t, s)
	proposal := func() string { return unpacked(t, download(s, id))["openspec/changes/ideamill-"+id+"/proposal.md"] }
	if got := proposal(); got == "" || strings.Contains(got, "DRAFT") {
		t.Errorf("before the change proposal.md is\n%s", got)
	}
	redesign(t, s, id, nonsense)
	if got := proposal(); !strings.Contains(got, "DRAFT") || !strings.Contains(got, reviewItAgain) {
		t.Errorf("after the change proposal.md is\n%s", got)
	}
}

func TestOutdatedPlanCanBeApproved(t *testing.T) {
	s, _ := outdatedServer(t)
	id, hash := reviewedSpec(t, s)
	redesign(t, s, id, nonsense)
	wantOutdated(t, s, id, true)
	answer[session.Session](t, approveBoth(s, id, hash, report(t, s, id).SpecHash), http.StatusOK)
	wantStage(t, s, id, session.StageApproved, 1)
}
