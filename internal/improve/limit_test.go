package improve

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestProposeWithin(t *testing.T) {
	b, sess := open(t), plants()
	m := &model{answers: []string{
		says(t, repair("One", mailIssue), repair("Two", mailIssue), repair("Three", mailIssue)),
		says(t, repair("Four", "F1")),
	}}
	made, err := ProposeWithin(t.Context(), m, b, []*session.Session{sess}, 2)
	if err != nil || titles(made) != titles([]Proposal{{Title: "One"}, {Title: "Two"}}) {
		t.Fatalf("with room for 2: %s, %v", titles(made), err)
	}
	sess.AddFeedback(session.Feedback{Said: "It is late"})
	if _, err := ProposeWithin(t.Context(), m, b, []*session.Session{sess}, 2); !errors.Is(err, ErrFull) || len(m.asked) != 1 {
		t.Errorf("without room: %v after %d calls", err, len(m.asked))
	}
	// Proposals of other sessions take no room, and a decided one gives it back.
	if _, err := b.PutOff(made[0].ID); err != nil {
		t.Fatal(err)
	}
	if made, err = ProposeWithin(t.Context(), m, b, []*session.Session{sess}, 2); err != nil || len(made) != 1 {
		t.Errorf("after a decision: %s, %v", titles(made), err)
	}
}

// An answer that comes after the stop is not stored, and its sources stay news.
func TestProposeWithinStoresNothingAfterTheEnd(t *testing.T) {
	b, sess := open(t), plants()
	ctx, cancel := context.WithCancel(t.Context())
	m := &model{answers: []string{says(t, repair("One", mailIssue)), says(t, repair("One", mailIssue))}, during: cancel}
	if _, err := ProposeWithin(ctx, m, b, []*session.Session{sess}, 5); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	if list, err := b.List(); err != nil || len(list) != 0 {
		t.Errorf("stored %s, %v", titles(list), err)
	}
	m.during = nil
	if made := run(t, m, b, sess); len(made) != 1 {
		t.Errorf("the next look made %s", titles(made))
	}
}

// What found no room comes again once there is some, whatever it rests on, and what was stored does not.
func TestProposeWithinAsksAgainAboutWhatFoundNoRoom(t *testing.T) {
	for name, tc := range map[string]struct {
		left   answer
		manual bool
	}{
		"other feedback":          {left: repair("Left", "F2")},
		"the same feedback":       {left: repair("Left", "F1")},
		"an item of the brief":    {left: repair("Left", "S2")},
		"a source without news":   {left: repair("Left", mailIssue)},
		"when a person asks then": {left: repair("Left", "F2"), manual: true},
	} {
		t.Run(name, func(t *testing.T) {
			b, sess := open(t), plants()
			m := &model{answers: []string{says(t)}}
			run(t, m, b, sess) // the result is no news from here on
			sess.AddFeedback(session.Feedback{Said: "It is late"})
			sess.AddFeedback(session.Feedback{Said: "It is grey"})

			answer := says(t, repair("Stored", "F1"), tc.left)
			m.answers = []string{answer, answer}
			sessions := []*session.Session{sess}
			made, err := ProposeWithin(t.Context(), m, b, sessions, 1)
			if err != nil {
				t.Fatal(err)
			}
			wantTitles(t, made, "Stored")
			if tc.manual {
				made = run(t, m, b, sess)
			} else {
				if _, err := ProposeWithin(t.Context(), m, b, sessions, 1); !errors.Is(err, ErrFull) {
					t.Fatalf("without room: %v", err)
				}
				if _, err := b.Reject(made[0].ID, "No."); err != nil {
					t.Fatal(err)
				}
				if made, err = ProposeWithin(t.Context(), m, b, sessions, 1); err != nil {
					t.Fatal(err)
				}
			}
			wantTitles(t, made, "Left")
			// Now nothing is left, so there is no news.
			asked := len(m.asked)
			wantTitles(t, run(t, m, b, sess), "")
			if len(m.asked) != asked {
				t.Error("asked again about what is done")
			}
		})
	}
}

// New words for what was stored are no new proposal, also while another one of that look is left.
func TestProposeWithinDropsNewWordsForWhatWasStored(t *testing.T) {
	b, sess := open(t), plants()
	sess.AddFeedback(session.Feedback{Said: "It is late"})
	m := &model{answers: []string{
		says(t, repair("Stored", mailIssue), repair("Left", "F1")),
		says(t, repair("Stored in new words", mailIssue), repair("Left", "F1")),
	}}
	if _, err := ProposeWithin(t.Context(), m, b, []*session.Session{sess}, 1); err != nil {
		t.Fatal(err)
	}
	wantTitles(t, run(t, m, b, sess), "Left")
}

// The same with one new source for both: a stored proposal that was accepted must not come back in new words, because a
// repair could then be published twice without a person.
func TestProposeWithinDropsNewWordsFromTheSameNewSource(t *testing.T) {
	b, sess := open(t), plants()
	m := &model{answers: []string{says(t)}}
	run(t, m, b, sess) // the result is no news from here on
	sess.AddFeedback(session.Feedback{Said: "It is late and grey"})
	sessions := []*session.Session{sess}
	m.answers = []string{
		says(t, repair("Stored", "F1"), repair("Left", "F1"), repair("Last", "F1")),
		says(t, repair("Stored in new words", "F1"), repair("Left", "F1"), repair("Last", "F1")),
		says(t, repair("Stored in new words", "F1"), repair("Left in new words", "F1"), repair("Last", "F1")),
	}
	for _, want := range []string{"Stored", "Left", "Last"} {
		made, err := ProposeWithin(t.Context(), m, b, sessions, 1)
		if err != nil {
			t.Fatal(err)
		}
		wantTitles(t, made, want)
		if len(made) != 1 {
			t.FailNow()
		}
		if _, err := b.Decide(made[0].ID, StateAccepted); err != nil {
			t.Fatal(err)
		}
	}
	// The model was told what was left, and nothing is left now.
	var q asked
	if err := json.Unmarshal([]byte(m.asked[2].Prompt), &q); err != nil {
		t.Fatal(err)
	}
	if want := []leftProposal{{sessionID, "Left"}, {sessionID, "Last"}}; !slices.Equal(q.Left, want) {
		t.Errorf("the model got %v as left, want %v", q.Left, want)
	}
	list, err := b.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if len(p.Left) != 0 {
			t.Errorf("%s still has %v as left", p.Title, p.Left)
		}
	}
	wantTitles(t, run(t, m, b, sess), "")
	if len(m.asked) != 4 {
		t.Errorf("%d calls, want 4", len(m.asked))
	}
}
