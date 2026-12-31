package interview

import (
	"reflect"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestRoundKeepsQuotes(t *testing.T) {
	sess := &session.Session{}
	got := play(t, newFake(t, notesAnswer()), sess, meeting)
	first := map[string]session.Quote{
		"Remind in the chat":    {Said: "We remind people in the chat", Who: "Anna Meier"},
		"Only for the own team": {Said: "Only for our team", Who: "Bob"},
	}
	if !reflect.DeepEqual(got.Quotes, first) {
		t.Fatalf("quotes %+v, want %+v", got.Quotes, first)
	}
	if sess.Quotes != nil {
		t.Error("the round changed the session")
	}
	sess.Quotes = got.Quotes

	// The model invents another quote for a known decision, forgets one decision and adds a new one.
	second := askAnswer()
	second.Brief.Decisions = []decision{
		decided("Remind in the chat", "", "nobody ever said this"),
		decided("Start on Friday", "", "It is Friday"),
	}
	got = play(t, newFake(t, second), sess, "It is Friday.")
	want := map[string]session.Quote{
		"Remind in the chat": first["Remind in the chat"],
		"Start on Friday":    {Said: "It is Friday"},
	}
	if !reflect.DeepEqual(got.Quotes, want) {
		t.Errorf("quotes %+v, want %+v", got.Quotes, want)
	}
}

func TestRoundQuotesOfOlderSession(t *testing.T) {
	sess := &session.Session{
		Messages: []session.Message{{Role: rolePerson, Text: meeting}},
		Brief: session.Brief{Decisions: []session.Decision{
			{What: "Remind in the chat", Why: "Said by Anna Meier"}, {What: "Only for the own team"},
		}},
	}
	a := askAnswer()
	a.Against = "x"
	a.Brief.Decisions = []decision{
		decided("Remind in the chat", "", "we remind people in the chat"),
		decided("Only for the own team", "", "nobody ever said this"),
	}
	got := play(t, newFake(t, a), sess, "Go on")
	want := map[string]session.Quote{"Remind in the chat": {Said: "we remind people in the chat", Who: "Anna Meier"}}
	if !reflect.DeepEqual(got.Quotes, want) {
		t.Errorf("quotes %+v, want %+v", got.Quotes, want)
	}

	if got := play(t, newFake(t, askAnswer()), &session.Session{}, "An idea"); got.Quotes == nil || len(got.Quotes) != 0 {
		t.Errorf("without decisions the quotes are %#v", got.Quotes)
	}
}
