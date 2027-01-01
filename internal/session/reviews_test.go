package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestReopenKeepsReviews(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Reviews == nil {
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
	if string(fields["reviews"]) != "{}" {
		t.Errorf("a new file has %s", fields["reviews"])
	}
	delete(fields, "reviews")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Reviews == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Reviews = nil; return nil }); err != nil || got.Reviews == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := Review{Plan: "abc", Findings: []ReviewFinding{{
		Category: "specification", Severity: "major", Place: "R1", Quote: "a <b> \"quote\"", Against: "another", Wrong: "wrong", Write: "write", Asks: "Which?",
	}}}
	if _, err := s.Update(made.ID, func(x *Session) error { x.Reviews["def"] = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !reflect.DeepEqual(got.Reviews["def"], want) {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}

func TestPresentReview(t *testing.T) {
	p := plan.Plan{Summary: "Plants"}
	spec := plan.Spec{Last: 1}
	x := &Session{Plan: &p, Specs: map[string]plan.Spec{plan.Hash(p): spec}, Reviews: map[string]Review{plan.HashSpec(spec): {Plan: plan.Hash(p)}}}
	if _, ok := x.PresentReview(); !ok {
		t.Error("the present review does not count")
	}
	other := plan.Plan{Summary: "Trees"}
	x.Plan, x.Specs = &other, map[string]plan.Spec{plan.Hash(other): spec} // an equal specification of another plan
	if _, ok := x.PresentReview(); ok {
		t.Error("the review of another plan counts")
	}
	x.Plan, x.Specs = &p, map[string]plan.Spec{plan.Hash(p): {Last: 2}}
	if _, ok := x.PresentReview(); ok {
		t.Error("the review of another specification counts")
	}
	x.Specs = nil
	if _, ok := x.PresentReview(); ok {
		t.Error("a review counts without a specification")
	}
	x.Plan = nil
	if _, ok := x.PresentReview(); ok {
		t.Error("a review counts without a plan")
	}
}
