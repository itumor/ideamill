package session

import (
	"encoding/json"
	"os"
	"testing"
)

func TestProgressIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Progress == nil {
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
	if _, ok := fields["progress"]; !ok {
		t.Error("a new file has no progress")
	}
	delete(fields, "progress")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Progress == nil {
		t.Errorf("an older file: nil or %v", err)
	}

	got, err := s.Update(made.ID, func(x *Session) error { x.Progress = nil; return nil })
	if err != nil || got.Progress == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := Progress{State: ProgressStuck, Cause: CauseRefused, Pull: 9, Reason: "The tests fail", Author: "mill", Read: now()}
	if _, err := s.Update(made.ID, func(x *Session) error { x.Progress["store"] = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || got.Progress["store"] != want {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}
