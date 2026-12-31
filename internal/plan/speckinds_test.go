package plan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCheckSpecKnowsTheKinds(t *testing.T) {
	const criterion = "The limit is 5"
	p := Plan{Epics: []Epic{{Key: "care"}}, Tickets: []Ticket{{Key: "one", Epic: "care", Acceptance: []string{criterion}}}}
	carrier := Scenario{ID: "R1.1", Name: "Carrier", When: []string{"a"}, Then: []string{"b"}, Of: []Criterion{{"one", criterion}}}
	stays := Scenario{ID: "R1.2", Name: "Stays", When: []string{"a"}, Then: []string{"b"}}
	const text = "It SHALL work."
	for _, c := range []struct {
		name string
		r    Requirement
		want string // empty if there is no problem
	}{
		{"modified", Requirement{Change: Modified, Spec: "jobs", Text: text, Scenarios: []Scenario{carrier, stays}}, ""},
		{"renamed", Requirement{Change: Renamed, Spec: "jobs", Was: "Old", Text: text, Scenarios: []Scenario{carrier, stays}}, ""},
		{"removed", Requirement{Change: Removed, Spec: "jobs", Reason: "a", Migration: "b", Scenarios: []Scenario{carrier}}, ""},
		{"added to a capability", Requirement{Change: Added, Spec: "jobs", Text: text, Scenarios: []Scenario{carrier}}, ""},
		{"added without a source", Requirement{Text: text, Scenarios: []Scenario{carrier, stays}}, "names no criterion"},
		{"unknown kind", Requirement{Change: "updated", Spec: "jobs", Text: text, Scenarios: []Scenario{carrier}}, `"updated"`},
		{"no capability", Requirement{Change: Modified, Text: text, Scenarios: []Scenario{carrier}}, "names no capability"},
		{"no reason", Requirement{Change: Removed, Spec: "jobs", Migration: "b", Scenarios: []Scenario{carrier}}, "a reason and a migration"},
		{"no migration", Requirement{Change: Removed, Spec: "jobs", Reason: "a", Scenarios: []Scenario{carrier}}, "a reason and a migration"},
		{"no old name", Requirement{Change: Renamed, Spec: "jobs", Text: text, Scenarios: []Scenario{carrier}}, "old name"},
		{"the same name", Requirement{Change: Renamed, Spec: "jobs", Was: "Name", Text: text, Scenarios: []Scenario{carrier}}, "the new one too"},
		{"an old name without a renaming", Requirement{Change: Modified, Spec: "jobs", Was: "Old", Text: text, Scenarios: []Scenario{carrier}}, "is not renamed"},
	} {
		c.r.ID, c.r.Epic, c.r.Name = "R1", "care", "Name"
		problems := CheckSpec(p, Spec{Last: 1, Requirements: []Requirement{c.r}})
		if c.want == "" && len(problems) > 0 || c.want != "" && (len(problems) != 1 || !strings.Contains(problems[0].Text, c.want)) {
			t.Errorf("%s: got %v, want %q", c.name, problems, c.want)
		}
	}

	// The same requirement of the repo cannot be renamed and changed by two.
	first := Requirement{ID: "R1", Epic: "care", Name: "New", Change: Renamed, Spec: "jobs", Was: "Old", Text: text, Scenarios: []Scenario{carrier}}
	second := Requirement{ID: "R2", Epic: "care", Name: "Old", Change: Modified, Spec: "jobs", Text: text, Scenarios: []Scenario{carrier}}
	second.Scenarios[0].ID = "R2.1"
	first.Scenarios = []Scenario{carrier}
	if problems := CheckSpec(p, Spec{Last: 2, Requirements: []Requirement{first, second}}); len(problems) != 1 || !strings.Contains(problems[0].Text, `"Old"`) {
		t.Errorf("a target twice: %v", problems)
	}
}

func TestRequirementWithoutChangeKeepsItsHash(t *testing.T) {
	data, err := json.Marshal(Requirement{ID: "R1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"change", "spec", "was", "reason", "migration"} {
		if strings.Contains(string(data), `"`+field+`"`) {
			t.Errorf("%s is in %s", field, data)
		}
	}
}
