package quality

import (
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestSameQuestionsCostOnce(t *testing.T) {
	const other, third = "Is everybody allowed to see the mails?", "Are the mails visible to guests?"
	question := func(text string) session.Question { return session.Question{ID: "q", Title: "Readers", Text: text} }
	for name, edit := range map[string]func(*session.Session){
		"two in the interview": func(s *session.Session) { s.Questions = []session.Question{question(asks), question(other)} },
		"two open points": func(s *session.Session) {
			s.Brief.Risks = []string{session.OpenPointMark + other, session.OpenPointMark + asks}
		},
		"two in a ticket": func(s *session.Session) {
			withTicket(s, func(k *plan.Ticket) { k.Open = []string{other, asks} })
		},
		"one in each place": func(s *session.Session) {
			s.Questions = []session.Question{question(other)}
			s.Brief.Risks = []string{session.OpenPointMark + third}
			// The ticket has 85 points, just enough. The 5 points of an open question would make it weak.
			withTicket(s, func(k *plan.Ticket) { k.Open, k.Goal = []string{asks}, "Mails" })
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := good()
			edit(s)
			apart, reasons := check(t, s).Score, openReasons(t, s)
			s.SameQuestions = map[string][]string{session.QuestionID(asks): {asks, other, third}}
			if report := check(t, s); report.Score != 96 || len(report.Findings) != 1 || apart >= 96 {
				t.Errorf("score %d, and %d without the group: %+v", report.Score, apart, report.Findings)
			}
			if got := openReasons(t, s); got != 1 || reasons < 2 {
				t.Errorf("%d reasons, and %d without the group", got, reasons)
			}
		})
	}
}

func openReasons(t *testing.T, s *session.Session) int {
	t.Helper()
	r := rubric(t)
	for _, one := range MandatoryChecks(s, &r) {
		if one.Name == MustOpen {
			return len(one.Reasons)
		}
	}
	t.Fatal("the check is missing")
	return 0
}
