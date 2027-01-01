package session

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
)

func TestReopenKeepsRevisions(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Revisions == nil || made.DesignEdits == nil {
		t.Error("nil after create")
	}

	// A file of an older version has no such fields.
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"revisions", "design_edits"} {
		if string(fields[name]) != "{}" {
			t.Errorf("a new file has %s in %s", fields[name], name)
		}
		delete(fields, name)
	}
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Revisions == nil || got.DesignEdits == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	empty := func(x *Session) error { x.Revisions, x.DesignEdits = nil, nil; return nil }
	if got, err := s.Update(made.ID, empty); err != nil || got.Revisions == nil || got.DesignEdits == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := Revision{
		Time: now(), Plan: "abc", Spec: plan.Spec{Last: 1, Requirements: []plan.Requirement{{ID: "R1", Text: "a <b> \"text\""}}},
		Report: RevisionReport{Score: 88, Threshold: 90, Failed: []string{"score"}}, Stop: StopLimit, Rounds: 3, Calls: 7,
		Asked: []Asked{{Text: "Who?", Place: "R1", Quote: "quote", About: "wrong"}}, Open: 1, Answered: true,
	}
	if _, err := s.Update(made.ID, func(x *Session) error { x.Revisions["def"] = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !reflect.DeepEqual(got.Revisions["def"], want) {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}

func TestNewest20RevisionsStay(t *testing.T) {
	s := open(t, t.TempDir())
	id := create(t, s, "Ideas").ID
	start := now()
	for i := range 23 {
		if _, err := s.Update(id, func(x *Session) error {
			x.Revisions[fmt.Sprintf("r%d", i)] = Revision{Time: start.Add(time.Duration(i) * time.Minute), Rounds: i}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Revisions) != 20 {
		t.Errorf("%d revisions stay", len(got.Revisions))
	}
	for i := range 23 {
		if _, ok := got.Revisions[fmt.Sprintf("r%d", i)]; ok != (i >= 3) {
			t.Errorf("revision %d is there: %v", i, ok)
		}
	}
	if latest, ok := got.LatestRevision(); !ok || latest.Rounds != 22 {
		t.Errorf("the latest one is %+v", latest)
	}
}

func TestDesignEdits(t *testing.T) {
	old := plan.Design{Parts: []plan.DesignPart{{Topic: "data", Text: "a"}, {Topic: "failures", Text: "b"}}}
	next := plan.Design{Parts: []plan.DesignPart{{Topic: "data", Text: "mine"}, {Topic: "failures", Text: "b"}}, Decisions: []plan.DesignDecision{{What: "w", Why: "y"}}}
	x := &Session{}
	if x.NoteDesign(&old, &old) || len(x.DesignEdits) != 0 {
		t.Error("an equal design has edits")
	}
	if !x.NoteDesign(&old, &next) || !x.PartCorrected(next.Parts[0]) || x.PartCorrected(next.Parts[1]) || !x.DecisionCorrected(next.Decisions[0]) {
		t.Errorf("edits %v", x.DesignEdits)
	}
	if x.PartCorrected(old.Parts[0]) {
		t.Error("words that a model wrote count as corrected")
	}
}

// A design that was noted and then refused takes nothing away from the one that stays.
func TestDesignEditsOfRefusedDesign(t *testing.T) {
	design := func(text string) *plan.Design {
		return &plan.Design{
			Parts: []plan.DesignPart{{Topic: "data", Text: text}}, Decisions: []plan.DesignDecision{{What: "w", Why: text}},
			NotNeeded: []plan.DesignSkip{{Topic: "failures", Why: text}},
		}
	}
	corrected := func(x *Session, text string) bool {
		d := design(text)
		part, decision, skip := x.PartCorrected(d.Parts[0]), x.DecisionCorrected(d.Decisions[0]), x.SkipCorrected(d.NotNeeded[0])
		if part != decision || part != skip {
			t.Errorf("%q: part %v, decision %v, skip %v", text, part, decision, skip)
		}
		return part
	}
	x := &Session{}
	x.NoteDesign(design("model"), design("mine"))
	x.NoteDesign(design("mine"), design("refused"))
	x.NoteDesign(design("mine"), design("refused too"))
	if !corrected(x, "mine") || corrected(x, "model") {
		t.Errorf("edits %v", x.DesignEdits)
	}
	// What stands nowhere any more goes away, so the list does not grow.
	x.NoteDesign(design("other"), design("last"))
	if corrected(x, "mine") || !corrected(x, "last") {
		t.Errorf("edits %v", x.DesignEdits)
	}
}
