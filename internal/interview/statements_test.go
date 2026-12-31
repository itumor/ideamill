package interview

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// confirmedAnswer has a statement of each kind.
func confirmedAnswer() answer {
	a := readyAnswer()
	a.Brief.OutOfScope = []string{"An app"}
	a.Brief.Constraints = []string{"No new accounts"}
	a.Brief.Assumptions = []string{"The team has a chat."}
	a.Brief.Risks = []string{"Nobody reads it"}
	return a
}

// confirmedSession is a session after confirmedAnswer.
func confirmedSession(t *testing.T) *session.Session {
	t.Helper()
	sess := &session.Session{}
	play(t, newFake(t, confirmedAnswer()), sess, completeIdea)
	sess.NumberStatements(0, nil)
	return sess
}

func TestConfirmedStatementsNeedQuote(t *testing.T) {
	const text = "Forget that. I want it another way."
	const changed = "Something new"
	for _, tc := range []struct {
		kind, old string
		set       func(b *brief, text string) // empty takes it out
	}{
		{session.KindOutcome, "No plant dies in a month.", func(b *brief, text string) { b.Outcome = text }},
		{session.KindInScope, "One reminder each Monday", func(b *brief, text string) { b.InScope = []string{text, "A list"} }},
		{session.KindOutOfScope, "An app", func(b *brief, text string) { b.OutOfScope = []string{text} }},
		{session.KindConstraint, "No new accounts", func(b *brief, text string) { b.Constraints = []string{text} }},
		{session.KindDecision, "Remind in the chat", func(b *brief, text string) {
			b.Decisions = nil
			if text != "" {
				b.Decisions = []decision{decided(text, "", "another way")}
			}
		}},
	} {
		for _, next := range []string{"", changed} {
			name := tc.kind + " missing"
			if next != "" {
				name = tc.kind + " changed"
			}
			t.Run(name, func(t *testing.T) {
				sess := confirmedSession(t)
				with := func(replaced ...session.Replacement) answer {
					a := confirmedAnswer()
					tc.set(&a.Brief, next)
					if tc.kind == session.KindOutcome && next == "" {
						a.Verdict, a.Questions = VerdictAsk, askAnswer().Questions // ready needs an outcome
					}
					a.Replaced = replaced
					return a
				}
				good := with(session.Replacement{Old: tc.old, New: next, Quote: "“forget that”"})
				for _, bad := range []struct {
					reason   string
					replaced []session.Replacement
				}{
					{"the " + tc.kind + ` "` + tc.old + `" is confirmed`, nil},
					{"is confirmed", []session.Replacement{{Old: "Another one", New: next, Quote: "Forget that"}}},
					{"no word-for-word quote of new_message", []session.Replacement{{Old: tc.old, New: next}}},
					{"no word-for-word quote of new_message", []session.Replacement{{Old: tc.old, New: next, Quote: "leave it out"}}},
					{"no word-for-word quote of new_message", []session.Replacement{{Old: tc.old, New: next, Quote: "forg"}}},
					// Said in an earlier round.
					{"no word-for-word quote of new_message", []session.Replacement{{Old: tc.old, New: next, Quote: "Our team forgets"}}},
					{"is not in the brief", []session.Replacement{{Old: tc.old, New: "Not there", Quote: "Forget that"}}},
				} {
					refused(t, *sess, with(bad.replaced...), good, text, bad.reason)
				}
				got := play(t, newFake(t, good), sess, text)
				if len(got.Replaced) != 1 {
					t.Errorf("replaced is lost: %+v", got)
				}
			})
		}
	}
}

func TestGoneStatementsAreNotMissed(t *testing.T) {
	sess := confirmedSession(t)
	sess.Brief.OutOfScope = nil
	sess.NumberStatements(session.NoMessage, nil)
	a := confirmedAnswer()
	a.Brief.OutOfScope = nil
	p := newFake(t, a)
	if play(t, p, sess, "Go on"); len(p.requests) != 1 {
		t.Errorf("%d requests, want 1", len(p.requests))
	}
}

func TestAssumptionsAndRisksChangeFreely(t *testing.T) {
	sess := confirmedSession(t)
	a := confirmedAnswer()
	a.Brief.Problem, a.Brief.Users = "Plants die.", "One team"
	a.Brief.Assumptions = []string{"The team has a mailbox."}
	a.Brief.Risks = nil
	p := newFake(t, a)
	got := play(t, p, sess, "Go on")
	if len(p.requests) != 1 {
		t.Errorf("%d requests, want 1", len(p.requests))
	}
	if !slices.Equal(got.Brief.Assumptions, a.Brief.Assumptions) || len(got.Brief.Risks) != 0 {
		t.Errorf("brief %+v", got.Brief)
	}
}

func TestReplacedInSchemaAndPrompt(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Items struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(answerSchema, &schema); err != nil {
		t.Fatal(err)
	}
	items := schema.Properties["replaced"].Items
	want := []string{"new", "old", "quote"}
	if got := slices.Sorted(maps.Keys(items.Properties)); !slices.Equal(got, want) {
		t.Errorf("properties %q", got)
	}
	if got := slices.Sorted(slices.Values(items.Required)); !slices.Equal(got, want) {
		t.Errorf("required %q", got)
	}
	if !strings.Contains(systemPrompt, "`replaced`") {
		t.Error("the prompt does not name replaced")
	}
}
