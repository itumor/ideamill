package session

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestSameQuestionsNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Plants")
	if made.SameQuestions == nil {
		t.Error("nil after create")
	}

	// A file of an older version has no such field.
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["same_questions"]) != "{}" {
		t.Errorf("a new file has %s", fields["same_questions"])
	}
	delete(fields, "same_questions")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.SameQuestions == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.SameQuestions = nil; return nil }); err != nil || got.SameQuestions == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestSameQuestionsLapse(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Plants").ID
	texts := []string{"Who pays?", "Who has to pay?", "Whose money is it?"}
	step := func(when string, change func(*Session), want []string) {
		t.Helper()
		if _, err := s.Update(id, func(x *Session) error { change(x); return nil }); err != nil {
			t.Fatal(err)
		}
		got, err := open(t, data).Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if want == nil {
			if len(got.SameQuestions) != 0 {
				t.Errorf("%s: %q", when, got.SameQuestions)
			}
			return
		}
		if len(got.SameQuestions) != 1 || !slices.Equal(got.SameQuestions[QuestionID(want[0])], want) || !slices.Equal(got.SameQuestionsAs(" "+want[1]+"!"), want) {
			t.Errorf("%s: %q, want %q", when, got.SameQuestions, want)
		}
	}
	step("all are open", func(x *Session) {
		x.Plan = &plan.Plan{Tickets: []plan.Ticket{{Key: "send", Open: slices.Clone(texts)}}}
		for _, text := range texts {
			x.Recommendations[QuestionID(text)] = Recommendation{Text: text}
		}
		x.JoinQuestions(texts, [][]string{texts})
	}, texts)
	step("the first left the ticket", func(x *Session) { x.Plan.Tickets[0].Open = texts[1:] }, texts[1:])
	step("one was asked again and is alone now", func(x *Session) { x.JoinQuestions(texts[2:], nil) }, nil)
}
