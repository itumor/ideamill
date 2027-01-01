package session

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

const planta = "The family builds its own page instead of using Planta"

// withDecision stores a session with the scope item S1 and the decision S2, which needs no requirement.
func withDecision(t *testing.T, s *Store) *Session {
	t.Helper()
	sess, err := s.Update(create(t, s, "Plants").ID, func(x *Session) error {
		x.Brief.InScope = []string{"A list of plants"}
		x.Brief.Decisions = []Decision{{What: planta}}
		x.NumberStatements(NoMessage, nil)
		x.NoteNoRequirement(map[string]NoRequirement{
			"S1": {Text: "A list of plants", Reason: "It is no decision."},
			"S2": {Text: planta, Reason: "It is about the choice of a tool."},
			"S9": {Text: planta, Reason: "Nothing has this number."},
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestNoRequirementIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.NoRequirement == nil {
		t.Error("nil after create")
	}
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["no_requirement"]) != "{}" {
		t.Errorf("a new file has %s", fields["no_requirement"])
	}
	delete(fields, "no_requirement") // as in a file of an older version
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.NoRequirement == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.NoRequirement = nil; return nil }); err != nil || got.NoRequirement == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	id := withDecision(t, s).ID
	got, err := open(t, data).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if one := got.NoRequirement["S2"]; len(got.NoRequirement) != 1 || one.Text != planta || one.Reason == "" || one.Needed {
		t.Errorf("read back %+v", got.NoRequirement)
	}
}

func TestNoRequirementBelongsToText(t *testing.T) {
	for name, needed := range map[string]bool{"of the model": false, "of the person": true} {
		t.Run(name, func(t *testing.T) {
			s := open(t, t.TempDir())
			sess := withDecision(t, s)
			if needed && !sess.RequireRequirement("S2") {
				t.Fatal("there is no entry")
			}
			if got := len(sess.WithoutRequirement(plan.Spec{})); got == 1 == needed {
				t.Fatalf("%d decisions without a requirement", got)
			}
			const other = "The page shows what Planta shows"
			sess.Brief.Decisions = []Decision{{What: other}}
			sess.NumberStatements(NoMessage, []Replacement{{Old: planta, New: other}})
			if sess.Statements["S2"].Text != other {
				t.Fatalf("the decision lost its number: %+v", sess.Statements)
			}
			if got := sess.WithoutRequirement(plan.Spec{}); len(got) != 0 || sess.NeedsRequirement("S2") {
				t.Errorf("the old entry counts: %v", got)
			}
			// An answer about the old text comes too late.
			sess.NoteNoRequirement(map[string]NoRequirement{"S2": {Text: planta, Reason: "Late."}})
			if got := sess.WithoutRequirement(plan.Spec{}); len(got) != 0 {
				t.Errorf("a late entry counts: %v", got)
			}
			stored, err := s.Update(sess.ID, func(x *Session) error {
				x.Brief, x.Statements, x.NoRequirement = sess.Brief, sess.Statements, sess.NoRequirement
				return nil
			})
			if err != nil || len(stored.NoRequirement) != 0 {
				t.Errorf("the store keeps %v, %v", stored, err)
			}
		})
	}
}

func TestNoRequirementEndsWithARequirement(t *testing.T) {
	s := open(t, t.TempDir())
	id := withDecision(t, s).ID
	name := func(x *Session) error {
		x.Plan = &plan.Plan{}
		x.Specs[plan.Hash(*x.Plan)] = plan.Spec{Requirements: []plan.Requirement{{ID: "R1", From: []int{2}}}}
		return nil
	}
	got, err := s.Update(id, name)
	if err != nil || len(got.NoRequirement) != 0 {
		t.Errorf("a requirement names S2, and the store keeps %v, %v", got.NoRequirement, err)
	}
	// What a person said stays.
	got, err = s.Update(withDecision(t, s).ID, func(x *Session) error { x.RequireRequirement("S2"); return name(x) })
	if err != nil || !got.NeedsRequirement("S2") {
		t.Errorf("the word of the person is lost: %v, %v", got.NoRequirement, err)
	}
	got.NoteNoRequirement(map[string]NoRequirement{"S2": {Text: planta, Reason: "Once more."}})
	if !got.NeedsRequirement("S2") {
		t.Error("the model took the word of the person back")
	}
}
