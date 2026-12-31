package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestDesignCodeIsKeptAndNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.DesignCode == nil {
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
	if string(fields["design_code"]) != "{}" {
		t.Errorf("a new file has the design code %s", fields["design_code"])
	}
	delete(fields, "design_code")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.DesignCode == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.DesignCode = nil; return nil }); err != nil || got.DesignCode == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	code := DesignCode{Plan: "p", Repo: "octo/shop", Commit: "c0ffee", Evidence: []Evidence{{ID: "E1", File: "main.go", Line: 3, Quote: "func main() {", Says: "It runs"}}}
	design := &plan.Design{
		Depth: plan.DepthSmall, Parts: []plan.DesignPart{{Topic: plan.TopicCurrentState, Text: "A <b>", Evidence: []string{"E1"}}},
		Decisions: []plan.DesignDecision{{What: "what", Why: "why", Alternatives: []string{"other"}, Evidence: []string{"E1"}}},
		NotNeeded: []plan.DesignSkip{{Topic: plan.TopicRollback, Why: "why"}},
	}
	if _, err := s.Update(made.ID, func(x *Session) error {
		x.DesignCode["p"], x.Specs["p"] = code, plan.Spec{Design: design}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := open(t, data).Get(made.ID)
	if err != nil || !reflect.DeepEqual(got.DesignCode["p"], code) || !reflect.DeepEqual(got.Specs["p"].Design, design) {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}
