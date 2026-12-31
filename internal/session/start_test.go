package session

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

const proposalID = "00000000000000cc"

func TestStartIsNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.Start == nil {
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
	if _, ok := fields["start"]; !ok {
		t.Error("a new file has no start")
	}
	delete(fields, "start")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Start == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	got, err := s.Update(made.ID, func(x *Session) error { x.Start = nil; return nil })
	if err != nil || got.Start == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestStartIsFoundAfterReopening(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	create(t, s, "Another")
	if got, err := s.FindStart(proposalID); got != nil || !errors.Is(err, ErrNotFound) {
		t.Errorf("before: %v, %v", got, err)
	}
	start := Start{Session: "00000000000000aa", Title: "Send in time", Sources: []StartSource{{Kind: "feedback", ID: "F1", Text: "Late"}}}
	made, err := s.CreateFrom("Send in time", "assisted", "ann/plants", proposalID, start)
	if err != nil {
		t.Fatal(err)
	}
	got, err := open(t, data).FindStart(proposalID)
	if err != nil || got.ID != made.ID || got.Mode != "assisted" || got.Repo != "ann/plants" {
		t.Fatalf("found %+v, %v", got, err)
	}
	if id, stored, ok := got.StartedFrom(); !ok || id != proposalID || !reflect.DeepEqual(stored, start) {
		t.Errorf("the start is %s %+v", id, stored)
	}
}
