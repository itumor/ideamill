package session

import (
	"encoding/json"
	"os"
	"testing"
)

func TestQuickTextIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.QuickText == nil {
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
	if string(fields["quick_text"]) != "{}" {
		t.Errorf("a new file has the texts %s", fields["quick_text"])
	}
	delete(fields, "quick_text")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.QuickText == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.QuickText = nil; return nil }); err != nil || got.QuickText == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	for _, text := range []string{"Before", "Water the plants"} { // the second one replaces the first
		if _, err := s.Update(made.ID, func(x *Session) error { x.SetQuickText(text); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	got, err := open(t, data).Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.QuickText["latest"] != "Water the plants" || len(got.QuickText) != 1 {
		t.Errorf("after opening again: %v", got.QuickText)
	}
}
