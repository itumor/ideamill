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

func TestCreatedRepoKeepsScore(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id, hash := homelessRoadmap(t, s)
	design := &plan.Design{Depth: plan.DepthSmall, Parts: []plan.DesignPart{
		{Topic: plan.TopicCurrentState, Text: "There is nothing yet."}, {Topic: plan.TopicArchitecture, Text: "A timer sends the mails."},
	}}
	stored := answer[specReport](t, putSpec(t, s, id, hash, "", plan.Spec{Design: design}), http.StatusOK)
	score := func() qualityReport {
		t.Helper()
		return answer[qualityReport](t, call(s, "GET", "/api/sessions/"+id+"/quality", ""), http.StatusOK)
	}
	answer[session.Session](t, approveBoth(s, id, hash, stored.SpecHash), http.StatusOK)
	before := score()
	if before.Score == 0 {
		t.Fatal("the specification has no points that could be lost")
	}

	// A creation that stops halfway changes nothing either.
	h.fails = "POST /git/trees"
	wantError(t, createIt(t, s, id, hash, nil), http.StatusBadGateway)
	if got := score(); got.Score != before.Score {
		t.Errorf("score %d after a break, %d before", got.Score, before.Score)
	}
	h.fails = ""
	answer[tracker.NewRepoResult](t, createIt(t, s, id, hash, nil), http.StatusOK)
	if got := read(t, s, id); got.Repo != "octo/shop" || got.CreatedRepos["octo/shop"].Commit != h.main || len(got.Repos["octo/shop"].Names) == 0 {
		t.Errorf("repo %q, created %+v, read %+v", got.Repo, got.CreatedRepos, got.Repos)
	}

	after := score()
	if after.Score != before.Score || len(after.Findings) != len(before.Findings) {
		t.Errorf("score %d with %+v, before %d with %+v", after.Score, after.Findings, before.Score, before.Findings)
	}
	if slices.ContainsFunc(after.Findings, func(f quality.Finding) bool { return strings.Contains(f.Wrong, "a repo that was not read") }) {
		t.Errorf("the repo has to be read: %+v", after.Findings)
	}
	for _, c := range after.Categories {
		if c.Counted != (c.Name != quality.Repository) {
			t.Errorf("with a new repo: %+v", c)
		}
	}

	// A repo that existed before loses the points as ever.
	change(t, s, id, func(v *session.Session) { v.Repo = "octo/old" })
	if got := score(); got.Score >= before.Score {
		t.Errorf("score %d with a repo that was not read, %d without one", got.Score, before.Score)
	}
}
