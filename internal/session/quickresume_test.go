package session

import (
	"encoding/json"
	"os"
	"testing"
)

func TestQuickInputsAreNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.QuickInputs == nil {
		t.Error("nil after create")
	}
	if _, ok := made.LatestQuickInput(); ok {
		t.Error("a new session has the input of a run")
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
	if _, ok := fields["quick_inputs"]; !ok {
		t.Error("a new file has no inputs")
	}
	delete(fields, "quick_inputs")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.QuickInputs == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.QuickInputs = nil; return nil }); err != nil || got.QuickInputs == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestReopenKeepsQuickInput(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Ideas").ID
	want := QuickInput{Text: "Water the plants", Repo: "octo/shop", Messages: 2, Plan: "abc"}
	for _, in := range []QuickInput{{Text: "Before"}, want} { // the second one replaces the first
		if _, err := s.Update(id, func(x *Session) error { x.SetQuickInput(in); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	got, err := open(t, data).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if in, ok := got.LatestQuickInput(); !ok || in != want || len(got.QuickInputs) != 1 {
		t.Errorf("after opening again: %+v", got.QuickInputs)
	}
}
