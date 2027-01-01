package compare

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func requirement(id, text string) plan.Requirement {
	return plan.Requirement{ID: id, Epic: "e", Name: "Name of " + id, Kind: "functional", Text: text}
}

func with(list ...plan.Requirement) session.Report {
	return session.Report{Spec: plan.Spec{Requirements: list}}
}

func TestRewordedRequirementIsChanged(t *testing.T) {
	got := Reports(with(requirement("R1", "The system SHALL list plants.")), with(requirement("R1", "Each plant SHALL stand in a list."))).Requirements
	if len(got.Added) != 0 || len(got.Removed) != 0 || len(got.Changed) != 1 {
		t.Fatalf("got %+v", got)
	}
	one := got.Changed[0]
	if one.ID != "R1" || one.Before.Text != "The system SHALL list plants." || one.After.Text != "Each plant SHALL stand in a list." || !slices.Equal(one.Parts, []string{"text"}) {
		t.Errorf("changed %+v", one)
	}
}

func TestRequirementsByNumber(t *testing.T) {
	edited, scenario := requirement("R2", "same"), requirement("R4", "same")
	edited.Edited, edited.From = true, []int{} // neither is another requirement
	scenario.Scenarios = []plan.Scenario{{ID: "R4.1", Name: "New"}}
	got := Reports(
		with(requirement("R1", "the same words"), requirement("R2", "same"), requirement("R4", "same")),
		with(edited, requirement("R3", "the same words"), scenario),
	).Requirements
	if len(got.Removed) != 1 || got.Removed[0].ID != "R1" || len(got.Added) != 1 || got.Added[0].ID != "R3" {
		t.Errorf("equal words hide another number: %+v", got)
	}
	if len(got.Changed) != 1 || got.Changed[0].ID != "R4" || !slices.Equal(got.Changed[0].Parts, []string{"scenarios"}) {
		t.Errorf("changed %+v", got.Changed)
	}
}

func TestFindingsGoneNewAndStill(t *testing.T) {
	finding := func(category, place, wrong string, lost int) session.ReportFinding {
		return session.ReportFinding{Category: category, Severity: "major", Place: place, Wrong: wrong, Lost: lost}
	}
	words := func(list []session.ReportFinding) []string {
		out := []string{}
		for _, f := range list {
			out = append(out, f.Wrong)
		}
		return out
	}
	got := Reports(session.Report{Findings: []session.ReportFinding{
		finding("scope", "S1", "said in one way", 4),
		finding("design", "Design", "repaired", 4),
		finding("trace", "R1", "first", 4), finding("trace", "R1", "second", 4),
	}}, session.Report{Findings: []session.ReportFinding{
		finding("scope", "S1", "said in another way", 4),
		finding("intent", "Design", "another category", 4),
		finding("trace", "R1", "second", 0),
	}}).Findings
	if gone := words(got.Gone); !slices.Equal(gone, []string{"repaired", "first"}) {
		t.Errorf("gone %q", gone)
	}
	if added := words(got.New); !slices.Equal(added, []string{"another category"}) {
		t.Errorf("new %q", added)
	}
	if still := words(got.Still); !slices.Equal(still, []string{"said in another way", "second"}) {
		t.Errorf("still %q", still)
	}
}

func TestPointsOfCategories(t *testing.T) {
	got := Reports(
		session.Report{Score: 80, Categories: []session.CategoryPoints{{Name: "intent", Points: 6, Of: 10, Counted: true}, {Name: "old", Points: 2, Of: 2, Counted: true}}},
		session.Report{Score: 77, Categories: []session.CategoryPoints{{Name: "repository", Points: 3, Of: 5, Counted: true}, {Name: "intent", Points: 10, Of: 10, Counted: true}}},
	)
	if got.Before != 80 || got.After != 77 || got.Change != -3 {
		t.Errorf("score %+v", got)
	}
	changes := map[string]int{}
	for _, c := range got.Categories {
		changes[c.Name] = c.Change
	}
	if len(got.Categories) != 3 || changes["repository"] != 3 || changes["intent"] != 4 || changes["old"] != -2 {
		t.Errorf("categories %+v", got.Categories)
	}
	if got.Categories[0].Before.Counted {
		t.Error("a category that was not there counts")
	}
}
