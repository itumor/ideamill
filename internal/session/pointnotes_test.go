package session

import (
	"encoding/json"
	"os"
	"testing"
)

const notedPoint = "This describes visible behaviour. Should it stay?"

// noted stores the open point with its note and returns the session.
func noted(t *testing.T, s *Store) *Session {
	t.Helper()
	made := create(t, s, "Prices")
	if made.PointNotes == nil {
		t.Error("nil after create")
	}
	got, err := s.Update(made.ID, func(x *Session) error {
		x.Brief.Risks = []string{"It can rain", OpenPointMark + notedPoint}
		x.PointNotes[QuestionID(notedPoint)] = PointNote{Text: notedPoint, Title: "Note on the currency", Recommended: "It stays."}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPointNoteLeavesWithPoint(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := noted(t, s).ID
	got, err := open(t, data).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if note := got.PointNotes[QuestionID(notedPoint)]; note.Title != "Note on the currency" || note.Recommended != "It stays." {
		t.Errorf("after opening again: %+v", got.PointNotes)
	}
	// A risk with the same words is no open point.
	got, err = s.Update(id, func(x *Session) error { x.Brief.Risks = []string{"It can rain", notedPoint}; return nil })
	if err != nil || got.PointNotes == nil || len(got.PointNotes) != 0 {
		t.Errorf("without the point: %+v, %v", got.PointNotes, err)
	}
}

func TestOlderSessionHasNoPointNotes(t *testing.T) {
	s := open(t, t.TempDir())
	id := noted(t, s).ID
	file, err := os.ReadFile(s.path(id))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["point_notes"]; !ok {
		t.Fatal("the file has no point_notes")
	}
	delete(fields, "point_notes")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(id), file, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(id)
	if err != nil || got.PointNotes == nil || len(got.PointNotes) != 0 {
		t.Fatalf("an older file: %+v, %v", got, err)
	}
	got, err = s.Update(id, func(x *Session) error { x.PointNotes = nil; return nil })
	if err != nil || got.PointNotes == nil {
		t.Fatalf("after a write: nil or %v", err)
	}
	if points := got.Brief.OpenPoints(); len(points) != 1 || points[0] != notedPoint {
		t.Errorf("open points %q", points)
	}
}
