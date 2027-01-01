package plan

import (
	"slices"
	"testing"
)

// besidePlain returns the plan, its plain requirements, and the same with a worded requirement for the criterion a.
func besidePlain(t *testing.T) (p Plan, old, next Spec) {
	t.Helper()
	p = specPlan("a", "b")
	old = Complete(p, Spec{})
	next = copySpec(old)
	next.Requirements = append(next.Requirements, carrying("", []string{"a"}))
	return p, old, next
}

func replaced(t *testing.T, p Plan, old, next Spec) []string {
	t.Helper()
	got, err := ReplaceSpec(p, old, next, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, r := range got.Requirements {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestReplaceSpecDropsPlainDouble(t *testing.T) {
	p, old, next := besidePlain(t)
	before := encoded(t, next)
	if ids := replaced(t, p, old, next); !slices.Equal(ids, []string{"R2", "R3"}) {
		t.Errorf("got %v, want the plain R2 for b and the worded R3 for a", ids)
	}
	if encoded(t, next) != before {
		t.Error("the argument changed")
	}

	next.Requirements[0].From = []int{4}
	if ids := replaced(t, p, old, next); !slices.Contains(ids, "R1") {
		t.Errorf("got %v, but only R1 has the statement 4", ids)
	}
	next.Requirements[2].From = []int{4}
	if ids := replaced(t, p, old, next); slices.Contains(ids, "R1") {
		t.Errorf("got %v, but R3 has the statement 4 too", ids)
	}
	next.Requirements[0].Scenarios[0].Of = append(next.Requirements[0].Scenarios[0].Of, Criterion{"remind", "b"})
	next.Requirements = slices.Delete(next.Requirements, 1, 2)
	if ids := replaced(t, p, old, next); !slices.Contains(ids, "R1") {
		t.Errorf("got %v, but no worded one has the criterion b", ids)
	}
}

func TestReplaceSpecKeepsEditedPlainDouble(t *testing.T) {
	p, old, next := besidePlain(t)
	next.Requirements[0].Edited = true
	if ids := replaced(t, p, old, next); !slices.Equal(ids, []string{"R1", "R2", "R3"}) {
		t.Errorf("got %v, want all of them", ids)
	}
	// A page can leave the mark out. The server puts it back later.
	p, old, next = besidePlain(t)
	old.Requirements[0].Edited = true
	if ids := replaced(t, p, old, next); !slices.Contains(ids, "R1") {
		t.Errorf("got %v, but R1 was corrected before", ids)
	}
}
