package plan

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// highestNumber is far above what a plan needs and far below what requirementNumber reads, so
// that a typed number cannot use up the ones that Go still has to give.
const highestNumber = 1_000_000

// ErrSpecNumber means that a specification has a number that is too high to go on from,
// of a requirement or of a scenario.
var ErrSpecNumber = errors.New("a number of the specification is too high")

// MoveSpec returns the specification for a plan that was changed. References to criteria that the
// plan does not have go away, then requirements without any criterion, and Complete adds what is
// new. Numbers stay, and so does the design, with the depth that the changed plan needs, and the sizes of the tickets that
// are still there. It changes neither the plan nor the specification that it gets.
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
	moved = settle(plan, Complete(plan, moved))
	keepSizes(plan, moved.Sizes)
	return moved
}

// ReplaceSpec returns the specification that a person wrote in place of old, completed for the
// plan. Last never falls below a number that was given. A requirement or a scenario gets a new
// number if its own is missing, wrong or doubled, or belonged to one that is gone. The design gets the
// depth that DepthOf chooses. lastScenarios is
// what LastScenarios returned for the specifications before. A plain requirement goes away if worded ones carry all
// of it, see dropPlainDoubles. It changes none of its arguments.
func ReplaceSpec(plan Plan, old, next Spec, lastScenarios map[string]int) (Spec, error) {
	given := highest(old)
	last := max(given, highest(next))
	if last > max(given, highestNumber) {
		return Spec{}, fmt.Errorf("%w: %d", ErrSpecNumber, last)
	}
	lastScenarios = LastScenarios(lastScenarios, old)
	present := map[string]bool{}
	for _, r := range old.Requirements {
		present[r.ID] = true
		for _, s := range r.Scenarios {
			present[s.ID] = true
		}
	}
	next = copySpec(next)
	next.Last = last
	taken := map[string]bool{}
	for i := range next.Requirements {
		r := &next.Requirements[i]
		if n, ok := requirementNumber(r.ID); !ok || taken[r.ID] || n <= given && !present[r.ID] {
			next.Last++
			r.ID = fmt.Sprintf("R%d", next.Last)
		}
		taken[r.ID] = true
		if err := numberScenarios(r, lastScenarios[r.ID], present); err != nil {
			return Spec{}, err
		}
	}
	dropPlainDoubles(old, &next)
	next = settle(plan, Complete(plan, next))
	keepSizes(plan, next.Sizes)
	return next, nil
}

// dropPlainDoubles takes out each requirement that Go wrote and nobody corrected, if worded ones carry all of its criteria
// and statements. A mark of a person in old counts too, because next can come without it.
func dropPlainDoubles(old Spec, next *Spec) {
	edited := map[string]bool{}
	for _, r := range old.Requirements {
		edited[r.ID] = r.Edited
	}
	worded := func(s Scenario) bool { return !s.Plain }
	criteria, statements := map[Criterion]bool{}, map[int]bool{}
	for _, r := range next.Requirements {
		if !slices.ContainsFunc(r.Scenarios, worded) {
			continue
		}
		for _, n := range r.From {
			statements[n] = true
		}
		for _, s := range r.Scenarios {
			for _, c := range s.Of {
				criteria[c] = criteria[c] || worded(s)
			}
		}
	}
	next.Requirements = slices.DeleteFunc(next.Requirements, func(r Requirement) bool {
		if r.Edited || edited[r.ID] || !r.IsNew() || slices.ContainsFunc(r.Scenarios, worded) {
			return false
		}
		carries := false
		for _, s := range r.Scenarios {
			for _, c := range s.Of {
				if !criteria[c] {
					return false
				}
				carries = true
			}
		}
		return carries && !slices.ContainsFunc(r.From, func(n int) bool { return !statements[n] })
	})
}

// numberScenarios gives a new number to each scenario of r that cannot keep its own. given is the
// highest number that a scenario of r ever had, and present has those that are still there.
func numberScenarios(r *Requirement, given int, present map[string]bool) error {
	last := max(given, highestScenario(*r))
	if last > max(given, highestNumber) {
		return fmt.Errorf("%w: %s.%d", ErrSpecNumber, r.ID, last)
	}
	taken := map[string]bool{}
	for i := range r.Scenarios {
		s := &r.Scenarios[i]
		if n, ok := scenarioNumberOf(r.ID, s.ID); !ok || taken[s.ID] || n <= given && !present[s.ID] {
			last++
			s.ID = fmt.Sprintf("%s.%d", r.ID, last)
		}
		taken[s.ID] = true
	}
	return nil
}

// LastScenarios returns the highest number that a scenario of each requirement ever had: what is
// known already, together with the specification. It changes neither of them.
func LastScenarios(known map[string]int, spec Spec) map[string]int {
	last := map[string]int{}
	for id, n := range known {
		last[id] = n
	}
	for _, r := range spec.Requirements {
		if n := highestScenario(r); n > last[r.ID] {
			last[r.ID] = n
		}
	}
	return last
}

func highestScenario(r Requirement) int {
	last := 0
	for _, s := range r.Scenarios {
		if n, ok := scenarioNumberOf(r.ID, s.ID); ok {
			last = max(last, n)
		}
	}
	return last
}

// scenarioNumberOf returns 2 for R1.2 of the requirement R1, and false for everything else.
func scenarioNumberOf(requirement, id string) (int, bool) {
	number, ok := strings.CutPrefix(id, requirement+".")
	if !ok {
		return 0, false
	}
	return requirementNumber("R" + number) // the same digits, with the same limit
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
	spec.Design = copyDesign(spec.Design)
	spec.Sizes = maps.Clone(spec.Sizes)
	return spec
}

// keepSizes takes out what is no size, and the sizes of tickets that the plan does not have.
func keepSizes(plan Plan, sizes map[string]string) {
	maps.DeleteFunc(sizes, func(key, size string) bool {
		return !IsSize(size) || !slices.ContainsFunc(plan.Tickets, func(t Ticket) bool { return t.Key == key })
	})
}
