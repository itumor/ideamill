package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
)

// keepPrompts keeps what the model is asked from here on.
func keepPrompts(s *Server) *listening {
	p := &listening{Provider: s.provider}
	s.provider = p
	return p
}

// confirmedDecision returns the confirmed decision among the statements with these words.
func confirmedDecision(t *testing.T, v session.Session, words string) session.Statement {
	t.Helper()
	for _, st := range v.LiveStatements() {
		if st.Kind == session.KindDecision && st.Confirmed && strings.Contains(st.Text, words) {
			return st
		}
	}
	t.Fatalf("no decision has the words %q: %+v", words, v.Statements)
	return session.Statement{}
}

// answeredByPerson returns a session in which the person answered the question about the number in the page. More answers of
// the model follow.
func answeredByPerson(t *testing.T, more ...string) (*Server, string) {
	t.Helper()
	p := asking([]string{askNumber}, "send")
	s := fakeServer(t, append([]string{changesAnswer(t, writesInto(p, "send", showNumber))}, more...)...)
	id := undecided(t, s, "guided", p)
	entry := questionEntry{ID: session.QuestionID(askNumber), Question: askNumber, Answer: showNumber}
	if got := answer[settleAnswer](t, settleIt(t, s, id, entry), http.StatusOK); got.Settled != 1 {
		t.Fatalf("the answer is %+v", got.settledReport)
	}
	return s, id
}

func TestAnswerOfPersonBecomesDecision(t *testing.T) {
	s, id := answeredByPerson(t)
	v := read(t, s, id)
	st := confirmedDecision(t, v, showNumber)
	if v.AnswerDecisions[session.QuestionID(askNumber)].Statement != st.ID || v.Quotes[st.Text].Said != showNumber {
		t.Errorf("entries %+v, quotes %+v", v.AnswerDecisions, v.Quotes)
	}
	if len(v.Brief.Assumptions) != 0 {
		t.Errorf("assumptions %q", v.Brief.Assumptions)
	}
}

func TestRequirementNamesAnswer(t *testing.T) {
	p := goodPlan()
	p.Tickets[0].Acceptance = append(p.Tickets[0].Acceptance, showNumber)
	const number = 2 // S1 is the scope
	list := []plan.Requirement{}
	for _, c := range criteriaOf(p) {
		r := plan.Requirement{
			Name: c.Ticket + " " + c.Text, Kind: "functional", Text: "The page SHALL do it.",
			Scenarios: []plan.Scenario{{Name: "It works", When: []string{"somebody looks"}, Then: []string{"it is there"}, Of: []plan.Criterion{c}}},
		}
		if c.Text == showNumber {
			r.From = []int{number}
		}
		list = append(list, r)
	}
	s, id := answeredByPerson(t, text(t, map[string]any{"requirements": list}))
	v := read(t, s, id)
	if st := confirmedDecision(t, v, showNumber); st.ID != "S2" {
		t.Fatalf("the decision is %+v", st)
	}
	model := keepPrompts(s)
	got := answer[writtenSpec](t, writeIt(s, id, planHash(&v)), http.StatusOK)
	if got.Failed != "" || len(model.prompts) != 1 {
		t.Fatalf("failed %q, asked %d times", got.Failed, len(model.prompts))
	}
	var asked struct {
		Statements []struct {
			Number    int
			Text      string
			Confirmed bool
		}
	}
	if err := json.NewDecoder(strings.NewReader(model.prompts[0])).Decode(&asked); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(asked.Statements, func(st struct {
		Number    int
		Text      string
		Confirmed bool
	}) bool {
		return st.Number == number && st.Text == showNumber && st.Confirmed
	}) {
		t.Errorf("the model got the statements %+v", asked.Statements)
	}

	named := ""
	for _, r := range got.Spec.Requirements {
		if slices.Equal(r.From, []int{number}) {
			named = r.ID
		}
	}
	gaps := answer[traceReport](t, call(s, "GET", "/api/sessions/"+id+"/trace", ""), http.StatusOK).Gaps
	without := []string{}
	for _, gap := range gaps {
		if gap.Kind == trace.WithoutSource {
			without = append(without, gap.Numbers...)
		}
	}
	if named == "" || slices.Contains(without, named) || len(without) == 0 { // the others name nothing
		t.Errorf("%q names the answer, and these have no source: %q", named, without)
	}

	// The requirements were written with the answer, so the next run asks nobody.
	s.provider = nobody{t}
	if again := answer[writtenSpec](t, writeIt(s, id, got.Hash), http.StatusOK); again.SpecHash != got.SpecHash {
		t.Error("the second run changed the specification")
	}
}

// As long as the model fails, the answer waits for the next run.
func TestFailedRunKeepsAnswerNew(t *testing.T) {
	hushLog(t)
	s, id := answeredByPerson(t) // the model has no answer left
	v := read(t, s, id)
	if got := answer[writtenSpec](t, writeIt(s, id, planHash(&v)), http.StatusOK); got.Failed == "" {
		t.Fatal("the failure is hidden")
	}
	if v = read(t, s, id); len(v.NewAnswers()) != 1 {
		t.Errorf("entries %+v", v.AnswerDecisions)
	}
}

func TestAnswerOfIdeamillIsNoDecision(t *testing.T) {
	s, id, _ := settledAlone(t)
	v := read(t, s, id)
	if settledBy(v, showNumber) != session.ByIdeamill || !hasAssumption(v, showNumber, whyNumber) {
		t.Fatalf("settled %+v, assumptions %q", v.Settled, v.Brief.Assumptions)
	}
	if len(v.Brief.Decisions) != 0 || len(v.AnswerDecisions) != 0 ||
		slices.ContainsFunc(v.LiveStatements(), func(st session.Statement) bool { return st.Kind == session.KindDecision }) {
		t.Errorf("decisions %+v, entries %+v", v.Brief.Decisions, v.AnswerDecisions)
	}
}

func TestReviewAndImproveGetAnswers(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 2), betterText(t, s, id, better), flaws(t, 0)}
	})
	s.cfg.SpecRounds = "1"
	change(t, s, id, func(v *session.Session) {
		v.Settled["a"] = session.Settled{Question: askNumber, Answer: showNumber, By: session.ByPerson}
	})
	number := strings.TrimPrefix(confirmedDecision(t, read(t, s, id), showNumber).ID, "S")
	model := keepPrompts(s)
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK) // a review, an improvement and another review
	if len(model.prompts) < 3 {
		t.Fatalf("the model was asked %d times", len(model.prompts))
	}
	for i, name := range []string{"review", "improving"} {
		var asked struct {
			Statements []map[string]any `json:"statements"`
		}
		if err := json.NewDecoder(strings.NewReader(model.prompts[i])).Decode(&asked); err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(asked.Statements, func(st map[string]any) bool {
			return st["text"] == showNumber && st["confirmed"] == true && (st["id"] == "S"+number || text(t, st["number"]) == number)
		}) {
			t.Errorf("%s got the statements %v", name, asked.Statements)
		}
	}
}
