package quality

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestMissingCountsNoDecision(t *testing.T) {
	r := rubric(t)
	s := good()
	if points, others := Missing(s, &r); points != 0 || others != 0 {
		t.Fatalf("a good one misses %d points and %d others: %+v", points, others, Ready(s, &r))
	}
	s.Questions = []session.Question{{ID: "q", Title: "Readers", Text: asks}}
	if points, others := Missing(s, &r); points != 0 || others != 0 {
		t.Errorf("an open question counts as %d points and %d others", points, others)
	}
	s.Questions = nil
	s.Proposal[session.PartSuccess] = nil
	if _, others := Missing(s, &r); others != 1 {
		t.Errorf("without a success criterion %d others", others)
	}
	r.Threshold = 101
	report := Check(Input{Session: s}, r, nil)
	if points, _ := Missing(s, &r); points != 101-report.Score {
		t.Errorf("%d points are missing with the score %d", points, report.Score)
	}
	if _, others := Missing(s, nil); others != 2 {
		t.Errorf("without a rubric %d others, want that and the success criterion", others)
	}
}

func TestCriticalAssumptionsAreThoseOfTheGate(t *testing.T) {
	r := rubric(t)
	s := good()
	for i := range s.Plan.Tickets {
		s.Plan.Tickets[i].Risk = "high"
	}
	named := CriticalAssumptions(s)
	reasons := 0
	for _, check := range MandatoryChecks(s, &r) {
		if check.Name != MustAssumptions {
			continue
		}
		reasons = len(check.Reasons)
		for i, one := range named {
			if !strings.Contains(check.Reasons[i].Text, one.ID) {
				t.Errorf("the gate says %q and not %s", check.Reasons[i].Text, one.ID)
			}
		}
	}
	if len(named) != reasons {
		t.Errorf("%d assumptions, and the gate has %d reasons", len(named), reasons)
	}
	s.Plan = nil
	if got := CriticalAssumptions(s); len(got) != 0 {
		t.Errorf("without a plan: %+v", got)
	}
}
