package session

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestQuickChangesNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.QuickChanges == nil {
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
	if string(fields["quick_changes"]) != "{}" {
		t.Errorf("a new file has %s", fields["quick_changes"])
	}
	delete(fields, "quick_changes") // as in a file of an older version
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.QuickChanges == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.QuickChanges = nil; return nil }); err != nil || got.QuickChanges == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestQuickChangesKeepTheirOrder(t *testing.T) {
	var s Session
	if _, ok := s.LatestQuickChange(); ok {
		t.Error("an empty session has one")
	}
	for range 11 { // "10" comes before "9" as a text
		s.AddQuickChange(QuickChange{})
	}
	s.SetQuickChange(QuickChange{Text: "last"})
	if got, ok := s.LatestQuickChange(); !ok || got.Text != "last" || len(s.QuickChanges) != 11 || s.QuickChanges["11"].Text != "last" {
		t.Errorf("the newest is %+v of %d", got, len(s.QuickChanges))
	}
}

func TestNoteChangedTickets(t *testing.T) {
	before := plan.Plan{Tickets: []plan.Ticket{
		{Key: "gone", Title: "Gone"}, {Key: "waits", Title: "Waits", After: []string{"gone"}, Covers: []string{"Old words"}}, {Key: "other", Title: "Other"},
	}}
	s := Session{Plan: &plan.Plan{Tickets: []plan.Ticket{
		{Key: "waits", Title: "Waits", After: []string{}, Covers: []string{"New words"}}, {Key: "other", Title: "Another title"}, {Key: "fresh", Title: "Fresh"},
	}}}
	s.AddQuickChange(QuickChange{Plan: &before})
	s.NoteChangedTickets()
	if got, _ := s.LatestQuickChange(); len(got.New)+len(got.Changed)+len(got.Removed) != 0 {
		t.Errorf("noted before it was applied: %+v", got)
	}
	s.AddQuickChange(QuickChange{Plan: &before, Applied: true})
	s.NoteChangedTickets()
	got, _ := s.LatestQuickChange()
	if len(got.New) != 1 || got.New[0].Key != "fresh" || len(got.Changed) != 1 || got.Changed[0].Title != "Another title" || len(got.Removed) != 1 || got.Removed[0].Title != "Gone" {
		t.Errorf("noted new %+v, changed %+v, removed %+v", got.New, got.Changed, got.Removed)
	}
}
