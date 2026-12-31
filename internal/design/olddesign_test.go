package design

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	repoA = "octo/shop" // the old design was written from its code
	repoB = "octo/other"
)

// oldWords stand in each text of the old design, and nowhere else in the session.
var oldWords = []string{"old-state", "old-architecture", "old-what", "old-why", "old-alternative", "old-topic-reason"}

// sessionWithOldDesign has a design that was written from repo A, and the code of repo A and of the public repo B.
func sessionWithOldDesign(present string, private, allowed bool) *session.Session {
	sess := sessionWith("low")
	hash := plan.Hash(*sess.Plan)
	a := sess.Code[repoA]
	a.Private, a.Allowed = private, allowed
	sess.Code[repoA] = a
	sess.Code[repoB] = session.Code{
		Commit: "beef5678", Files: []session.CodeFile{{Path: "other.go"}},
		Evidence: []session.Evidence{{ID: "E1", File: "other.go", Line: 1, Quote: "package other", Says: "It is another program"}},
	}
	spec := sess.Specs[hash]
	spec.Design = &plan.Design{
		Depth: plan.DepthSmall,
		Parts: []plan.DesignPart{
			{Topic: plan.TopicCurrentState, Text: "old-state", Evidence: []string{"E1"}},
			{Topic: plan.TopicsOf(plan.DepthSmall)[1], Text: "old-architecture"},
		},
		Decisions: []plan.DesignDecision{{What: "old-what", Why: "old-why", Alternatives: []string{"old-alternative"}}},
		NotNeeded: []plan.DesignSkip{{Topic: plan.TopicRollback, Why: "old-topic-reason"}},
	}
	sess.Specs[hash] = spec
	sess.DesignCode = map[string]session.DesignCode{hash: {Plan: hash, Repo: repoA, Commit: a.Commit, Evidence: a.Evidence}}
	sess.Repo = present
	return sess
}

// wantOldDesign writes the design again and wants all of the old one in the question, or nothing of it.
func wantOldDesign(t *testing.T, sess *session.Session, sent bool) {
	t.Helper()
	m := &model{answers: []plan.Design{good(plan.DepthSmall)}}
	if _, _, err := Write(t.Context(), m, sess); err != nil {
		t.Fatal(err)
	}
	if len(m.prompts) != 1 {
		t.Fatalf("the model was asked %d times, want 1", len(m.prompts))
	}
	for _, word := range oldWords {
		if strings.Contains(m.prompts[0], word) != sent {
			t.Errorf("%q in the question: %t, want %t", word, !sent, sent)
		}
	}
	stored := sess.Specs[plan.Hash(*sess.Plan)].Design
	if stored == nil || len(stored.Parts) != 2 || stored.Parts[0].Text != "old-state" {
		t.Errorf("the stored design changed: %+v", stored)
	}
}

func TestOldDesignOfClosedRepoStaysAwayWithOtherRepo(t *testing.T) {
	wantOldDesign(t, sessionWithOldDesign(repoB, true, false), false)
}

func TestOldDesignOfClosedRepoStaysAwayWithoutRepo(t *testing.T) {
	wantOldDesign(t, sessionWithOldDesign("", true, false), false)
}

func TestOldDesignOfOpenRepoIsSent(t *testing.T) {
	for name, tt := range map[string]struct {
		present          string
		private, allowed bool
	}{
		"public, session on A":  {repoA, false, false},
		"public, session on B":  {repoB, false, false},
		"allowed, session on A": {repoA, true, true},
		"allowed, session on B": {repoB, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			wantOldDesign(t, sessionWithOldDesign(tt.present, tt.private, tt.allowed), true)
		})
	}
}

func TestOldDesignOfUnknownRepoStaysAway(t *testing.T) {
	for name, present := range map[string]string{"session on B": repoB, "no repo": "", "session on A": repoA} {
		t.Run(name, func(t *testing.T) {
			sess := sessionWithOldDesign(present, false, false)
			delete(sess.Code, repoA)
			wantOldDesign(t, sess, false)
		})
	}
}
