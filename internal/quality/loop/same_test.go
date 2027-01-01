package loop

import (
	"testing"

	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

func TestSameQuestion(t *testing.T) {
	const reports = "the reports of a user"
	for _, c := range []struct {
		old, now, quote string // the quote of old is always reports
		want            bool
	}{
		{"Who may read the reports of a user?", "Who may delete the reports of a user?", reports, false},
		{"Who may read the reports of a user?", "Who may delete the reports of a user?", "something else", false},
		{"Who may read the reports?", "Who may read and delete the reports?", reports, false},
		{"Who may read the reports?", "Who may read the invoices of a user?", "something else", false},
		{"Who may read the reports of a user?", "Who may read the invoices of a user?", reports, false},
		{"Who may read the reports?", "How long are the reports kept?", reports, false},
		{"Who may read the reports?", "How often are the reports read?", reports, false},

		{"Who may read the reports of a user?", "Which people can look at the reports of a user?", "something else", true},
		{"Who may read the reports?", "Who has access to the reports of a user?", "something else", true},
		{"Who may delete reports?", "Who is allowed to remove a report?", "something else", true},
		{"Who may read the reports?", "Should the reports be visible only to the owner?", reports, true},
		{"Who may read the reports?", "Is a statement private?", reports, true},
		{"Who may read the reports?", "Is a statement private?", "something else", false},
	} {
		asked := session.Asked{Text: c.old, Place: "R1", Quote: reports}
		if got := sameQuestion(asked, session.Asked{Text: c.now, Place: "R1", Quote: c.quote}); got != c.want {
			t.Errorf("%q and %q: %v, want %v", c.old, c.now, got, c.want)
		}
	}
}

// Who may read and who may delete are two decisions, also if the quotes overlap.
func TestLoopAsksSecondAccessDecision(t *testing.T) {
	findings := []session.ReviewFinding{}
	for i, text := range []string{"Who may read the reports of a user?", "Who may delete the reports of a user?"} {
		findings = append(findings, session.ReviewFinding{
			Category: quality.Specification, Severity: quality.Major, Place: "R1", Quote: []string{"nobody else may see them", "nobody else may see"}[i],
			Wrong: "Nothing says who may do it.", Write: "Only the owner.", Asks: text,
		})
	}
	got, _ := run(t, good(), 3, map[string]any{"findings": findings})
	if len(got.Questions) != 2 || got.Revision.Stop != session.StopQuestions {
		t.Errorf("stopped by %q with the questions %+v", got.Revision.Stop, got.Questions)
	}
}

// The reasons of the mandatory checks have no quote, so only what they say tells them apart.
func TestQuestionsWithoutQuote(t *testing.T) {
	const ticket = "send-mail"
	kept := session.Asked{Text: "Should logs be kept?", Place: ticket, About: "Nothing says what happens to logs."}
	export := session.Asked{Text: "Who may export the data?", Place: ticket, About: "Nothing says who exports."}
	r := &runner{sess: good()}
	r.sess.Mode = "guided"
	for _, one := range []session.Asked{kept, export} {
		if _, ok := r.wasAsked(session.Asked{Place: ticket, About: one.About}); ok {
			t.Errorf("the finding %q is hidden before its question", one.About)
		}
		r.ask(session.Question{Title: "Open", Text: one.Text, Recommended: "No."}, one.Place, one.Quote, one.About)
		if got, ok := r.wasAsked(session.Asked{Place: ticket, About: one.About}); !ok || got.Text != one.Text {
			t.Errorf("the finding %q belongs to %+v", one.About, got)
		}
	}
	if len(r.questions) != 2 {
		t.Errorf("questions %+v", r.questions)
	}
	// Other words for the same finding are no new question.
	r.ask(session.Question{Title: "Open", Text: "Is a history needed?", Recommended: "No."}, ticket, "", kept.About)
	if len(r.questions) != 2 {
		t.Errorf("asked again: %+v", r.questions)
	}
}
