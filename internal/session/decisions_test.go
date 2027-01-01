package session

import (
	"encoding/json"
	"testing"
)

func TestAcceptedDecisionsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Plants")
	if made.Accepted == nil {
		t.Error("nil after create")
	}
	var old Session // a file of an older version
	if err := json.Unmarshal([]byte(`{"id": "0123456789abcdef"}`), &old); err != nil || old.Accepted == nil {
		t.Errorf("nil after reading an old file: %v", err)
	}
	got, err := s.Update(made.ID, func(v *Session) error { v.Accepted = nil; return nil })
	if err != nil || got.Accepted == nil {
		t.Errorf("nil after a change: %v", err)
	}
	if _, ok := got.LatestAccepted(); ok {
		t.Error("something was accepted")
	}

	if _, err := s.Update(made.ID, func(v *Session) error {
		v.SetAccepted(Accepted{Assumptions: []AcceptedAssumption{{ID: "S1", Text: "It rains"}}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err = open(t, data).Get(made.ID); err != nil {
		t.Fatal(err)
	}
	accepted, ok := got.LatestAccepted()
	if !ok || accepted.Applied || accepted.Answers == nil || len(accepted.Assumptions) != 1 || accepted.Assumptions[0].Text != "It rains" {
		t.Errorf("after opening again: %+v", accepted)
	}
	got.DropAccepted()
	if _, ok := got.LatestAccepted(); ok || got.Accepted == nil {
		t.Errorf("after dropping: %+v", got.Accepted)
	}
}
