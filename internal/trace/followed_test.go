package trace

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// assumed returns the session of a specification in which R1 comes from the scope item S1 and R2 from the assumption S2.
func assumed() *session.Session {
	p := plan.Plan{Tickets: []plan.Ticket{{Key: "list", Acceptance: []string{"It has names", "It has pages"}}}}
	requirement := func(id, text, criterion string, from int) plan.Requirement {
		return plan.Requirement{ID: id, Text: text, From: []int{from}, Scenarios: []plan.Scenario{{
			ID: id + ".1", Of: []plan.Criterion{{Ticket: "list", Text: criterion}}, Test: "Go test",
		}}}
	}
	s := &session.Session{
		Brief: session.Brief{InScope: []string{"A list"}, Assumptions: []string{"The list has pages"}},
		Plan:  &p,
		Specs: map[string]plan.Spec{plan.Hash(p): {Last: 2, Requirements: []plan.Requirement{
			requirement("R1", "The list SHALL have names", "It has names", 1),
			requirement("R2", "The list SHALL have pages", "It has pages", 2),
		}}},
	}
	s.NumberStatements(0, nil)
	return s
}

func TestConfirmedAssumptionKeepsItsLinks(t *testing.T) {
	s := assumed()
	s.Brief.Assumptions, s.Brief.Decisions = nil, []session.Decision{{What: "The list has pages"}}
	s.NumberStatements(1, nil)
	got := Of(s)
	wantGaps(t, got)
	if got.Needed != 2 || got.Covered != 2 {
		t.Errorf("%d of %d statements are covered, want 2 of 2", got.Covered, got.Needed)
	}
	if !slices.ContainsFunc(got.Links, func(l Link) bool { return l.Statement == "S3" && l.Requirement == "R2" }) {
		t.Errorf("no link from S3 to R2: %+v", got.Links)
	}
	stored := s.Specs[plan.Hash(*s.Plan)].Requirements[1]
	if !slices.Equal(stored.From, []int{2}) {
		t.Errorf("the stored source is %v now", stored.From)
	}
	if !IsCritical(s, stored) {
		t.Error("R2 rests on a decision now, but is not critical")
	}
}

func TestCorrectedAssumptionLosesItsLinks(t *testing.T) {
	s := assumed()
	s.Brief.Assumptions, s.Brief.Decisions = nil, []session.Decision{{What: "The list is endless"}}
	s.NumberStatements(1, nil)
	wantGaps(t, Of(s), "not_specified: S3 !", "unknown: R2 S2")
}
