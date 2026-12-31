package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestTakenOutIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.TakenOut == nil {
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
	if string(fields["taken_out"]) != "{}" {
		t.Errorf("a new file has %s", fields["taken_out"])
	}
	delete(fields, "taken_out")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.TakenOut == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.TakenOut = nil; return nil }); err != nil || got.TakenOut == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := TakenOut{Reason: "Nobody <needs> it", Criteria: []plan.Criterion{{Ticket: "t1", Text: "criterion"}}}
	if _, err := s.Update(made.ID, func(x *Session) error { x.TakenOut["R2"] = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !reflect.DeepEqual(got.TakenOut["R2"], want) {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}
