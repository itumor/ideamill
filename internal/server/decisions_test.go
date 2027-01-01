package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

const (
	askOpen      = "Who may open the page?"
	askOpenOther = "Is the page of the ticket only for the team?"
	onlyTeam     = "Only people of the team can open the page."
	whyTeam      = "The plants belong to the team."
	likesPages   = "The list has pages"
)

// card is the part "Your decisions" as the page gets it.
func card(t *testing.T, s *Server, id string) quickDecisions {
	t.Helper()
	got := answer[quickAnswer](t, call(s, "GET", "/api/sessions/"+id+"/quick", ""), http.StatusOK).Decisions
	if got == nil {
		t.Fatal("the card has no decisions")
	}
	return *got
}

func accept(t *testing.T, s *Server, id string, shown quickDecisions) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "POST", "/api/sessions/"+id+"/quick/decisions", text(t, shown.decisionsView))
}

// toDecide returns a session whose run is ready. Two tickets and the brief ask who may open the page, one ticket asks how the
// list is sorted, both have a recommendation, and a critical requirement rests on an assumption.
func toDecide(t *testing.T, s *Server) string {
	t.Helper()
	id, _ := complete(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Repo = ""
		v.Mode = modeAutonomous
		v.HandEdited = session.KeySet{}
		v.Brief.Assumptions = []string{likesPages}
		v.Brief.Risks = []string{session.OpenPointMark + askOpen, "Plants are slow"}
		p := withLists(*v.Plan)
		p.Tickets = slices.Clone(p.Tickets)
		p.Tickets[0].Open = []string{askSort, askOpen}
		p.Tickets[1].Open = []string{askOpenOther}
		setPlan(v, p)
		for _, text := range []string{askOpen, askOpenOther} {
			v.Recommendations[session.QuestionID(text)] = session.Recommendation{Text: text, Question: askOpen, Answer: onlyTeam, Reason: whyTeam, For: forPerson}
		}
		v.Recommendations[session.QuestionID(askSort)] = session.Recommendation{Text: askSort, Question: askSort, Answer: sortName, Reason: whyName, For: forSmall}
		v.JoinQuestions(nil, [][]string{{askOpen, askOpenOther}})
		v.SetQuickText(quickText)
	})
	change(t, s, id, func(v *session.Session) {
		n, err := strconv.Atoi(statementOf(t, *v, session.KindAssumption, likesPages).ID[1:])
		if err != nil {
			t.Fatal(err)
		}
		first := &v.Specs[planHash(v)].Requirements[0]
		first.From, first.Critical = append(slices.Clone(first.From), n), true
	})
	runIs(t, s, id, session.QuickReady)
	return id
}

// writesDecisions are the answers of the model for a run after the button: the tickets, the requirements, the design, the review.
func writesDecisions(t *testing.T, s *Server, id string) []string {
	t.Helper()
	p := *read(t, s, id).Plan
	first, second := writesInto(p, p.Tickets[0].Key, sortName, onlyTeam), writesInto(p, p.Tickets[1].Key, onlyTeam)
	p.Tickets = []plan.Ticket{first.Tickets[0], second.Tickets[0]}
	return []string{changesAnswer(t, first, second), wording(t, criteriaOf(p)...), designWithoutCode(t), flaws(t, 0)}
}

func TestDecisionsSameQuestionOnce(t *testing.T) {
	s := gatedServer(t, "")
	id := toDecide(t, s)
	got := card(t, s, id)
	if len(got.Questions) != 2 || len(got.Assumptions) != 1 || got.Lacking.Decisions != 3 {
		t.Fatalf("the card shows %+v", got)
	}
	// Who may open it comes first, although the ticket asks it last.
	first := got.Questions[0]
	if first.Question != askOpen || first.Answer != onlyTeam || first.Reason != whyTeam || !first.OnlyYou || got.Questions[1].OnlyYou || got.Questions[1].Answer != sortName {
		t.Errorf("the questions are %+v", got.Questions)
	}
	if got.Assumptions[0].Text != likesPages {
		t.Errorf("the assumptions are %+v", got.Assumptions)
	}

	// The same words in two tickets and in the brief need no group.
	change(t, s, id, func(v *session.Session) {
		p := withLists(*v.Plan)
		p.Tickets = slices.Clone(p.Tickets)
		p.Tickets[1].Open = []string{"who may open  the page"}
		setPlan(v, p)
	})
	if got := card(t, s, id); len(got.Questions) != 2 {
		t.Errorf("the questions are %+v", got.Questions)
	}
}

func TestDecisionsHaveNoNumbersAndKeys(t *testing.T) {
	s := gatedServer(t, "")
	id := toDecide(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{
			{ID: "q1", Title: "Mails", Text: "Does the ticket \"send\" follow R2 (S1)?", Recommended: "Take R2 out."},
			{ID: "q2", Title: "Cost", Text: "What may it cost?", Recommended: "It costs nothing."},
		}
	})
	got := card(t, s, id)
	if len(got.Questions) != 4 {
		t.Fatalf("the questions are %+v", got.Questions)
	}
	for _, one := range got.Questions {
		if strings.Contains(one.Question, "R2") || strings.Contains(one.Question, "S1") || strings.Contains(one.Question, `"send"`) {
			t.Errorf("the question is %q", one.Question)
		}
		if strings.Contains(one.Question, "Ticket send") && one.Answer != "" {
			t.Errorf("an answer with a number is recommended: %q", one.Answer)
		}
		if one.Question == "What may it cost?" && (one.Answer != "It costs nothing." || !one.OnlyYou) {
			t.Errorf("the question of the interview is %+v", one)
		}
	}
}

func TestDecisionsAcceptAll(t *testing.T) {
	hushLog(t)
	s := gatedServer(t, "")
	id := toDecide(t, s)
	before := read(t, s, id)
	model := scripted(s, writesDecisions(t, s, id)...)
	began := answer[session.Quick](t, accept(t, s, id, card(t, s, id)), http.StatusAccepted)
	if stepOf(t, began, "interview").Ended == nil || stepOf(t, began, "plan").Ended != nil {
		t.Errorf("the run begins as %+v", began.Steps)
	}
	run := ended(t, s, id)
	wantReady(t, run)
	if says := stepOf(t, run, "plan").Says; !strings.HasPrefix(says, "You settled 3 decisions.") {
		t.Errorf("the plan says %q", says)
	}
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left: %+v", left, run.Steps)
	}

	v := read(t, s, id)
	for _, answer := range []string{onlyTeam, sortName} {
		if settledBy(v, answer) != session.ByPerson {
			t.Errorf("%q is not of the person: %+v", answer, v.Settled)
		}
	}
	for _, ticket := range v.Plan.Tickets {
		if len(ticket.Open) != 0 || !slices.Contains(ticket.Acceptance, onlyTeam) {
			t.Errorf("the ticket is %+v", ticket)
		}
	}
	if !isDecision(v, likesPages) || len(v.Brief.Assumptions) != 0 || len(v.Brief.OpenPoints()) != 0 {
		t.Errorf("the brief is %+v", v.Brief)
	}
	if got := card(t, s, id); got.Lacking.Decisions != 0 {
		t.Errorf("still to decide: %+v", got)
	}
	// Nothing was asked again, and no issue changed.
	if len(v.Messages) != len(before.Messages)+1 || !reflect.DeepEqual(v.Issues, before.Issues) || v.Stage != session.StagePlanned {
		t.Errorf("messages %+v, stage %s", v.Messages, v.Stage)
	}
	if changed := latestChange(t, s, id); keysOf(changed.Changed) != "send store" || changed.Card == nil || changed.Text != quickText {
		t.Errorf("the chat keeps %+v", changed)
	}
}

// A press whose run breaks is not lost, and it is not written twice.
func TestDecisionsGoOnAfterBreak(t *testing.T) {
	hushLog(t)
	s := gatedServer(t, "")
	id := toDecide(t, s)
	answers := writesDecisions(t, s, id)
	scripted(s) // breaks at the first call
	answer[session.Quick](t, accept(t, s, id, card(t, s, id)), http.StatusAccepted)
	if run := ended(t, s, id); run.State != session.QuickFailed {
		t.Fatalf("the run ended as %+v", run)
	}
	if v := read(t, s, id); len(v.Settled) != 0 || isDecision(v, likesPages) {
		t.Errorf("a part was stored: %+v", v.Settled)
	}
	scripted(s, answers[:1]...) // now after the plan
	if run := goOn(t, s, id); run.State != session.QuickFailed {
		t.Fatalf("the run ended as %+v", run)
	}
	if v := read(t, s, id); settledBy(v, onlyTeam) != session.ByPerson || !isDecision(v, likesPages) {
		t.Errorf("not stored: %+v", v.Settled)
	}
	model := scripted(s, answers[1:]...)
	wantReady(t, goOn(t, s, id))
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left", left)
	}
}

func TestDecisionsAccessStaysOpenAfterSecondRun(t *testing.T) {
	hushLog(t)
	made := asking([]string{askOpen}, "send")
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers[2] = text(t, map[string]any{"tickets": made.Tickets})
	// The model calls it small, which does not count.
	answers = append(append(answers, advise(t, advice{1, "small", askOpen, onlyTeam, whyTeam})), afterPlan(t, designWithoutCode(t))...)
	s := fakeServer(t)
	s.cfg.SpecRounds = "0"
	scripted(s, answers...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	wantReady(t, ended(t, s, id))
	stillOpen := func(when string) {
		t.Helper()
		v := read(t, s, id)
		if !slices.Equal(ticketOf(t, *v.Plan, "send").Open, []string{askOpen}) || len(v.Settled) != 0 {
			t.Errorf("%s: open %q, settled %+v", when, ticketOf(t, *v.Plan, "send").Open, v.Settled)
		}
		got := card(t, s, id)
		if len(got.Questions) != 1 || !got.Questions[0].OnlyYou || got.Questions[0].Answer != onlyTeam {
			t.Errorf("%s: the card shows %+v", when, got.Questions)
		}
	}
	stillOpen("after the first run")

	// A message about something else. The model is not asked for the answer again.
	model := scripted(s, quickReady, changesAnswer(t), designWithoutCode(t), flaws(t, 0))
	wantReady(t, sendChat(t, s, id, "The mails are short"))
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left", left)
	}
	stillOpen("after the second run")

	// An entry of an older version that calls it small settles nothing either.
	change(t, s, id, func(v *session.Session) {
		r := v.Recommendations[session.QuestionID(askOpen)]
		r.For = forSmall
		v.Recommendations[session.QuestionID(askOpen)] = r
	})
	answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	stillOpen("after settling")
}

func TestDecisionsChangedPlanStoresNothing(t *testing.T) {
	hushLog(t)
	for name, edit := range map[string]func(*session.Session){
		"another plan": func(v *session.Session) {
			p := withLists(*v.Plan)
			p.Summary = "Plants get more water."
			setPlan(v, p)
		},
		"another recommendation": func(v *session.Session) {
			r := v.Recommendations[session.QuestionID(askSort)]
			r.Answer = "The list is sorted by age."
			v.Recommendations[session.QuestionID(askSort)] = r
		},
		"another question": func(v *session.Session) {
			v.Questions = []session.Question{{ID: "q1", Title: "Pay", Text: "Who pays?", Recommended: "The office pays."}}
		},
		"a run that is not ready": func(v *session.Session) {
			run, _ := v.LatestQuick()
			run.State = session.QuickFailed
			v.SetQuick(run)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := gatedServer(t, "")
			id := toDecide(t, s)
			model := scripted(s)
			shown := card(t, s, id)
			change(t, s, id, edit)
			before := read(t, s, id)
			wantError(t, accept(t, s, id, shown), http.StatusConflict)
			if s.quickOf(id) != nil {
				t.Error("a run was started")
			}
			if after := read(t, s, id); !reflect.DeepEqual(after, before) {
				t.Errorf("something was stored: %+v", after)
			}
			if calls, _ := model.used(); calls != 0 {
				t.Errorf("%d calls", calls)
			}
		})
	}
}

func TestReleaseRefusalCountsDecisions(t *testing.T) {
	s := gatedServer(t, "")
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	publishComplete(t, s, h, id, hash)
	refused := func(want string) {
		t.Helper()
		w := releaseThem(t, s, id, hash, "octo/shop", "send", "store")
		wantError(t, w, http.StatusConflict)
		if got := w.Header().Get(lackingHeader); got != want {
			t.Errorf("the numbers are %q, want %q", got, want)
		}
		if !strings.Contains(w.Body.String(), "Correct the specification first") || len(h.writes) != 0 {
			t.Errorf("answer %s, writes %q", w.Body, h.writes)
		}
	}
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{{ID: "q1", Title: "Holidays", Text: openQuestion}}
		v.Brief.Risks = []string{session.OpenPointMark + askOpen}
	})
	refused("decisions=2, points=0, others=0")
	change(t, s, id, func(v *session.Session) { v.Questions, v.Brief.Risks = nil, nil })
	assume(t, s, id, 11)
	refused("decisions=0, points=1, others=0")
	runIs(t, s, id, session.QuickReady)
	if got := card(t, s, id).Lacking; got != (lacking{Points: 1}) { // the card has the same numbers before the press
		t.Errorf("the card says %+v", got)
	}

	// Another refusal has no numbers.
	w := releaseThem(t, s, id, "another", "octo/shop", "send")
	if got := w.Header().Get(lackingHeader); w.Code != http.StatusConflict || got != "" {
		t.Errorf("status %d, numbers %q", w.Code, got)
	}
}

// Nobody can say yes to what the code refutes. The answer of the person takes its place.
func TestDecisionsRefutedAssumption(t *testing.T) {
	hushLog(t)
	s := gatedServer(t, "")
	id := toDecide(t, s)
	change(t, s, id, func(v *session.Session) {
		st := statementOf(t, *v, session.KindAssumption, likesPages)
		proof := []session.Proof{{File: "list.go", Line: 7, Says: "The list has one page"}}
		storeChecks(v, map[string]session.Check{st.ID: {State: session.CheckRefuted, Evidence: proof}})
	})
	got := card(t, s, id)
	if len(got.Assumptions) != 0 || len(got.Questions) != 3 {
		t.Fatalf("the card shows %+v", got)
	}
	i := slices.IndexFunc(got.Questions, func(one decision) bool { return strings.Contains(one.Question, likesPages) })
	if i < 0 || got.Questions[i].Answer != "" || strings.Contains(got.Questions[i].Question, "assumption S") {
		t.Errorf("the questions are %+v", got.Questions)
	}
	change(t, s, id, func(v *session.Session) { // without its question the gate names it all the same
		v.Brief.Risks = slices.DeleteFunc(v.Brief.Risks, func(risk string) bool { return strings.HasPrefix(risk, checkPoint) })
	})
	if got := card(t, s, id); len(got.Questions) != 3 {
		t.Errorf("the card shows %+v", got)
	}
}

// The answer in place of a refuted assumption is one decision, which changes when the person corrects the answer.
func TestDecisionsRefutedAssumptionBecomesOneDecision(t *testing.T) {
	hushLog(t)
	s := gatedServer(t, "")
	id := toDecide(t, s)
	const onePage = "The list shows all plants on one page."
	asked, old := "", ""
	change(t, s, id, func(v *session.Session) {
		old = statementOf(t, *v, session.KindAssumption, likesPages).ID
		proof := []session.Proof{{File: "list.go", Line: 7, Says: "The list has one page"}}
		storeChecks(v, map[string]session.Check{old: {State: session.CheckRefuted, Evidence: proof}})
		for _, risk := range v.Brief.Risks {
			if strings.HasPrefix(risk, checkPoint) {
				text := strings.TrimPrefix(risk, session.OpenPointMark)
				asked = session.QuestionID(text)
				v.Recommendations[asked] = session.Recommendation{Text: text, Question: "How many pages has the list?", Answer: onePage, Reason: "The code has one page.", For: forPerson}
			}
		}
	})
	if asked == "" {
		t.Fatal("nothing asks about the refuted assumption")
	}
	shown := card(t, s, id)
	if !slices.ContainsFunc(shown.Questions, func(one decision) bool { return one.ID == asked && one.Answer == onePage }) {
		t.Fatalf("the card shows %+v", shown.Questions)
	}
	p := *read(t, s, id).Plan
	first, second := writesInto(p, p.Tickets[0].Key, sortName, onlyTeam, onePage), writesInto(p, p.Tickets[1].Key, onlyTeam)
	scripted(s, changesAnswer(t, first, second)) // the run breaks after the plan, which is enough here
	answer[session.Quick](t, accept(t, s, id, shown), http.StatusAccepted)
	ended(t, s, id)

	about := func(v session.Session) []string {
		found := []string{}
		for _, d := range v.Brief.Decisions {
			if strings.Contains(d.What, "page.") && !strings.Contains(d.What, onlyTeam) {
				found = append(found, d.What)
			}
		}
		return found
	}
	v := read(t, s, id)
	if got := about(v); !slices.Equal(got, []string{onePage}) {
		t.Errorf("the decisions are %q", got)
	}
	if st := v.Statements[v.AnswerDecisions[asked].Statement]; st.Text != onePage || v.Quotes[onePage].Said != onePage {
		t.Errorf("the decision of the answer is %+v, quotes %+v", st, v.Quotes)
	}
	if len(v.Brief.Assumptions) != 0 || !v.Statements[old].Gone || len(v.Brief.OpenPoints()) != 0 {
		t.Errorf("the brief is %+v", v.Brief)
	}

	const tenPlants = "The list shows ten plants on each page."
	change(t, s, id, func(v *session.Session) {
		settled := v.Settled[asked]
		settled.Answer = tenPlants
		v.Settled[asked] = settled
		v.DecideAnswer(asked)
	})
	if got := about(read(t, s, id)); !slices.Equal(got, []string{tenPlants}) {
		t.Errorf("after the correction the decisions are %q", got)
	}
}

// Without a decision the same route only improves the specification.
func TestDecisionsImproveAgain(t *testing.T) {
	hushLog(t)
	s := gatedServer(t, "")
	id, _ := complete(t, s)
	change(t, s, id, func(v *session.Session) { v.Repo = "" })
	runIs(t, s, id, session.QuickReady)
	before := read(t, s, id)
	scripted(s, designWithoutCode(t), flaws(t, 0))
	answer[session.Quick](t, accept(t, s, id, card(t, s, id)), http.StatusAccepted)
	wantReady(t, ended(t, s, id))
	v := read(t, s, id)
	if planHash(&v) != planHash(&before) || len(v.Messages) != len(before.Messages) || len(v.Settled) != 0 {
		t.Errorf("the plan or the brief changed: %+v", v.Messages)
	}
	if _, ok := v.PresentReview(); !ok || lastQuickText(&v) != improveText {
		t.Errorf("no review, or the chat shows %q", lastQuickText(&v))
	}
}

// What only the brief leaves open gets a recommendation in a run too, so that the button can settle it.
func TestDecisionsRecommendOpenPointsOfTheBrief(t *testing.T) {
	hushLog(t)
	s := gatedServer(t, "")
	id, _ := complete(t, s)
	const legal, yes, why = "Is it legal?", "The page shows only plants that anybody may grow.", "Then no law is touched."
	change(t, s, id, func(v *session.Session) {
		v.Repo = ""
		v.Brief.Risks = []string{session.OpenPointMark + legal}
	})
	runIs(t, s, id, session.QuickReady)
	shown := card(t, s, id)
	if len(shown.Questions) != 1 || shown.Questions[0].Answer != "" {
		t.Fatalf("the card shows %+v", shown.Questions)
	}
	model := scripted(s, advise(t, advice{1, "small", legal, yes, why}), designWithoutCode(t), flaws(t, 0))
	answer[session.Quick](t, accept(t, s, id, shown), http.StatusAccepted)
	wantReady(t, ended(t, s, id))
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left", left)
	}
	got := card(t, s, id).Questions
	if len(got) != 1 || got[0].Answer != yes || got[0].Reason != why || !got[0].OnlyYou {
		t.Errorf("the card shows %+v", got)
	}
	if v := read(t, s, id); len(v.Settled) != 0 || len(v.Brief.OpenPoints()) != 1 {
		t.Errorf("Ideamill settled it by itself: %+v", v.Settled)
	}
}

// Whenever the gate names an open question or an assumption, the card has it, and the other way round.
func TestDecisionsAgreeWithTheGate(t *testing.T) {
	s := gatedServer(t, "")
	id := toDecide(t, s)
	check := func(when string) {
		t.Helper()
		v := read(t, s, id)
		named := 0
		for _, one := range quality.MandatoryChecks(&v, s.rubric) {
			if one.Name == quality.MustOpen || one.Name == quality.MustAssumptions {
				named += len(one.Reasons)
			}
		}
		if got := card(t, s, id).Lacking.Decisions; got != named {
			t.Errorf("%s: the card has %d, the gate %d", when, got, named)
		}
	}
	check("at first")
	for i, edit := range []func(*session.Session){
		func(v *session.Session) { v.Questions = []session.Question{{ID: "q", Title: "T", Text: openQuestion}} },
		func(v *session.Session) { v.Brief.Risks = append(v.Brief.Risks, session.OpenPointMark+"Is it legal?") },
		func(v *session.Session) { v.SameQuestions = nil },
	} {
		change(t, s, id, edit)
		check(fmt.Sprintf("after change %d", i+1))
	}
}
