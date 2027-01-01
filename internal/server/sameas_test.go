package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const (
	askWrong = "Which message comes if somebody enters too many plants?"
	askLimit = "What happens above the highest number of plants?"
)

// sameAdvice is an entry of the model that names another question.
type sameAdvice struct {
	advice
	SameAs int `json:"same_as,omitempty"`
}

func adviseSame(t *testing.T, list ...sameAdvice) string {
	t.Helper()
	return text(t, map[string]any{"answers": list})
}

func TestSameQuestionsShownOnceAndAnsweredTogether(t *testing.T) {
	p := asking([]string{askNumber}, "send")
	for i := range p.Tickets {
		if p.Tickets[i].Key == "store" {
			p.Tickets[i].Open = []string{askWrong}
		}
	}
	s := fakeServer(t)
	model := settleWith(s, adviseSame(t,
		sameAdvice{adviseNumber("small"), 0},
		sameAdvice{advice{2, "small", askWrong, sortName, whyName}, 1},
		sameAdvice{advice{3, "small", askLimit, sortName, whyName}, 1},
	), changesAnswer(t, writesInto(p, "send", showNumber), writesInto(p, "store", showNumber)))
	id := undecided(t, s, "guided", p)
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{{ID: "improve-1", Title: "Limit", Text: askLimit}}
		v.Brief.Risks = []string{session.OpenPointMark + askWrong, "Plants are slow"}
		v.Revisions = map[string]session.Revision{"x": {Asked: []session.Asked{{Text: askLimit, Place: "send"}, {Text: askWrong, Place: "send"}}}}
	})
	list := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if len(list.Questions) != 1 || list.Questions[0].Answer != showNumber || !slices.Equal(list.Questions[0].Tickets, []string{"send", "store"}) {
		t.Fatalf("the questions are %+v", list.Questions)
	}
	// It is the same after reading the session again, and no model is asked.
	if again := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK); len(again.Questions) != 1 {
		t.Errorf("the questions are %+v", again.Questions)
	}
	model.wantCalls(t, 1)

	got := answer[settleAnswer](t, settleIt(t, s, id, list.Questions...), http.StatusOK)
	if got.Settled != 1 || len(got.Questions) != 0 {
		t.Errorf("the answer is %+v", got.settledReport)
	}
	if prompt := model.prompts[1]; !strings.Contains(prompt, askWrong) || !strings.Contains(prompt, askLimit) {
		t.Error("the model was not told all wordings")
	}
	v := read(t, s, id)
	wantAnswered(t, v, "send", showNumber)
	wantAnswered(t, v, "store", showNumber)
	if len(v.Questions) != 0 || !slices.Equal(v.Brief.Risks, []string{"Plants are slow"}) || len(v.SameQuestions) != 0 || settledBy(v, showNumber) != session.ByPerson {
		t.Errorf("questions %+v, risks %q, groups %q, settled %+v", v.Questions, v.Brief.Risks, v.SameQuestions, v.Settled)
	}
}

func TestSameQuestionsForPersonSettleNeither(t *testing.T) {
	for name, who := range map[string][2]string{"the first": {"person", "small"}, "the second": {"small", "person"}} {
		t.Run(name, func(t *testing.T) {
			p := asking([]string{askNumber, askWrong}, "send")
			s := fakeServer(t)
			// The second answer would settle one of them, if it was asked for.
			model := settleWith(s, adviseSame(t, sameAdvice{adviseNumber(who[0]), 0}, sameAdvice{advice{2, who[1], askWrong, showNumber, whyNumber}, 1}),
				changesAnswer(t, writesInto(p, "send", showNumber)))
			id := undecided(t, s, modeAutonomous, p)
			got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
			if got.Settled != 0 || len(got.Questions) != 1 || got.Questions[0].For != forPerson {
				t.Errorf("the answer is %+v", got.settledReport)
			}
			if v := read(t, s, id); text(t, v.Plan) != text(t, p) || len(v.Settled) != 0 {
				t.Errorf("plan %+v, settled %+v", v.Plan, v.Settled)
			}
			model.wantCalls(t, 1)
		})
	}
}

// The ID of each question of a group is good for the answer, but there is only one answer.
func TestSameQuestionsTakeOneAnswer(t *testing.T) {
	p := asking([]string{askNumber, askWrong}, "send")
	s := fakeServer(t)
	settleWith(s, adviseSame(t, sameAdvice{adviseNumber("small"), 0}, sameAdvice{advice{2, "small", askWrong, showNumber, whyNumber}, 1}),
		changesAnswer(t, writesInto(p, "send", showNumber)))
	id := undecided(t, s, "guided", p)
	first := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK).Questions[0]
	second := questionEntry{ID: session.QuestionID(askWrong), Answer: showNumber}
	wantError(t, settleIt(t, s, id, first, second), http.StatusBadRequest)
	if got := answer[settleAnswer](t, settleIt(t, s, id, second), http.StatusOK); got.Settled != 1 || len(got.Questions) != 0 {
		t.Errorf("the answer is %+v", got.settledReport)
	}
	wantAnswered(t, read(t, s, id), "send", showNumber)
}
