package session

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestRefusedNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Refused == nil {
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
	if string(fields["refused"]) != "{}" {
		t.Errorf("a new file has %s", fields["refused"])
	}
	delete(fields, "refused")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Refused == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Refused = nil; return nil }); err != nil || got.Refused == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestRefusedLeavesWithItsRevision(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := s.Update(made.ID, func(x *Session) error {
		for i := range maxRevisions + 1 {
			key := fmt.Sprintf("r%d", i)
			x.Revisions[key] = Revision{Time: start.Add(time.Duration(i) * time.Minute)}
			x.Refused[key] = "Refused."
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := open(t, data).Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Refused["r0"]; ok || got.Refused["r1"] != "Refused." || len(got.Refused) != maxRevisions {
		t.Errorf("refused %v", got.Refused)
	}
}
