package settle

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// chosen returns a session in which Ideamill settled its question with one small answer, after edit, and that answer.
func chosen(edit func(*session.Session, *Answer)) (*session.Session, Answer) {
	sess := sample()
	one := answersTo(Collect(sess))[0]
	one.Choice = true
	if edit != nil {
		edit(sess, &one)
	}
	Close(sess, []Answer{one})
	sess.NumberStatements(session.NoMessage, nil)
	return sess, one
}

func TestOnlySmallAnswersBecomeChoices(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*session.Session, *Answer)
		want bool
	}{
		"small":                 {nil, true},
		"not called small":      {func(_ *session.Session, a *Answer) { a.Choice = false }, false},
		"by the person":         {func(_ *session.Session, a *Answer) { a.By = session.ByPerson }, false},
		"of the interview":      {func(_ *session.Session, a *Answer) { a.Person = true }, false},
		"access in the text":    {func(_ *session.Session, a *Answer) { a.Text = "Who may see the list?" }, false},
		"money in the question": {func(_ *session.Session, a *Answer) { a.Question = "Does it cost 5 €?" }, false},
		"money in the answer":   {func(_ *session.Session, a *Answer) { a.Answer = "A mail costs 5 €." }, false},
		"money in the reason":   {func(_ *session.Session, a *Answer) { a.Reason = "It saves 5 €." }, false},
		"access in the same":    {func(_ *session.Session, a *Answer) { a.same = []string{"Who may see the list?"} }, false},
		"assumed already":       {func(s *session.Session, a *Answer) { s.Brief.Assumptions = []string{assumption(a.Settled)} }, false},
	} {
		t.Run(name, func(t *testing.T) {
			sess, a := chosen(c.edit)
			if _, noted := sess.SmallChoices[a.ID]; noted != c.want {
				t.Errorf("noted %t, want %t: %v", noted, c.want, sess.SmallChoices)
			}
			live := sess.Assumptions()
			if a.By == session.ByIdeamill && (len(live) != 1 || sess.SmallChoice(live[0]) != c.want) {
				t.Errorf("assumptions %+v, want a choice: %t", live, c.want)
			}
		})
	}
}

func TestCorrectedChoiceIsTheWordOfThePerson(t *testing.T) {
	sess, a := chosen(nil)
	one, ok := Correctable(sess, a.ID)
	if !ok || len(sess.SmallChoices) != 1 {
		t.Fatalf("correctable %t, choices %v", ok, sess.SmallChoices)
	}
	Close(sess, []Answer{{one, session.Settled{Question: question, Answer: better, By: session.ByPerson}}})
	if got := sess.Settled[a.ID]; got.By != session.ByPerson || got.Answer != better {
		t.Errorf("settled %+v", got)
	}
	if len(sess.SmallChoices) != 0 || slices.Contains(sess.Brief.Assumptions, assumption(a.Settled)) {
		t.Errorf("choices %v, assumptions %q", sess.SmallChoices, sess.Brief.Assumptions)
	}
}

// The same question can come up again, and then the new answer of Ideamill takes the place of the old one.
func TestChoiceThatIsSettledAgain(t *testing.T) {
	again := func(sess *session.Session, a Answer) []session.Statement {
		Close(sess, []Answer{a})
		sess.NumberStatements(session.NoMessage, nil)
		return sess.Assumptions()
	}
	for name, edit := range map[string]func(*Answer){
		"the same":       func(*Answer) {},
		"another answer": func(a *Answer) { a.Answer = better },
		"another reason": func(a *Answer) { a.Reason = "It is usual." },
	} {
		sess, a := chosen(nil)
		edit(&a)
		if live := again(sess, a); len(live) != 1 || live[0].Text != assumption(a.Settled) || !sess.SmallChoice(live[0]) {
			t.Errorf("%s: assumptions %+v, choices %v", name, live, sess.SmallChoices)
		}
	}
	// What the interview had assumed in the same words does not become a choice by that.
	sess, a := chosen(func(s *session.Session, a *Answer) { s.Brief.Assumptions = []string{assumption(a.Settled)} })
	if live := again(sess, a); len(live) != 1 || sess.SmallChoice(live[0]) {
		t.Errorf("of the interview: assumptions %+v, choices %v", live, sess.SmallChoices)
	}
}
