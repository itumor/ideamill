package quality

import (
	"slices"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const asks = "Who may see the mails?"

// gap is a finding of the review as review.ForQuality makes it.
func gap(quote string) Finding {
	return Finding{Category: Specification, Severity: Major, Place: "R1", Evidence: `"` + quote + `"`, Wrong: "Nothing says who sees them.", Write: "Write it."}
}

// put lets improving have asked these questions. They are open in the interview.
func put(s *session.Session, asked ...session.Asked) {
	s.Revisions = map[string]session.Revision{"x": {Time: time.Unix(1, 0), Asked: asked}}
	for _, one := range asked {
		s.Questions = append(s.Questions, session.Question{ID: "improve-1", Title: "Open", Text: one.Text})
	}
}

// withTicket changes the only ticket and moves the specification to the new plan.
func withTicket(s *session.Session, change func(*plan.Ticket)) {
	old := plan.Hash(*s.Plan)
	change(&s.Plan.Tickets[0])
	hash := plan.Hash(*s.Plan)
	s.Specs = map[string]plan.Spec{hash: s.Specs[old]}
	s.DesignCode = map[string]session.DesignCode{hash: s.DesignCode[old]}
}

func waiting(r Report) []Finding {
	return slices.DeleteFunc(slices.Clone(r.Findings), func(f Finding) bool { return !f.Waits })
}

func TestAnsweredFindingCostsAgain(t *testing.T) {
	s := good()
	put(s, session.Asked{Text: asks, Place: "R1", Quote: "nobody else", About: "Other words"})
	report := check(t, s, gap("Nobody else"))
	if list := waiting(report); report.Score != 96 || len(list) != 1 || list[0].Lost != 0 || list[0].Place != "R1" {
		t.Errorf("open: score %d with %+v", report.Score, report.Findings)
	}
	s.Questions = nil
	report = check(t, s, gap("nobody else"))
	if report.Score != 96 || len(waiting(report)) != 0 || report.Findings[0].Lost != 4 {
		t.Errorf("answered: score %d with %+v", report.Score, report.Findings)
	}
	if report = check(t, s); report.Score != 100 {
		t.Errorf("answered and corrected: score %d", report.Score)
	}
	// In the mode autonomous the question is an open point.
	s.Brief.Risks = []string{session.OpenPointMark + asks}
	if report = check(t, s, gap("nobody else")); report.Score != 96 || len(waiting(report)) != 1 {
		t.Errorf("open point: score %d with %+v", report.Score, report.Findings)
	}
}

func TestWhatWaits(t *testing.T) {
	against := gap("nobody else")
	against.Evidence += ` against "everybody"`
	blocker := gap("nobody else")
	blocker.Severity = Blocker
	for _, tt := range []struct {
		name  string
		asked session.Asked
		found Finding
		waits bool
	}{
		{"a contradiction", session.Asked{Place: "R1", Quote: "nobody else"}, against, true},
		{"a blocker", session.Asked{Place: "R1", Quote: "nobody else"}, blocker, true},
		{"no quote, same subject", session.Asked{Place: "R1", About: "nothing says who sees them"}, gap("nobody else"), true},
		{"no quote, other subject", session.Asked{Place: "R1", About: "It is slow."}, gap("nobody else"), false},
		{"other quote", session.Asked{Place: "R1", Quote: "somebody", About: "Nothing says who sees them."}, gap("nobody else"), false},
		{"other place", session.Asked{Place: "R2", Quote: "nobody else"}, gap("nobody else"), false},
	} {
		s := good()
		tt.asked.Text = asks
		put(s, tt.asked)
		if report := check(t, s, tt.found); (len(waiting(report)) == 1) != tt.waits {
			t.Errorf("%s: %+v", tt.name, report.Findings)
		}
	}

	// An open point costs its points, also if the review asked about its very words.
	s := good()
	s.Brief.Risks = []string{session.OpenPointMark + asks}
	s.Revisions = map[string]session.Revision{"x": {Asked: []session.Asked{{Text: asks, Place: placeBrief, Quote: asks}}}}
	if report := check(t, s); report.Score != 96 || len(waiting(report)) != 0 {
		t.Errorf("the question itself: score %d with %+v", report.Score, report.Findings)
	}
}

// The gate must have the score that the page shows.
func TestGateCountsWaitingFindings(t *testing.T) {
	s := good()
	put(s, session.Asked{Text: asks, Place: "R1", Quote: "nobody else"})
	hash := plan.Hash(*s.Plan)
	found := session.Review{Plan: hash, Findings: []session.ReviewFinding{{Category: Specification, Severity: Major, Place: "R1", Quote: "nobody else", Against: "all", Wrong: "w", Write: "x"}}}
	s.Reviews = map[string]session.Review{plan.HashSpec(s.Specs[hash]): found}
	strict := rubric(t)
	scoreOK := func() bool {
		checks := MandatoryChecks(s, &strict)
		return checks[slices.IndexFunc(checks, func(m Mandatory) bool { return m.Name == MustScore })].OK
	}
	strict.Threshold = 96
	if !scoreOK() {
		t.Error("the gate counts the gap beside its question")
	}
	strict.Threshold = 97
	if scoreOK() {
		t.Error("the question costs nothing")
	}
}

func TestSameQuestionCostsOnce(t *testing.T) {
	s := good()
	s.Questions = []session.Question{{ID: "q", Title: "Readers", Text: asks}}
	// The ticket has 85 points, just enough. The 5 points of an open question would make it weak.
	withTicket(s, func(k *plan.Ticket) { k.Open, k.Goal = []string{"who may  see the mails ?"}, "Mails" })
	if report := check(t, s); report.Score != 96 || len(report.Findings) != 1 || report.Findings[0].Category != Intent {
		t.Errorf("interview: score %d with %+v", report.Score, report.Findings)
	}
	s.Questions, s.Brief.Risks = nil, []string{session.OpenPointMark + asks}
	if report := check(t, s); report.Score != 96 || len(report.Findings) != 1 || report.Findings[0].Category != Scope {
		t.Errorf("open point: score %d with %+v", report.Score, report.Findings)
	}
	if got := s.Plan.Tickets[0].Open; len(got) != 1 {
		t.Errorf("the ticket of the caller changed: %q", got)
	}
}

func TestOtherFindingsCostAsBefore(t *testing.T) {
	s := good()
	put(s, session.Asked{Text: asks, Place: "R1", Quote: "nobody else"})
	withTicket(s, func(k *plan.Ticket) { k.Open = []string{"Which server?"} })
	other := gap("nobody else")
	other.Place, other.Category = "R1.1", Acceptance
	// The question, the question of the ticket, another quote and another place: 4 points each.
	report := check(t, s, gap("within 5 minutes"), other)
	if report.Score != 84 || len(report.Findings) != 4 || len(waiting(report)) != 0 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
	s.Revisions = nil
	if without := check(t, s, gap("within 5 minutes"), other); without.Score != report.Score {
		t.Errorf("score %d, and %d without a question of improving", report.Score, without.Score)
	}
}
