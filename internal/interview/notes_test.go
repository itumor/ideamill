package interview

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const meeting = "Anna Meier: We remind people in the chat.\nBob: We start on Monday.\nAnna Meier: We start on Friday.\nBob: Only for our team, because it is small."

// notesAnswer takes two decisions from meeting and asks about its contradiction.
func notesAnswer() answer {
	a := askAnswer()
	a.Questions = []question{{Title: "First day", Text: "Bob said Monday and Anna Meier said Friday. Is it Monday?", Recommended: "Monday."}}
	a.Contradictions = []contradiction{{First: "We start on Monday", Second: "we start on Friday.", Question: "First day"}}
	chat := decided("Remind in the chat", "", "We remind people in the chat")
	chat.Who = "Anna Meier"
	team := decided("Only for the own team", "It is small", "Only for our team")
	team.Who = "Bob:"
	a.Brief.Decisions = []decision{chat, team}
	return a
}

// wantRefused plays bad and then good, and checks what the model hears about bad.
func wantRefused(t *testing.T, bad, good answer, reason string) {
	t.Helper()
	p := newFake(t, bad, good)
	play(t, p, &session.Session{}, meeting)
	if len(p.requests) != 2 {
		t.Fatalf("%d requests, want 2", len(p.requests))
	}
	if !strings.Contains(p.requests[1].Prompt, reason) {
		t.Errorf("the second request lacks the reason %q", reason)
	}
}

func TestContradictionBecomesQuestion(t *testing.T) {
	p := newFake(t, notesAnswer())
	got := play(t, p, &session.Session{}, meeting)
	if len(p.requests) != 1 || len(got.Questions) != 1 || got.Questions[0].Title != "First day" {
		t.Errorf("after %d requests: %+v", len(p.requests), got.Questions)
	}
	for _, d := range got.Brief.Decisions {
		if strings.Contains(d.What, "day") {
			t.Errorf("a contradiction became a decision: %+v", d)
		}
	}

	for name, tc := range map[string]struct {
		spoil  func(*answer)
		reason string
	}{
		"no question":    {func(a *answer) { a.Questions = askAnswer().Questions }, "has no question with the title"},
		"invented quote": {func(a *answer) { a.Contradictions[0].Second = "We start on Sunday" }, "two different word-for-word quotes"},
		"one quote":      {func(a *answer) { a.Contradictions[0].Second = "we start on Monday." }, "two different word-for-word quotes"},
		"decided anyway": {func(a *answer) {
			a.Brief.Decisions = append(a.Brief.Decisions, decided("Start on Monday", "", "Bob: We start on Monday."))
		}, "rests on a statement that another one contradicts"},
		"decided with a part": {func(a *answer) {
			a.Brief.Decisions = append(a.Brief.Decisions, decided("Start on Friday", "", "on Friday"))
		}, "rests on a statement that another one contradicts"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := notesAnswer()
			tc.spoil(&bad)
			wantRefused(t, bad, notesAnswer(), tc.reason)
		})
	}

	t.Run("settled by the answer", func(t *testing.T) {
		second := notesAnswer()
		second.Questions, second.Contradictions = askAnswer().Questions, nil
		second.Brief.Decisions = append(second.Brief.Decisions, decided("Start on Monday", "", "First day: Monday."))
		p := newFake(t, notesAnswer(), second)
		sess := &session.Session{}
		play(t, p, sess, meeting)
		got := play(t, p, sess, "First day: Monday.")
		if len(p.requests) != 2 || len(got.Brief.Decisions) != 3 {
			t.Errorf("after %d requests: %+v", len(p.requests), got.Brief.Decisions)
		}
	})
}

func TestDecisionNamesWhoSaidIt(t *testing.T) {
	want := []session.Decision{
		{What: "Remind in the chat", Why: "Said by Anna Meier"},
		{What: "Only for the own team", Why: "Said by Bob: It is small"},
	}
	later := notesAnswer() // forgets one name, repeats the other
	later.Brief.Decisions[0].Who = ""
	later.Brief.Decisions[1].Why = "Said by Bob: It is small"
	p := newFake(t, notesAnswer(), later)
	sess := &session.Session{}
	for round := range 2 {
		if got := play(t, p, sess, meeting); !reflect.DeepEqual(got.Brief.Decisions, want) {
			t.Errorf("round %d: %+v, want %+v", round+1, got.Brief.Decisions, want)
		}
	}

	for _, who := range []string{"Carla", "Ann", "Bob: We start on Monday", ".", strings.Repeat("Anna ", 50)} {
		bad := notesAnswer()
		bad.Brief.Decisions[0].Who = who
		wantRefused(t, bad, notesAnswer(), "has a who that the person did not name")
	}

	forged := notesAnswer()
	forged.Brief.Decisions = slices.Clone(forged.Brief.Decisions[1:])
	forged.Brief.Decisions[0].Who, forged.Brief.Decisions[0].Why = "", "Said by Carla: It is small"
	got := play(t, newFake(t, forged), &session.Session{}, meeting)
	if why := got.Brief.Decisions[0].Why; why != "It is small" {
		t.Errorf("a name that nobody checked is in the reason: %q", why)
	}
}
