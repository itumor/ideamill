package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

const (
	askNumber  = "What does the page show for a wrong number of plants?"
	showNumber = "For a number above 99 the page shows: Enter a number from 1 to 99."
	whyNumber  = "It says at once what is allowed."

	askSort  = "How is the list sorted?"
	sortName = "The list is sorted by name."
	whyName  = "People look for a plant by its name."
)

func settleIt(t *testing.T, s *Server, id string, answers ...questionEntry) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "POST", "/api/sessions/"+id+"/settle", text(t, map[string]any{"answers": answers}))
}

// settleAnswer is what the route answers.
type settleAnswer struct {
	Session session.Session `json:"session"`
	settledReport
}

// advice is the recommendation of the model for one question.
type advice struct {
	Number   int    `json:"number"`
	For      string `json:"for,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Reason   string `json:"reason"`
}

func advise(t *testing.T, list ...advice) string {
	t.Helper()
	return text(t, map[string]any{"answers": list})
}

func adviseNumber(who string) advice { return advice{1, who, askNumber, showNumber, whyNumber} }

// asking returns goodPlan with these open questions in the tickets with these keys.
func asking(questions []string, keys ...string) plan.Plan {
	p := goodPlan()
	for i := range p.Tickets {
		if slices.Contains(keys, p.Tickets[i].Key) {
			p.Tickets[i].Open = append([]string{}, questions...)
		}
	}
	return p
}

// undecided returns a session with the plan, which no person edited, in that mode.
func undecided(t *testing.T, s *Server, mode string, p plan.Plan) string {
	t.Helper()
	id := scoped(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Mode = mode
		setPlan(v, p)
	})
	return id
}

// writesInto is the change of the ticket that takes out every open question and adds these criteria.
func writesInto(p plan.Plan, key string, criteria ...string) plan.Change {
	for _, ticket := range p.Tickets {
		if ticket.Key == key {
			ticket.Open = []string{}
			ticket.Acceptance = append(slices.Clone(ticket.Acceptance), criteria...)
			return plan.Change{Kind: plan.ChangeTicket, Key: key, Tickets: []plan.Ticket{ticket}, Drops: []string{}}
		}
	}
	panic("no ticket " + key)
}

// wantAnswered wants the ticket to have no open question, and the answer among its criteria.
func wantAnswered(t *testing.T, v session.Session, key, answer string) {
	t.Helper()
	for _, ticket := range v.Plan.Tickets {
		if ticket.Key == key && (len(ticket.Open) != 0 || !slices.Contains(ticket.Acceptance, answer)) {
			t.Errorf("the ticket is %+v", ticket)
		}
	}
}

func hasAssumption(v session.Session, answer, reason string) bool {
	return slices.ContainsFunc(v.Brief.Assumptions, func(a string) bool { return strings.Contains(a, answer) && strings.Contains(a, reason) })
}

func settledBy(v session.Session, answer string) string {
	for _, one := range v.Settled {
		if one.Answer == answer {
			return one.By
		}
	}
	return ""
}

func TestSettleAutonomousSmall(t *testing.T) {
	p := asking([]string{askNumber}, "send")
	s := fakeServer(t, advise(t, adviseNumber("small")), changesAnswer(t, writesInto(p, "send", showNumber)))
	id := undecided(t, s, modeAutonomous, p)
	got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if got.Settled != 1 || len(got.Questions) != 0 || got.Failed != "" {
		t.Errorf("the answer is %+v", got.settledReport)
	}
	v := read(t, s, id)
	wantAnswered(t, v, "send", showNumber)
	if !hasAssumption(v, showNumber, whyNumber) || settledBy(v, showNumber) != session.ByIdeamill {
		t.Errorf("assumptions %q, settled %+v", v.Brief.Assumptions, v.Settled)
	}
	// Nothing is open now, so no model is asked: there is no answer left.
	if again := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK); again.Settled != 0 || len(again.Questions) != 0 {
		t.Errorf("settled again: %+v", again.settledReport)
	}
}

func TestSettleLeavesPersonQuestions(t *testing.T) {
	const point = "Should the list start with the newest plant?"
	for _, c := range []struct {
		name, question string
		model          advice
		edit           func(*session.Session)
	}{
		{"the model says so", askNumber, adviseNumber("person"), nil},
		{"the model does not say", askNumber, adviseNumber(""), nil},
		{"access", "Who may see the list?", advice{1, "small", "Who can see the list?", "The list is visible to the team.", "It is their list."}, nil},
		{"the interview wrote it", point, advice{1, "small", point, sortName, whyName}, func(v *session.Session) {
			v.Brief.Risks = []string{session.OpenPointMark + point}
			v.Messages = []session.Message{{Role: "person", Text: quickText}}
			v.NumberStatements(0, nil)
			// Improving notes as asked what the interview had left open before.
			v.Revisions = map[string]session.Revision{"x": {Asked: []session.Asked{{Text: point, Place: "Brief"}}}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := asking([]string{c.question}, "send")
			s := fakeServer(t, advise(t, c.model))
			id := undecided(t, s, modeAutonomous, p)
			if c.edit != nil {
				change(t, s, id, c.edit)
			}
			got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
			if got.Settled != 0 || len(got.Questions) != 1 || got.Questions[0].For != forPerson || got.Questions[0].Answer != c.model.Answer {
				t.Errorf("the answer is %+v", got.settledReport)
			}
			v := read(t, s, id)
			if text(t, v.Plan) != text(t, p) || len(v.Settled) != 0 || len(v.Brief.Assumptions) != 0 {
				t.Errorf("plan %+v, settled %+v, assumptions %q", v.Plan, v.Settled, v.Brief.Assumptions)
			}
			if c.edit != nil && len(v.Brief.OpenPoints()) != 1 {
				t.Errorf("open points %q", v.Brief.OpenPoints())
			}
		})
	}
}

func TestSettleGuidedWaitsForPerson(t *testing.T) {
	for _, mode := range []string{"guided", "assisted"} {
		p := asking([]string{askNumber, askSort}, "send")
		s := fakeServer(t,
			advise(t, adviseNumber("small"), advice{2, "person", askSort, sortName, whyName}),
			changesAnswer(t, writesInto(p, "send", showNumber, sortName)))
		id := undecided(t, s, mode, p)
		list := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
		if v := read(t, s, id); list.Settled != 0 || len(list.Questions) != 2 || text(t, v.Plan) != text(t, p) || len(v.Settled) != 0 {
			t.Fatalf("%s: the answer is %+v, settled %+v", mode, list.settledReport, v.Settled)
		}

		// The list as it came takes all recommendations.
		got := answer[settleAnswer](t, settleIt(t, s, id, list.Questions...), http.StatusOK)
		if got.Settled != 2 || len(got.Questions) != 0 {
			t.Errorf("%s: the answer is %+v", mode, got.settledReport)
		}
		v := read(t, s, id)
		wantAnswered(t, v, "send", showNumber)
		wantAnswered(t, v, "send", sortName)
		if settledBy(v, showNumber) != session.ByPerson || settledBy(v, sortName) != session.ByPerson || len(v.Brief.Assumptions) != 0 {
			t.Errorf("%s: settled %+v, assumptions %q", mode, v.Settled, v.Brief.Assumptions)
		}
	}
}

func TestSettleSameQuestionOnce(t *testing.T) {
	p := asking([]string{askNumber}, "send", "store")
	p.Tickets[1].Open = []string{" what does the page show for a wrong number of plants"}
	s := fakeServer(t, advise(t, adviseNumber("small")), changesAnswer(t, writesInto(p, "send", showNumber), writesInto(p, "store", showNumber)))
	id := undecided(t, s, "guided", p)
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{{ID: "improve-1", Title: "Numbers", Text: askNumber, Recommended: showNumber}}
		v.Brief.Risks = []string{session.OpenPointMark + askNumber, "Plants are slow"}
		v.Revisions = map[string]session.Revision{"x": {Asked: []session.Asked{{Text: askNumber, Place: "send"}}}}
	})
	list := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if len(list.Questions) != 1 || !slices.Equal(list.Questions[0].Tickets, []string{"send", "store"}) {
		t.Fatalf("the answer is %+v", list.settledReport)
	}
	answer[settleAnswer](t, settleIt(t, s, id, list.Questions...), http.StatusOK)
	v := read(t, s, id)
	wantAnswered(t, v, "send", showNumber)
	wantAnswered(t, v, "store", showNumber)
	if len(v.Questions) != 0 || len(v.Settled) != 1 || !slices.Equal(v.Brief.Risks, []string{"Plants are slow"}) {
		t.Errorf("questions %+v, settled %+v, risks %q", v.Questions, v.Settled, v.Brief.Risks)
	}
}

func TestSettleTooLargeChangesNothing(t *testing.T) {
	hushLog(t)
	p := asking([]string{askNumber}, "send")
	for len(p.Tickets[0].Acceptance) < readiness.MaxAcceptance {
		p.Tickets[0].Acceptance = append(p.Tickets[0].Acceptance, "The list shows plant "+strings.Repeat("I", len(p.Tickets[0].Acceptance)))
	}
	tooLarge := changesAnswer(t, writesInto(p, "send", showNumber))
	s := fakeServer(t, advise(t, adviseNumber("small")), tooLarge, tooLarge, tooLarge, tooLarge)
	id := undecided(t, s, modeAutonomous, p)
	before := read(t, s, id)
	unchanged := func() {
		t.Helper()
		v := read(t, s, id)
		if text(t, v.Plan) != text(t, before.Plan) || text(t, v.Brief) != text(t, before.Brief) || len(v.Settled) != 0 {
			t.Errorf("plan %+v, brief %+v, settled %+v", v.Plan, v.Brief, v.Settled)
		}
	}
	got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if got.Settled != 0 || len(got.Questions) != 1 || got.Failed == "" {
		t.Fatalf("the answer is %+v", got.settledReport)
	}
	unchanged()
	wantError(t, settleIt(t, s, id, got.Questions...), http.StatusUnprocessableEntity) // the person gets the same
	unchanged()
}

func TestSettleRefusals(t *testing.T) {
	p := asking([]string{askNumber}, "send")
	s := fakeServer(t)
	wantError(t, settleIt(t, s, unknownID), http.StatusNotFound)
	wantError(t, settleIt(t, s, scoped(t, s)), http.StatusNotFound) // no plan
	id := undecided(t, s, "guided", p)
	wantError(t, settleIt(t, s, id, questionEntry{ID: "x", Answer: showNumber}), http.StatusConflict)
	s.provider = nil
	wantError(t, settleIt(t, s, id), http.StatusServiceUnavailable)
	if !s.startRound(id) {
		t.Fatal("the session is not free")
	}
	wantError(t, settleIt(t, s, id), http.StatusConflict)
}

// A question of the plan is settled with the plan, and one of improving at the end, when the specification exists already.
func TestQuickSettlesSmallQuestions(t *testing.T) {
	hushLog(t)
	made := asking([]string{askNumber}, "send")
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers[2] = text(t, map[string]any{"tickets": made.Tickets})
	first := writesInto(made, "send", showNumber)
	settled := goodPlan()
	settled.Tickets[0] = first.Tickets[0]
	flaw := session.ReviewFinding{
		Category: quality.Scope, Severity: quality.Major, Place: "R1", Quote: "The page SHALL do it.",
		Wrong: "Nothing says how the list is sorted.", Write: sortName, Asks: askSort,
	}
	answers = append(answers,
		advise(t, adviseNumber("small")), changesAnswer(t, first),
		assumedAll(`{"id": "S5", "technical": false, "state": "unknown", "evidence": [], "tickets": []}`),
		wording(t, criteriaOf(settled)...), designWithoutCode(t), foundAll(t, flaw),
		// Improving: what else it finds stays as it is.
		`{"requirements": []}`,
		advise(t, advice{1, "small", askSort, sortName, whyName}), changesAnswer(t, writesInto(settled, "send", sortName)),
		wording(t, plan.Criterion{Ticket: "send", Text: sortName}), flaws(t, 0),
	)
	s := fakeServer(t)
	model := scripted(s, answers...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	run := ended(t, s, id)
	wantReady(t, run)
	if calls, left := model.used(); left != 0 || calls != len(answers) {
		t.Errorf("%d calls, %d answers left: %+v", calls, left, run.Steps)
	}

	v := read(t, s, id)
	wantAnswered(t, v, "send", showNumber)
	wantAnswered(t, v, "send", sortName)
	if !hasAssumption(v, showNumber, whyNumber) || !hasAssumption(v, sortName, whyName) {
		t.Errorf("assumptions %q", v.Brief.Assumptions)
	}
	for _, reason := range quality.Ready(&v, s.rubric) {
		if strings.Contains(reason.Text, "open question") || strings.Contains(reason.Text, "open point") {
			t.Errorf("still open: %+v", reason)
		}
	}
	// The specification has the second answer in words of its own, and the review is for the present text.
	if spec := v.Specs[planHash(&v)]; plainScenarios(spec) != 0 || len(plan.CheckSpec(*v.Plan, spec)) != 0 {
		t.Errorf("the specification is %+v", spec)
	}
	if _, ok := v.PresentReview(); !ok {
		t.Error("the specification was not reviewed again")
	}
}

// What is for the person stays open to the end, and the model is asked about it only once.
func TestQuickLeavesPersonQuestions(t *testing.T) {
	hushLog(t)
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers[2] = text(t, map[string]any{"tickets": asking([]string{askNumber}, "send").Tickets})
	answers = append(append(answers, advise(t, adviseNumber("person"))), afterPlan(t, designWithoutCode(t))...)
	s := fakeServer(t)
	s.cfg.SpecRounds = "0"
	model := scripted(s, answers...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	run := ended(t, s, id)
	wantReady(t, run)
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left", left)
	}
	if says := stepOf(t, run, "plan").Says; !strings.Contains(says, "You have to answer 1 question.") {
		t.Errorf("the plan says %q", says)
	}
	if v := read(t, s, id); !slices.Equal(v.Plan.Tickets[0].Open, []string{askNumber}) {
		t.Errorf("open %q", v.Plan.Tickets[0].Open)
	}
}
