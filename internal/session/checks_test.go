package session

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func shopCheck() Check {
	return Check{State: CheckConfirmed, Evidence: []Proof{{
		Repo: "octo/shop", File: "shop.go", Line: 3, Quote: "func main() {", Says: "It is a program", Hash: "abc",
	}}}
}

// checked returns a stored session with the assumptions S1 and S2, both confirmed by shop.go.
func checked(t *testing.T, s *Store) *Session {
	t.Helper()
	made := create(t, s, "Ideas")
	got, err := s.Update(made.ID, func(x *Session) error {
		x.Repo = "octo/shop"
		x.Brief.Assumptions = []string{"It is a program", "It has a list"}
		x.Checks = nil
		x.NumberStatements(NoMessage, nil)
		x.Checks = map[string]Check{"S1": shopCheck(), "S2": shopCheck()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestChecksAreNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Checks == nil {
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
	if string(fields["checks"]) != "{}" {
		t.Errorf("a new file has the checks %s", fields["checks"])
	}
	delete(fields, "checks") // as in a file of an older version
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Checks == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	got, err := s.Update(made.ID, func(x *Session) error { x.Checks = nil; return nil })
	if err != nil || got.Checks == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := checked(t, s)
	if got, err := open(t, data).Get(want.ID); err != nil || !reflect.DeepEqual(got.Checks["S1"], shopCheck()) {
		t.Errorf("after opening again: %+v, %v", got, err)
	}
}

func TestCheckLeavesWithItsStatement(t *testing.T) {
	s := open(t, t.TempDir())
	id := checked(t, s).ID
	got, err := s.Update(id, func(x *Session) error {
		x.Brief.Assumptions = []string{"It  is a program", "It has two lists"} // only spaces changed in the first
		x.NumberStatements(NoMessage, []Replacement{{Old: "It has a list", New: "It has two lists"}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Checks["S2"]; ok || got.Statements["S2"].Text != "It has two lists" {
		t.Errorf("the check of a reworded statement stays: %+v", got.Checks)
	}
	if got.Checks["S1"].State != CheckConfirmed {
		t.Errorf("the check of an equal statement is %+v", got.Checks["S1"])
	}
	if got, err = s.Update(id, func(x *Session) error { x.Brief.Assumptions = nil; return nil }); err != nil || len(got.Checks) != 0 {
		t.Errorf("checks without a statement: %+v, %v", got.Checks, err)
	}
}

func TestOtherRepoMakesChecksUnknown(t *testing.T) {
	s := open(t, t.TempDir())
	id := checked(t, s).ID
	got, err := s.Update(id, func(x *Session) error { x.Repo = "octo/other"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Checks["S1"]; c.State != CheckUnknown || c.Evidence == nil || len(c.Evidence) != 0 {
		t.Errorf("got %+v", c)
	}
}

func TestDropChanged(t *testing.T) {
	for name, tt := range map[string]struct {
		hashes map[string]string
		want   string
	}{
		"same file":    {map[string]string{"shop.go": "abc"}, CheckConfirmed},
		"changed file": {map[string]string{"shop.go": "abd"}, CheckUnknown},
		"file is gone": {map[string]string{}, CheckUnknown},
	} {
		x := &Session{Checks: map[string]Check{"S1": shopCheck()}}
		x.DropChanged("octo/shop", tt.hashes)
		if got := x.Checks["S1"].State; got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

func TestRaiseCritical(t *testing.T) {
	p := plan.Plan{Tickets: []plan.Ticket{{Key: "pay", Risk: "high"}, {Key: "list", Risk: "low"}}}
	of := func(key string) []plan.Scenario { return []plan.Scenario{{Of: []plan.Criterion{{Ticket: key}}}} }
	spec := plan.Spec{Requirements: []plan.Requirement{
		{ID: "R1", From: []int{1}, Critical: true, Scenarios: of("list")},
		{ID: "R2", From: []int{2}, Scenarios: of("pay")},
		{ID: "R3", From: []int{3}, Scenarios: of("list")},
	}}
	x := &Session{Checks: map[string]Check{"S1": {}, "S2": {}, "S3": {}, "S4": {Critical: true}}}
	x.RaiseCritical(p, spec)
	for id, want := range map[string]bool{"S1": true, "S2": true, "S3": false, "S4": true} {
		if x.Checks[id].Critical != want {
			t.Errorf("%s is critical: %t, want %t", id, !want, want)
		}
	}
}
