package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestQuickIsNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.Quick == nil {
		t.Error("nil after create")
	}
	if _, ok := made.LatestQuick(); ok {
		t.Error("a new session has a run")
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
	if string(fields["quick"]) != "{}" {
		t.Errorf("a new file has the runs %s", fields["quick"])
	}
	delete(fields, "quick")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Quick == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Quick = nil; return nil }); err != nil || got.Quick == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestReopenKeepsQuick(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Ideas").ID
	began, ended := now(), now()
	want := Quick{
		State: QuickFailed, Reason: "The model is gone.", Began: began, Ended: &ended,
		Steps: []QuickStep{{Name: "interview", Began: &began, Ended: &ended, Says: "It is done."}, {Name: "plan"}},
	}
	for _, run := range []Quick{{State: QuickRunning, Began: began}, want} { // the second one replaces the first
		if _, err := s.Update(id, func(x *Session) error { x.SetQuick(run); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	got, err := open(t, data).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if run, ok := got.LatestQuick(); !ok || !reflect.DeepEqual(run, want) || len(got.Quick) != 1 {
		t.Errorf("after opening again: %+v", got.Quick)
	}
}
