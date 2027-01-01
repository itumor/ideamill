package session

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPlainQuestionsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Plants")
	if made.PlainQuestions == nil {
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
	if string(fields["plain_questions"]) != "{}" {
		t.Errorf("a new file has %s", fields["plain_questions"])
	}
	delete(fields, "plain_questions")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.PlainQuestions == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.PlainQuestions = nil; return nil }); err != nil || got.PlainQuestions == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	// An entry is stored as long as a review has its finding.
	finding := ReviewFinding{Place: "R1", Quote: "dry plants", Wrong: "It is open.", Write: "Write it.", Asks: "How often?"}
	want := PlainQuestion{Title: "How often a mail comes", Recommended: "Once a day."}
	if _, err := s.Update(made.ID, func(x *Session) error {
		x.Reviews["a"] = Review{Findings: []ReviewFinding{finding}}
		x.PlainQuestions[finding.Key()] = want
		x.PlainQuestions["gone"] = want
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := open(t, data).Get(made.ID)
	if err != nil || len(got.PlainQuestions) != 1 || got.PlainQuestions[finding.Key()] != want {
		t.Errorf("after opening again: %+v, %v", got.PlainQuestions, err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { delete(x.Reviews, "a"); return nil }); err != nil || len(got.PlainQuestions) != 0 {
		t.Errorf("without the review: %+v, %v", got.PlainQuestions, err)
	}
}
