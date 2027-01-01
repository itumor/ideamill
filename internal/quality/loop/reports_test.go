package loop

import (
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// An improvement that changes only a ticket leaves the specification equal, and both revisions are reported all the same.
func TestRunReportsStartAndBest(t *testing.T) {
	s := good()
	old := s.Plan.Tickets[0]
	change := answer{Tickets: []ticket{{old.Key, old.Title, "A person gets a mail in time when a plant is dry", old.Build, old.Acceptance, old.Tests, old.NotIn, false}}}
	got, _ := run(t, s, 3, lost(3), change, lost(0))
	wantStop(t, got, session.StopPassed, 1, 100)
	if len(got.Reports) != 2 {
		t.Fatalf("%d reports", len(got.Reports))
	}
	start, best := got.Reports[0], got.Reports[1]
	if start.SpecHash != best.SpecHash || start.Plan != plan.Hash(*s.Plan) || best.Plan != plan.Hash(got.Plan) || start.Key() == best.Key() {
		t.Errorf("the revisions are not told apart: %+v, %+v", start, best)
	}
	if start.Score != 88 || best.Score != 100 || len(start.Findings) != 3 || len(best.Findings) != 0 || !start.Reviewed || !best.Reviewed {
		t.Errorf("from %d points with %+v to %d with %+v", start.Score, start.Findings, best.Score, best.Findings)
	}
	if !start.Time.Before(best.Time) || !best.Time.Equal(got.Revision.Time) {
		t.Errorf("times %v and %v", start.Time, best.Time)
	}
	sum := 0
	for _, c := range start.Categories {
		sum += c.Points
	}
	if sum != start.Score {
		t.Errorf("the categories have %d points", sum)
	}
}

func TestRunWithoutChangeReportsOnce(t *testing.T) {
	got, _ := run(t, good(), 3, lost(2))
	if len(got.Reports) != 1 || got.Reports[0].Score != 92 || !got.Reports[0].Reviewed {
		t.Errorf("reports %+v", got.Reports)
	}
}
