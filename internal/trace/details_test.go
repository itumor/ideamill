package trace

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const plainText = "The mail SHALL show signs of HTML as plain text"

// careful returns the trace of the example with the critical requirement R4, which has no source. edit changes its entry.
func careful(edit func(sess *session.Session, entry *session.Detail)) Trace {
	return traced(func(sess *session.Session, r []plan.Requirement) []plan.Requirement {
		sess.Plan.Tickets[0].Acceptance = append(sess.Plan.Tickets[0].Acceptance, "Signs are plain")
		entry := session.Detail{Text: plainText, Statement: "S2", Reason: "A name could break the mail."}
		if edit != nil {
			edit(sess, &entry)
		}
		sess.Details = map[string]session.Detail{"R4": entry}
		return append(r, plan.Requirement{ID: "R4", Text: plainText, Critical: true, Scenarios: []plan.Scenario{
			{ID: "R4.1", Of: []plan.Criterion{{Ticket: "mail", Text: "Signs are plain"}}, Test: "test of R4.1"},
		}})
	})
}

func TestDetailIsNoGap(t *testing.T) {
	got := careful(nil)
	wantGaps(t, got)
	if got.Needed != 4 || got.Covered != 4 {
		t.Errorf("%d of %d are covered, want 4 of 4", got.Covered, got.Needed)
	}
	if !slices.ContainsFunc(got.Links, func(l Link) bool { return l.Requirement == "R4" && l.Statement == "" }) {
		t.Error("the detail is shown as if the statement asked for it")
	}
}

func TestDetailWithoutReasonIsAGap(t *testing.T) {
	for _, reason := range []string{"", " \n"} {
		wantGaps(t, careful(func(_ *session.Session, entry *session.Detail) { entry.Reason = reason }), "without_source: R4 !")
	}
}

func TestDetailOfGoneStatementIsAGap(t *testing.T) {
	for _, statement := range []string{"S8", "S99", ""} { // S8 is gone
		wantGaps(t, careful(func(_ *session.Session, entry *session.Detail) { entry.Statement = statement }), "without_source: R4 !")
	}
	// S7 is there and nobody confirmed it.
	wantGaps(t, careful(func(_ *session.Session, entry *session.Detail) { entry.Statement = "S7" }), "without_source: R4 !")
}

func TestDetailOfOldTextIsAGap(t *testing.T) {
	wantGaps(t, careful(func(_ *session.Session, entry *session.Detail) { entry.Text = "The mail SHALL be short" }), "without_source: R4 !")
}

func TestRefusedDetailIsAGap(t *testing.T) {
	wantGaps(t, careful(func(_ *session.Session, entry *session.Detail) { entry.Refused = true }), "without_source: R4 !")
}
