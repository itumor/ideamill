package plan

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// highestNumber is far above what a plan needs and far below what requirementNumber reads, so
// that a typed number cannot use up the ones that Go still has to give.
const highestNumber = 1_000_000

// ErrSpecNumber means that a specification has a number that is too high to go on from.
var ErrSpecNumber = errors.New("the number of a requirement is too high")

// MoveSpec returns the specification for a plan that was changed. References to criteria that the
// plan does not have go away, then requirements without any criterion, and Complete adds what is
// new. Numbers stay. It changes neither the plan nor the specification that it gets.
func MoveSpec(plan Plan, spec Spec) Spec {
	criteria := map[Criterion]bool{}
	for _, t := range plan.Tickets {
		for _, text := range t.Acceptance {
			if strings.TrimSpace(text) != "" {
				criteria[Criterion{t.Key, text}] = true
			}
		}
	}
	moved := copySpec(spec)
	moved.Last = highest(spec) // before the requirement with the highest number can go away
	moved.Requirements = slices.DeleteFunc(moved.Requirements, func(r Requirement) bool {
		sourced := false
		for i := range r.Scenarios {
			s := &r.Scenarios[i]
			s.Of = slices.DeleteFunc(s.Of, func(c Criterion) bool { return !criteria[c] })
			sourced = sourced || len(s.Of) > 0
		}
		return !sourced
	})
	return copySpec(Complete(plan, moved))
}

// ReplaceSpec returns the specification that a person wrote in place of old, completed for the
// plan. Last never falls below a number that was given. A requirement that comes with the number
// of one that is gone gets a new number. It changes none of its arguments.
func ReplaceSpec(plan Plan, old, next Spec) (Spec, error) {
	given := highest(old)
	last := max(given, highest(next))
	if last > max(given, highestNumber) {
		return Spec{}, fmt.Errorf("%w: %d", ErrSpecNumber, last)
	}
	present := map[string]bool{}
	for _, r := range old.Requirements {
		present[r.ID] = true
	}
	next = copySpec(next)
	next.Last = last
	for i := range next.Requirements {
		r := &next.Requirements[i]
		if n, ok := requirementNumber(r.ID); !ok || n > given || present[r.ID] {
			continue
		}
		next.Last++
		id := fmt.Sprintf("R%d", next.Last)
		for j := range r.Scenarios {
			if number, ok := strings.CutPrefix(r.Scenarios[j].ID, r.ID+"."); ok {
				r.Scenarios[j].ID = id + "." + number
			}
		}
		r.ID = id
	}
	return copySpec(Complete(plan, next)), nil
}

// highest returns the highest number that the specification knows of.
func highest(spec Spec) int {
	last := max(spec.Last, 0)
	for _, r := range spec.Requirements {
		if n, ok := requirementNumber(r.ID); ok {
			last = max(last, n)
		}
	}
	return last
}

// copySpec shares no list with the specification that it gets, and has an empty list for each
// missing one.
func copySpec(spec Spec) Spec {
	spec.Requirements = append([]Requirement{}, spec.Requirements...)
	for i := range spec.Requirements {
		r := &spec.Requirements[i]
		r.From = append([]int{}, r.From...)
		r.Scenarios = append([]Scenario{}, r.Scenarios...)
		for j := range r.Scenarios {
			s := &r.Scenarios[j]
			s.Given = append([]string{}, s.Given...)
			s.When = append([]string{}, s.When...)
			s.Then = append([]string{}, s.Then...)
			s.Of = append([]Criterion{}, s.Of...)
		}
	}
	return spec
}
