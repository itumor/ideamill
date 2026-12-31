package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestCodeIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Code == nil {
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
	if _, ok := fields["code"]; !ok {
		t.Error("a new file has no code")
	}
	delete(fields, "code")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Code == nil {
		t.Errorf("an older file: nil or %v", err)
	}

	got, err := s.Update(made.ID, func(x *Session) error { x.Code = nil; return nil })
	if err != nil || got.Code == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := Code{
		Commit: "c0ffee", Private: true, Allowed: true,
		Files:    []CodeFile{{Path: "main.go", Reason: "It starts the shop"}},
		LeftOut:  []CodeFile{{Path: ".env", Reason: "It can hold secrets."}},
		Evidence: []Evidence{{ID: "E1", File: "main.go", Line: 3, Quote: "func main() {", Says: "It is a program"}},
	}
	if _, err := s.Update(made.ID, func(x *Session) error { x.Code["octo/shop"] = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !reflect.DeepEqual(got.Code["octo/shop"], want) {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}
