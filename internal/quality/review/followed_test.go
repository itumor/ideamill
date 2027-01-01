package review

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestReviewFollowsConfirmedAssumption(t *testing.T) {
	const text = "Mails can be sent"
	s := written()
	old := s.Assumptions()[0]
	requirements := s.Specs[plan.Hash(*s.Plan)].Requirements
	for i := range requirements {
		requirements[i].From = []int{numberIn(t, old.ID)}
	}
	s.Brief.Assumptions, s.Brief.Decisions = nil, []session.Decision{{What: text}}
	s.NumberStatements(session.NoMessage, nil)
	next := s.Followed[old.ID]
	if next == "" {
		t.Fatalf("nothing follows %s: %v", old.ID, s.Followed)
	}

	var q question
	if err := json.Unmarshal([]byte(promptFor(t, s)), &q); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(q.Files, func(f file) bool { return strings.HasSuffix(f.Name, "traceability.md") })
	if i < 0 {
		t.Fatal("the reviewer gets no traceability.md")
	}
	if table := q.Files[i].Text; !strings.Contains(table, next) || strings.Contains(table, "no longer in the brief") {
		t.Errorf("the table does not lead to %s:\n%s", next, table)
	}
	if got := requirements[0].From; !slices.Equal(got, []int{numberIn(t, old.ID)}) {
		t.Errorf("the stored source is %v now", got)
	}
}

func numberIn(t *testing.T, id string) int {
	t.Helper()
	var n int
	if err := json.Unmarshal([]byte(strings.TrimPrefix(id, "S")), &n); err != nil {
		t.Fatal(err)
	}
	return n
}
