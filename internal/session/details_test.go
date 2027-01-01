package session

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

const plainName = "The page SHALL show a plant name with signs of HTML as plain text."

// put stores the requirements as the specification of an empty plan.
func put(x *Session, list ...plan.Requirement) {
	x.Plan = &plan.Plan{}
	x.Specs = map[string]plan.Spec{plan.Hash(*x.Plan): {Last: 9, Requirements: list}}
}

// withDetail stores a session with the scope item S1 and the requirement R1, which is a careful detail.
func withDetail(t *testing.T, s *Store) *Session {
	t.Helper()
	sess, err := s.Update(create(t, s, "Plants").ID, func(x *Session) error {
		x.Brief.InScope = []string{"A list of plants"}
		x.NumberStatements(NoMessage, nil)
		put(x, plan.Requirement{ID: "R1", Text: plainName}, plan.Requirement{ID: "R2", Text: "The page SHALL list plants.", From: []int{1}})
		good := Detail{Text: plainName, Statement: "S1", Reason: "A name could break the page."}
		x.NoteDetails(map[string]Detail{"R1": good, "R2": good, "R7": good})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestDetailsAreNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Details == nil {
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
	if string(fields["details"]) != "{}" {
		t.Errorf("a new file has %s", fields["details"])
	}
	delete(fields, "details") // as in a file of an older version
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Details == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Details = nil; return nil }); err != nil || got.Details == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	got, err := open(t, data).Get(withDetail(t, s).ID)
	if err != nil {
		t.Fatal(err)
	}
	if one := got.Details["R1"]; len(got.Details) != 1 || one.Text != plainName || one.Statement != "S1" || one.Reason == "" || one.Refused {
		t.Errorf("read back %+v, want only R1", got.Details)
	}
}

func TestDetailBelongsToText(t *testing.T) {
	s := open(t, t.TempDir())
	id := withDetail(t, s).ID
	got, err := s.Update(id, func(x *Session) error {
		put(x, plan.Requirement{ID: "R1", Text: "  " + plainName})
		if len(x.CarefulDetails(x.presentSpec())) != 1 {
			t.Error("another space takes the entry away")
		}
		put(x, plan.Requirement{ID: "R1", Text: "The page SHALL have a new button."})
		if got := x.CarefulDetails(x.presentSpec()); len(got) != 0 {
			t.Errorf("the entry for the old text counts: %v", got)
		}
		return nil
	})
	if err != nil || len(got.Details) != 0 {
		t.Errorf("the store keeps %v, %v", got.Details, err)
	}
}

func TestDetailNeedsConfirmedStatement(t *testing.T) {
	s := open(t, t.TempDir())
	id := withDetail(t, s).ID
	got, err := s.Update(id, func(x *Session) error {
		x.Brief.InScope = []string{}
		x.Brief.Assumptions = []string{"Mails can be sent"}
		x.NumberStatements(NoMessage, nil)
		for _, statement := range []string{"", "S1", x.Assumptions()[0].ID, "S99"} {
			x.NoteDetails(map[string]Detail{"R1": {Text: plainName, Statement: statement, Reason: "It matters."}})
			if len(x.Details) != 0 {
				t.Errorf("an entry for %q counts", statement)
			}
		}
		return nil
	})
	if err != nil || len(got.Details) != 0 {
		t.Errorf("the store keeps %v, %v", got.Details, err)
	}
}

func TestRefusalStays(t *testing.T) {
	s := open(t, t.TempDir())
	id := withDetail(t, s).ID
	again := Detail{Text: plainName, Statement: "S1", Reason: "Once more."}
	_, err := s.Update(id, func(x *Session) error {
		if x.RefuseDetail("R2") || x.RefuseDetail("R7") || !x.RefuseDetail("R1") {
			t.Error("want to refuse only R1")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]plan.Requirement{
		"the same":       {ID: "R1", Text: plainName},
		"another number": {ID: "R5", Text: plainName},
		"another text":   {ID: "R1", Text: "The page SHALL show each name as plain text."},
	} {
		got, err := s.Update(id, func(x *Session) error {
			put(x, r)
			entry := again
			entry.Text = r.Text
			x.NoteDetails(map[string]Detail{r.ID: entry})
			return nil
		})
		if err != nil || len(got.CarefulDetails(got.presentSpec())) != 0 || !got.Details["R1"].Refused {
			t.Errorf("%s: the model took the word of the person back: %+v, %v", name, got.Details, err)
		}
	}
}
