package quality

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestReadyWantsPresentReview(t *testing.T) {
	r := rubric(t)
	s := good()
	hash := plan.Hash(*s.Plan)
	s.Reviews = map[string]session.Review{plan.HashSpec(s.Specs[hash]): {Plan: hash}}
	if reasons := Ready(s, &r); len(reasons) != 0 {
		t.Fatalf("a reviewed specification is not ready: %+v", reasons)
	}

	old := s.Specs[hash]
	setSpec(s, func(spec *plan.Spec) { spec.Last++ }) // another text with the same points
	wantAgain := func(others int) {
		t.Helper()
		reasons := Ready(s, &r)
		if len(reasons) != others+1 {
			t.Fatalf("reasons %+v, want %d", reasons, others+1)
		}
		if last := reasons[others]; last.Place == "" || !strings.Contains(last.Text, "Review the specification again") {
			t.Errorf("the last reason is %+v", last)
		}
	}
	wantAgain(0)
	if got := failed(MandatoryChecks(s, &r)); !slices.Equal(got, []string{MustReview}) {
		t.Errorf("failed %q, want only %q", got, MustReview)
	}

	// Beside another failed check the check is left out, and the reason is not.
	s.Questions = []session.Question{{ID: "q", Text: "How often?"}}
	wantAgain(1)
	if got := failed(MandatoryChecks(s, &r)); !slices.Equal(got, []string{MustOpen}) {
		t.Errorf("failed %q, want only %q", got, MustOpen)
	}

	s.Questions = nil
	s.Specs[hash] = old
	if reasons := Ready(s, &r); len(reasons) != 0 {
		t.Errorf("after the change was taken back: %+v", reasons)
	}
}
