package server

import (
	"net/http"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const ownNumber = "For a number above 99 the page keeps the number and shows it in red."

// settledAlone returns a session in which Ideamill settled the question about the number. More answers of the model follow.
func settledAlone(t *testing.T, more ...string) (*Server, string, string) {
	t.Helper()
	p := asking([]string{askNumber}, "send")
	s := fakeServer(t, append([]string{advise(t, adviseNumber("small")), changesAnswer(t, writesInto(p, "send", showNumber))}, more...)...)
	id := undecided(t, s, modeAutonomous, p)
	answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	for question := range read(t, s, id).Settled {
		return s, id, question
	}
	t.Fatal("nothing was settled")
	return nil, "", ""
}

func TestSettleCorrectsAnAnswerOfIdeamill(t *testing.T) {
	s, id, question := settledAlone(t, changesAnswer(t, writesInto(goodPlan(), "send", ownNumber)))
	got := answer[settleAnswer](t, settleIt(t, s, id, questionEntry{ID: question, Answer: ownNumber}), http.StatusOK)
	if got.Settled != 1 || len(got.Questions) != 0 {
		t.Errorf("the answer is %+v", got.settledReport)
	}
	v := read(t, s, id)
	wantAnswered(t, v, "send", ownNumber)
	if slices.ContainsFunc(v.Plan.Tickets, func(x plan.Ticket) bool { return slices.Contains(x.Acceptance, showNumber) }) {
		t.Errorf("the old answer is still in %+v", v.Plan.Tickets)
	}
	if one := v.Settled[question]; len(v.Settled) != 1 || one.Answer != ownNumber || one.By != session.ByPerson || one.Question != askNumber {
		t.Errorf("settled %+v", v.Settled)
	}
	if hasAssumption(v, showNumber, whyNumber) {
		t.Errorf("assumptions %q", v.Brief.Assumptions)
	}
	// Now it is the answer of the person, and the question is not open.
	wantError(t, settleIt(t, s, id, questionEntry{ID: question, Answer: showNumber}), http.StatusConflict)
}

func TestSettleCorrectsAllOrNothing(t *testing.T) {
	hushLog(t)
	kept := changesAnswer(t, writesInto(goodPlan(), "send", showNumber, ownNumber)) // the old answer stays
	s, id, question := settledAlone(t, kept, kept)
	before := read(t, s, id)
	own := questionEntry{ID: question, Answer: ownNumber}
	wantError(t, settleIt(t, s, id, own, questionEntry{ID: "x", Answer: ownNumber}), http.StatusConflict)
	wantError(t, settleIt(t, s, id, questionEntry{ID: question, Answer: showNumber}), http.StatusBadRequest) // the same again
	wantError(t, settleIt(t, s, id, own), http.StatusUnprocessableEntity)
	v := read(t, s, id)
	if text(t, v.Plan) != text(t, before.Plan) || text(t, v.Brief) != text(t, before.Brief) || text(t, v.Settled) != text(t, before.Settled) {
		t.Errorf("plan %+v, brief %+v, settled %+v", v.Plan, v.Brief, v.Settled)
	}
}
