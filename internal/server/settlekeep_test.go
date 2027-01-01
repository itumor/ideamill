package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

const (
	askColour  = "Which colour has the button?"
	greenOne   = "The button is green."
	whyGreen   = "Green stands for plants."
	sortNewest = "The list starts with the newest plant."
)

// settleModel keeps what the model was asked. Without an answer left it fails.
type settleModel struct {
	prompts, answers []string
	working          func() // runs while the model works, if it is there
}

func (l *settleModel) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	l.prompts = append(l.prompts, r.Prompt)
	if l.working != nil {
		l.working()
	}
	if len(l.answers) == 0 {
		return nil, errors.New("the model is away")
	}
	next := l.answers[0]
	l.answers = l.answers[1:]
	return json.RawMessage(next), nil
}

// asked returns the questions in the newest prompt.
func (l *settleModel) asked(t *testing.T) []string {
	t.Helper()
	var in struct {
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	if err := json.Unmarshal([]byte(l.prompts[len(l.prompts)-1]), &in); err != nil {
		t.Fatal(err)
	}
	list := []string{}
	for _, one := range in.Questions {
		list = append(list, one.Question)
	}
	return list
}

func settleWith(s *Server, answers ...string) *settleModel {
	l := &settleModel{answers: answers}
	s.provider = l
	return l
}

func (l *settleModel) wantCalls(t *testing.T, n int) {
	t.Helper()
	if len(l.prompts) != n {
		t.Errorf("the model was asked %d times, want %d", len(l.prompts), n)
	}
}

func adviseBoth(t *testing.T) string {
	return advise(t, adviseNumber("small"), advice{2, "person", askSort, sortName, whyName})
}

func settleAgain(s *Server, id string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/settle", `{"again": true}`)
}

// stored returns the recommendation that the session has for the question in plain words.
func stored(v session.Session, question string) session.Recommendation {
	for _, one := range v.Recommendations {
		if one.Question == question {
			return one
		}
	}
	return session.Recommendation{}
}

func wantStored(t *testing.T, v session.Session, answers map[string]string) {
	t.Helper()
	if len(v.Recommendations) != len(answers) {
		t.Errorf("stored are %+v, want %q", v.Recommendations, answers)
	}
	for question, answer := range answers {
		if got := stored(v, question); got.Answer != answer || got.Reason == "" || got.Text == "" {
			t.Errorf("%q has %+v, want %q", question, got, answer)
		}
	}
}

func TestSettleKeepsRecommendations(t *testing.T) {
	s := fakeServer(t)
	model := settleWith(s, adviseBoth(t))
	id := undecided(t, s, "guided", asking([]string{askNumber, askSort}, "send"))
	first := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	both := map[string]string{askNumber: showNumber, askSort: sortName}
	wantStored(t, first.Session, both)

	v := read(t, s, id)
	wantStored(t, v, both)
	if stored(v, askNumber).For != forSmall || stored(v, askSort).For != forPerson {
		t.Errorf("for whom: %+v", v.Recommendations)
	}
	for _, one := range first.Questions {
		if v.Recommendations[one.ID].Answer != one.Answer {
			t.Errorf("the id %s has %+v", one.ID, v.Recommendations[one.ID])
		}
	}
	// Nothing is left to ask, so this works without a model too.
	s.provider = nil
	again := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if text(t, again.Questions) != text(t, first.Questions) {
		t.Errorf("first %+v, then %+v", first.Questions, again.Questions)
	}
	model.wantCalls(t, 1)
}

func TestSettleKeepsOnlyUnanswered(t *testing.T) {
	p := asking([]string{askNumber, askSort}, "send")
	written := writesInto(p, "send", showNumber)
	written.Tickets[0].Open = []string{askSort}
	s := fakeServer(t)
	model := settleWith(s, adviseBoth(t), changesAnswer(t, written))
	id := undecided(t, s, "guided", p)
	list := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	got := answer[settleAnswer](t, settleIt(t, s, id, list.Questions[0]), http.StatusOK)
	if len(got.Questions) != 1 || got.Questions[0].Answer != sortName || got.Questions[0].Reason != whyName {
		t.Errorf("left are %+v", got.Questions)
	}
	wantStored(t, read(t, s, id), map[string]string{askSort: sortName})
	model.wantCalls(t, 2)
}

func TestSettleAsksOnlyForNewQuestions(t *testing.T) {
	s := fakeServer(t)
	model := settleWith(s, adviseBoth(t), advise(t, advice{1, "small", askColour, greenOne, whyGreen}))
	id := undecided(t, s, "guided", asking([]string{askNumber, askSort}, "send"))
	answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	change(t, s, id, func(v *session.Session) { setPlan(v, asking([]string{askColour, askNumber, askSort}, "send")) })
	got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if asked := model.asked(t); len(asked) != 1 || asked[0] != askColour {
		t.Errorf("the model was asked for %q", asked)
	}
	if len(got.Questions) != 3 || got.Questions[0].Answer != greenOne || got.Questions[1].Answer != showNumber || got.Questions[2].Answer != sortName {
		t.Errorf("the questions are %+v", got.Questions)
	}
	wantStored(t, read(t, s, id), map[string]string{askNumber: showNumber, askSort: sortName, askColour: greenOne})
	model.wantCalls(t, 2)
}

func TestSettleAgainAsksForAll(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	model := settleWith(s, adviseBoth(t))
	id := undecided(t, s, "guided", asking([]string{askNumber, askSort}, "send"))
	list := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)

	// While the model gives no answer, the old ones stay.
	wantError(t, settleAgain(s, id), http.StatusBadGateway)
	wantStored(t, read(t, s, id), map[string]string{askNumber: showNumber, askSort: sortName})

	model.answers = []string{advise(t, adviseNumber("small"), advice{2, "person", askSort, sortNewest, whyName})}
	got := answer[settleAnswer](t, settleAgain(s, id), http.StatusOK)
	if asked := model.asked(t); strings.Join(asked, "|") != askNumber+"|"+askSort {
		t.Errorf("the model was asked for %q", asked)
	}
	if len(got.Questions) != 2 || got.Questions[1].Answer != sortNewest {
		t.Errorf("the questions are %+v", got.Questions)
	}
	wantStored(t, read(t, s, id), map[string]string{askNumber: showNumber, askSort: sortNewest})

	calls := len(model.prompts)
	wantError(t, call(s, "POST", "/api/sessions/"+id+"/settle", text(t, map[string]any{"again": true, "answers": list.Questions})), http.StatusBadRequest)
	model.wantCalls(t, calls)
}

// A failed write loses no recommendation, and the next try writes the small one without asking again.
func TestSettleKeepsAfterFailedWrite(t *testing.T) {
	hushLog(t)
	p := asking([]string{askNumber}, "send")
	s := fakeServer(t)
	model := settleWith(s, advise(t, adviseNumber("small")))
	id := undecided(t, s, modeAutonomous, p)
	got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if got.Failed == "" || len(got.Questions) != 1 || got.Questions[0].Answer != showNumber {
		t.Errorf("the answer is %+v", got.settledReport)
	}
	wantStored(t, read(t, s, id), map[string]string{askNumber: showNumber})

	model.answers = []string{changesAnswer(t, writesInto(p, "send", showNumber))}
	if got := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK); got.Settled != 1 || len(got.Questions) != 0 {
		t.Errorf("the second try is %+v", got.settledReport)
	}
	v := read(t, s, id)
	wantAnswered(t, v, "send", showNumber)
	wantStored(t, v, nil)
}

// What a person changes while the model recommends wins: nothing is settled, and the recommendation is not lost.
func TestSettleSeesChangesWhileRecommending(t *testing.T) {
	edited := asking([]string{askNumber}, "send")
	edited.Tickets[0].Title += " by hand"
	for name, test := range map[string]struct {
		mode string
		edit func(*session.Session)
	}{
		"plan in autonomous":   {modeAutonomous, func(v *session.Session) { setPlan(v, edited) }},
		"plan in guided":       {"guided", func(v *session.Session) { setPlan(v, edited) }},
		"autonomous to guided": {modeAutonomous, func(v *session.Session) { v.Mode = "guided" }},
		"guided to autonomous": {"guided", func(v *session.Session) { v.Mode = modeAutonomous }},
	} {
		t.Run(name, func(t *testing.T) {
			hushLog(t)
			p := asking([]string{askNumber}, "send")
			s := fakeServer(t)
			// The second answer would settle the question, if it was asked for.
			model := settleWith(s, advise(t, adviseNumber("small")), changesAnswer(t, writesInto(p, "send", showNumber)))
			id := undecided(t, s, test.mode, p)
			hash := ""
			model.working = func() {
				change(t, s, id, func(v *session.Session) {
					test.edit(v)
					hash = planHash(v)
				})
			}
			wantError(t, settleIt(t, s, id), http.StatusConflict)
			v := read(t, s, id)
			if planHash(&v) != hash || len(v.Settled) != 0 {
				t.Errorf("the plan is %+v, settled are %+v", v.Plan, v.Settled)
			}
			wantStored(t, v, map[string]string{askNumber: showNumber})
			model.wantCalls(t, 1)
		})
	}
}
