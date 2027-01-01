package loop

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

// confirmedLater returns good with an assumption from which R1 comes and that was confirmed after that, the sources of R1 as
// they are stored, and the number of the decision.
func confirmedLater(t *testing.T) (s *session.Session, stored []int, next int) {
	t.Helper()
	const text = "The owner reads mails"
	s = good()
	s.Brief.Assumptions = []string{text}
	s.NumberStatements(session.NoMessage, nil)
	old := numberOf(s.Assumptions()[0])
	first := &s.Specs[plan.Hash(*s.Plan)].Requirements[0]
	first.From = append(first.From, old)
	s.Brief.Assumptions, s.Brief.Decisions = nil, append(s.Brief.Decisions, session.Decision{What: text})
	s.NumberStatements(session.NoMessage, nil)
	now := s.Sources([]int{old})
	if now[0] == old {
		t.Fatalf("nothing follows S%d", old)
	}
	return s, slices.Clone(first.From), now[0]
}

func TestImprovingFollowsConfirmedAssumption(t *testing.T) {
	s, stored, next := confirmedLater(t)
	// The model returns the numbers that it sees.
	better := improved(returned(s, func(r *requirement) { r.Name, r.From = "The good one", s.Sources(r.From) }))
	got, model := run(t, s, 1, lost(4), better, lost(2))
	if one := got.Spec.Requirements[0]; one.Name != "The good one" || !slices.Equal(one.From, stored) {
		t.Errorf("kept %q with the sources %v, want %v", one.Name, one.From, stored)
	}
	var q question
	if err := json.NewDecoder(strings.NewReader(model.prompts[1])).Decode(&q); err != nil {
		t.Fatal(err)
	}
	if from := q.Requirements[0].From; !slices.Contains(from, next) || slices.Contains(from, stored[len(stored)-1]) {
		t.Errorf("the model sees the sources %v, want S%d in place of S%d", from, next, stored[len(stored)-1])
	}
	for _, one := range q.Findings {
		if strings.Contains(one.Wrong, "does not exist") {
			t.Errorf("a task for a link that holds: %+v", one)
		}
	}
	// Nothing is lost by the confirmation itself.
	rubric, err := quality.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if report := quality.Check(quality.Input{Session: s}, rubric, nil); report.Score != 100 {
		t.Errorf("score %d, want 100: %+v", report.Score, report.Findings)
	}
}

func TestImprovingKeepsFollowedSource(t *testing.T) {
	s, stored, _ := confirmedLater(t)
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.Name, r.From = "Other", stored[:len(stored)-1] })), "lost the statement")
}

func TestStoredSources(t *testing.T) {
	c := &change{runner: &runner{sess: &session.Session{Followed: map[string]string{"S4": "S9"}}}}
	for name, one := range map[string]struct{ old, given, want []int }{
		"nothing followed": {[]int{1, 2}, []int{2, 3, 1}, []int{2, 3, 1}},
		"unchanged":        {[]int{4, 1, 9}, []int{9, 1}, []int{4, 1, 9}},
		"one more":         {[]int{4, 1}, []int{9, 1, 2}, []int{4, 1, 2}},
		"one less":         {[]int{4, 1}, []int{1}, []int{1}},
		"new requirement":  {nil, []int{9}, []int{9}},
	} {
		if got := c.storedSources(one.old, one.given); !slices.Equal(got, one.want) {
			t.Errorf("%s: %v, want %v", name, got, one.want)
		}
	}
}
