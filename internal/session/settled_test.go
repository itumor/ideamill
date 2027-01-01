package session

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSettledIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Settled == nil {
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
	if string(fields["settled"]) != "{}" {
		t.Errorf("a new file has %s", fields["settled"])
	}
	delete(fields, "settled")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Settled == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Settled = nil; return nil }); err != nil || got.Settled == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := Settled{Question: "How is the list sorted?", Answer: "By name.", By: ByIdeamill, Reason: "It is usual."}
	if _, err := s.Update(made.ID, func(x *Session) error { x.Settled["a"] = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || got.Settled["a"] != want {
		t.Errorf("after opening again: %+v, %v", got, err)
	}
}
