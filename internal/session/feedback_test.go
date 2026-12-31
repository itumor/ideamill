package session

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestFeedbackIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Feedback == nil {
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
	if _, ok := fields["feedback"]; !ok {
		t.Error("a new file has no feedback")
	}
	delete(fields, "feedback")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Feedback == nil {
		t.Errorf("an older file: nil or %v", err)
	}

	got, err := s.Update(made.ID, func(x *Session) error { x.Feedback = nil; return nil })
	if err != nil || got.Feedback == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestAddFeedback(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Ideas").ID
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	said := " Too slow,\n\"really\" <b>slow</b>\t"
	if _, err := s.Update(id, func(x *Session) error {
		x.Feedback = map[string]Feedback{"F9": {Said: "old"}}
		if got := x.AddFeedback(Feedback{Ticket: "send", Said: said, At: at}); got != "F10" {
			t.Errorf("the new one is %s", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := open(t, data).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if f := got.Feedback["F10"]; f.Said != said || f.Ticket != "send" || !f.At.Equal(at) {
		t.Errorf("after opening again: %+v", f)
	}
	if got.Feedback["F9"].Said != "old" {
		t.Error("the older one is gone")
	}
	if first := new(Session).AddFeedback(Feedback{}); first != "F1" {
		t.Errorf("the first one is %s", first)
	}
}
