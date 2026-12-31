package plan

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func encoded(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// carrying returns a requirement with one scenario for each list of criteria of the ticket remind.
func carrying(id string, scenarios ...[]string) Requirement {
	r := Requirement{ID: id, Epic: "water", Name: "Name " + id, Kind: "functional", Text: "It SHALL work."}
	for i, criteria := range scenarios {
		s := Scenario{ID: id + "." + string(rune('1'+i)), Name: "Case", When: []string{"it runs"}, Then: []string{"it works"}}
		for _, text := range criteria {
			s.Of = append(s.Of, Criterion{"remind", text})
		}
		r.Scenarios = append(r.Scenarios, s)
	}
	return r
}

func TestMoveSpec(t *testing.T) {
	old := specPlan("a", "b", "c", "d")
	spec := Spec{Last: 4, Requirements: []Requirement{
		carrying("R1", []string{"a", "b"}), carrying("R2", []string{"c"}, []string{"a"}), carrying("R4", []string{"d"}),
	}}
	next := specPlan("a", "c", "new")
	oldText, specText, nextText := encoded(t, old), encoded(t, spec), encoded(t, next)

	got := MoveSpec(next, spec)
	wantNoProblems(t, next, got)
	if len(got.Requirements) != 3 || got.Last != 5 {
		t.Fatalf("got %+v, want R1, R2 and a new R5", got)
	}
	for i, id := range []string{"R1", "R2", "R5"} {
		if got.Requirements[i].ID != id {
			t.Errorf("requirement %d is %s, want %s", i, got.Requirements[i].ID, id)
		}
	}
	if of := got.Requirements[0].Scenarios[0].Of; len(of) != 1 || of[0].Text != "a" {
		t.Errorf("R1.1 carries %v, want only a", of)
	}
	if got.Requirements[0].Text != spec.Requirements[0].Text {
		t.Errorf("the text of R1 became %q", got.Requirements[0].Text)
	}

	// What comes out shares nothing with what went in.
	got.Requirements[0].Scenarios[0].Of[0].Text = "x"
	got.Requirements[1].Scenarios[0].When[0] = "x"
	if encoded(t, old) != oldText || encoded(t, spec) != specText || encoded(t, next) != nextText {
		t.Error("moving changed the plan or the old specification")
	}

	// The number of a requirement that went away is not given again.
	empty := MoveSpec(specPlan(), Spec{Requirements: []Requirement{carrying("R7", []string{"a"})}})
	if len(empty.Requirements) != 0 || empty.Last != 7 {
		t.Errorf("got %+v, want nothing but the last number 7", empty)
	}
	if again := MoveSpec(specPlan("a"), empty); again.Requirements[0].ID != "R8" {
		t.Errorf("the next number is %s, want R8", again.Requirements[0].ID)
	}
}

func TestMoveSpecDropsScenarioSourceOnly(t *testing.T) {
	spec := Spec{Last: 1, Requirements: []Requirement{carrying("R1", []string{"a"}, []string{"b"})}}
	p := specPlan("a")
	got := MoveSpec(p, spec)
	if len(got.Requirements) != 1 || len(got.Requirements[0].Scenarios) != 2 {
		t.Fatalf("got %+v, want R1 with both scenarios", got)
	}
	if problems := CheckSpec(p, got); len(problems) != 1 || problems[0].Key != "R1.2" {
		t.Errorf("problems %v, want one of R1.2", problems)
	}
}

func TestReplaceSpecNumbers(t *testing.T) {
	p := specPlan("a", "b")
	old := Spec{Last: 3, Requirements: []Requirement{carrying("R1", []string{"a"})}}
	got, err := ReplaceSpec(p, old, Spec{Requirements: []Requirement{carrying("R1", []string{"a"}), carrying("R3", []string{"b"})}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Requirements[1]; r.ID != "R4" || r.Scenarios[0].ID != "R4.1" || got.Last != 4 {
		t.Errorf("got %+v with last %d, want R4 with R4.1", r, got.Last)
	}
	for _, high := range []Spec{{Last: 1 << 62}, {Requirements: []Requirement{carrying("R999999999", []string{"a"})}},
		{Requirements: []Requirement{{ID: "R1", Scenarios: []Scenario{{ID: "R1.999999999"}}}}}} {
		if _, err := ReplaceSpec(p, old, high, nil); !errors.Is(err, ErrSpecNumber) {
			t.Errorf("got %v for %+v, want ErrSpecNumber", err, high)
		}
	}
}

func TestReplaceSpecScenarioNumbers(t *testing.T) {
	p := specPlan("a")
	old := Spec{Last: 2, Requirements: []Requirement{carrying("R1", []string{"a"}, []string{"a"})}}
	for _, c := range []struct {
		name  string
		known map[string]int
		ids   []string // of the scenarios of R1
		want  []string
	}{
		{"what is there stays, in any order", nil, []string{"R1.2", "R1.1"}, []string{"R1.2", "R1.1"}},
		{"one that is gone", map[string]int{"R1": 4}, []string{"R1.1", "R1.3"}, []string{"R1.1", "R1.5"}},
		{"a new one", map[string]int{"R1": 4}, []string{"R1.1", "R1.6"}, []string{"R1.1", "R1.6"}},
		{"a new one beside one that is gone", map[string]int{"R1": 4}, []string{"R1.3", "R1.5"}, []string{"R1.6", "R1.5"}},
		{"doubled, missing, wrong", nil, []string{"R1.1", "R1.1", "", "x"}, []string{"R1.1", "R1.3", "R1.4", "R1.5"}},
		{"of a requirement that is gone", nil, []string{"R1.1", "R2.1"}, []string{"R1.1", "R1.3"}},
	} {
		next := Spec{Requirements: []Requirement{{ID: "R1"}}}
		for _, id := range c.ids {
			next.Requirements[0].Scenarios = append(next.Requirements[0].Scenarios, Scenario{ID: id, Of: []Criterion{{"remind", "a"}}})
		}
		before := encoded(t, next)
		got, err := ReplaceSpec(p, old, next, c.known)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		ids := []string{}
		for _, s := range got.Requirements[0].Scenarios {
			ids = append(ids, s.ID)
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, ids, c.want)
		}
		if encoded(t, next) != before {
			t.Errorf("%s: the argument changed", c.name)
		}
	}
}

func TestReplaceSpecDoubledRequirement(t *testing.T) {
	old := Spec{Last: 1, Requirements: []Requirement{carrying("R1", []string{"a"})}}
	next := Spec{Requirements: []Requirement{carrying("R1", []string{"a"}), carrying("R1", []string{"a"}), carrying("", []string{"a"})}}
	got, err := ReplaceSpec(specPlan("a"), old, next, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"R1", "R2", "R3"} {
		if r := got.Requirements[i]; r.ID != id || r.Scenarios[0].ID != id+".1" {
			t.Errorf("requirement %d is %s with %s, want %s", i, r.ID, r.Scenarios[0].ID, id)
		}
	}
}

func TestHashSpec(t *testing.T) {
	a := Spec{Last: 1, Requirements: []Requirement{carrying("R1", []string{"a"})}}
	b := copySpec(a) // empty lists instead of missing ones
	if HashSpec(a) != HashSpec(b) {
		t.Error("a missing list changes the hash")
	}
	b.Requirements[0].Scenarios[0].Then[0] = "something else"
	if HashSpec(a) == HashSpec(b) {
		t.Error("a changed step keeps the hash")
	}
}
