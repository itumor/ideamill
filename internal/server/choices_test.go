package server

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

// namedByGate returns the numbers of the assumptions that the gate wants to be confirmed or corrected.
func namedByGate(t *testing.T, v session.Session) []string {
	t.Helper()
	rubric, err := quality.Load("")
	if err != nil {
		t.Fatal(err)
	}
	places := []string{}
	for _, check := range quality.MandatoryChecks(&v, &rubric) {
		if check.Name == quality.MustAssumptions {
			for _, reason := range check.Reasons {
				places = append(places, reason.Place)
			}
		}
	}
	return places
}

func TestSettledSmallQuestionDoesNotStopTheGate(t *testing.T) {
	s, id, question := settledAlone(t)
	change(t, s, id, func(v *session.Session) {
		v.Brief.Assumptions = append(v.Brief.Assumptions, "The team has a chat")
	})
	change(t, s, id, func(v *session.Session) { // a critical requirement rests on both
		from := []int{}
		for _, st := range v.Assumptions() {
			n, err := strconv.Atoi(st.ID[1:])
			if err != nil {
				t.Fatal(err)
			}
			from = append(from, n)
		}
		v.Specs = map[string]plan.Spec{planHash(v): {Last: 1, Requirements: []plan.Requirement{{ID: "R1", Critical: true, From: from}}}}
	})
	v := read(t, s, id)
	live := v.Assumptions()
	if len(live) != 2 || v.SmallChoices[question] != live[0].Text {
		t.Fatalf("assumptions %+v, choices %v", live, v.SmallChoices)
	}
	if got := namedByGate(t, v); !slices.Equal(got, []string{live[1].ID}) {
		t.Errorf("the gate names %q, want only %s", got, live[1].ID)
	}
	v.SmallChoices = nil // as in a session of an older version
	if got := namedByGate(t, v); len(got) != 2 {
		t.Errorf("without the note the gate names %q", got)
	}
}

func TestCorrectedChoiceIsTheWordOfThePerson(t *testing.T) {
	t.Run("below the plan", func(t *testing.T) {
		s, id, question := settledAlone(t, changesAnswer(t, writesInto(goodPlan(), "send", ownNumber)))
		answer[settleAnswer](t, settleIt(t, s, id, questionEntry{ID: question, Answer: ownNumber}), http.StatusOK)
		v := read(t, s, id)
		if len(v.SmallChoices) != 0 || settledBy(v, ownNumber) != session.ByPerson || hasAssumption(v, showNumber, whyNumber) {
			t.Errorf("choices %v, settled %+v, assumptions %q", v.SmallChoices, v.Settled, v.Brief.Assumptions)
		}
	})
	t.Run("in the interview", func(t *testing.T) {
		s, id, _ := settledAlone(t, decisionWith(t, ownNumber))
		change(t, s, id, func(v *session.Session) { v.Mode = "guided" })
		answer[session.Session](t, say(s, id, "This assumption is not right: "+showNumber+" Why: "+whyNumber+"\nInstead: "+ownNumber), http.StatusOK)
		v := read(t, s, id)
		if len(v.SmallChoices) != 0 || len(v.Settled) != 0 || hasAssumption(v, showNumber, whyNumber) {
			t.Errorf("choices %v, settled %+v, assumptions %q", v.SmallChoices, v.Settled, v.Brief.Assumptions)
		}
		if st := statementOf(t, v, session.KindDecision, ownNumber); !st.Confirmed {
			t.Errorf("the decision is %+v", st)
		}
	})
}

// A round that is about something else leaves the choice as it is.
func TestChoiceStaysInAnotherRound(t *testing.T) {
	const other = "The list has a title."
	s, id, question := settledAlone(t, decisionWith(t, other, showNumber))
	change(t, s, id, func(v *session.Session) { v.Mode = "guided" })
	answer[session.Session](t, say(s, id, other), http.StatusOK)
	v := read(t, s, id)
	live := v.Assumptions()
	if len(live) != 1 || !v.SmallChoice(live[0]) || v.Settled[question].By != session.ByIdeamill {
		t.Errorf("assumptions %+v, choices %v, settled %+v", live, v.SmallChoices, v.Settled)
	}
}

// A round that loses the words of the choice is no correction: the tickets still have the answer, so it can be corrected.
func TestLostChoiceCanStillBeCorrected(t *testing.T) {
	const other = "The list has a title."
	s, id, question := settledAlone(t, decisionWith(t, other), changesAnswer(t, writesInto(goodPlan(), "send", ownNumber)))
	change(t, s, id, func(v *session.Session) { v.Mode = "guided" })
	answer[session.Session](t, say(s, id, other), http.StatusOK)
	if v := read(t, s, id); v.Settled[question].By != session.ByIdeamill {
		t.Fatalf("settled %+v", v.Settled)
	}
	answer[settleAnswer](t, settleIt(t, s, id, questionEntry{ID: question, Answer: ownNumber}), http.StatusOK)
	if v := read(t, s, id); v.Settled[question].By != session.ByPerson || len(v.SmallChoices) != 0 {
		t.Errorf("settled %+v, choices %v", v.Settled, v.SmallChoices)
	}
}

// Comparing the assumptions with the code leaves a choice alone that the model does not call technical. One about the code
// that exists is none any more, also if nobody knows whether it is true.
func TestComparingWithTheCodeKeepsAChoice(t *testing.T) {
	const why = " Why: It helps."
	s, _, id, ids := withAssumptions(t, []string{showNumber + why, sortName + why}, func(ids []string) []string {
		aside := strings.Replace(assumed(ids[0], "unknown", "", ""), `"technical": true`, `"technical": false`, 1)
		return []string{assumedAll(aside, assumed(ids[1], "unknown", "", ""))}
	})
	change(t, s, id, func(v *session.Session) {
		for question, one := range map[string]string{"a": showNumber, "b": sortName} {
			v.Settled[question] = session.Settled{Question: "What?", Answer: one, By: session.ByIdeamill, Reason: "It helps."}
			v.SmallChoices[question] = one + why
		}
	})
	got := answer[session.Session](t, checkThem(s, id), http.StatusOK)
	if _, checked := got.Checks[ids[0]]; checked || !got.SmallChoice(got.Statements[ids[0]]) {
		t.Errorf("the choice counts as an assumption: %+v", got.Checks)
	}
	if got.Checks[ids[1]].State != session.CheckUnknown || got.SmallChoice(got.Statements[ids[1]]) {
		t.Errorf("what is about the code counts as a choice: %+v", got.Checks)
	}
}

// decisionWith is an answer of the interview with one decision, which the person said in these words, and these assumptions.
func decisionWith(t *testing.T, decision string, assumptions ...string) string {
	t.Helper()
	return text(t, map[string]any{
		"say": "Good.", "against": "A list may be enough.", "verdict": "ready", "reason": "", "exists": "", "questions": []string{}, "replaced": []string{},
		"brief": map[string]any{
			"problem": "Plants die.", "users": "", "outcome": "No plant dies.", "in_scope": []string{reminder}, "out_of_scope": []string{},
			"constraints": []string{}, "assumptions": append([]string{}, assumptions...), "risks": []string{}, "terms": []string{},
			"decisions": []map[string]string{{"what": decision, "why": "", "said": decision, "who": ""}},
		},
	})
}
