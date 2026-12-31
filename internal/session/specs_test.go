package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestReopenKeepsSpecs(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Ideas").ID
	want := plan.Spec{Last: 4, Requirements: []plan.Requirement{{
		ID: "R2", Epic: "e1", Name: "Name <b>", Kind: "quality", Text: "It SHALL \"work\" & last.", Critical: true, From: []int{1, 3},
		Scenarios: []plan.Scenario{{
			ID: "R2.1", Name: "Case", Given: []string{"given"}, When: []string{"when"}, Then: []string{"then"},
			Of: []plan.Criterion{{Ticket: "t1", Text: "criterion"}}, Test: "by hand", Plain: true,
		}},
	}}}
	if _, err := s.Update(id, func(x *Session) error { x.Specs["hash"], x.LastScenarios["R2"] = want, 3; return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := open(t, data).Get(id)
	if err != nil || !reflect.DeepEqual(got.Specs["hash"], want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
	if err == nil && got.LastScenarios["R2"] != 3 {
		t.Errorf("the last scenarios are %v, want 3 for R2", got.LastScenarios)
	}
}

func TestSpecsAreNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.Specs == nil || made.LastScenarios == nil {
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
	if string(fields["specs"]) != "{}" {
		t.Errorf("a new file has the specs %s", fields["specs"])
	}
	delete(fields, "specs")
	delete(fields, "last_scenarios")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Specs == nil || got.LastScenarios == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Specs, x.LastScenarios = nil, nil; return nil }); err != nil || got.Specs == nil || got.LastScenarios == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}
