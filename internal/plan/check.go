package plan

import (
	"fmt"
	"strings"
)

// minAcceptance is the number of acceptance criteria that every ticket needs.
const minAcceptance = 2

// Input holds the parts of the brief that a plan is checked against.
type Input struct {
	InScope    []string // brief.in_scope
	OpenPoints []string // what only a person can decide; see session.Brief.OpenPoints
}

// Problem is one reason why a plan does not hold together.
type Problem struct {
	Key  string `json:"key"` // milestone, epic or ticket; empty if it concerns the whole plan
	Text string `json:"text"`
}

// Check returns all problems of the plan, always in the same order: keys, epics, tickets, circles, scope, open points.
// The plan holds together if there are none.
func Check(plan Plan, input Input) []Problem {
	var problems []Problem
	add := func(key, format string, args ...any) {
		problems = append(problems, Problem{Key: key, Text: fmt.Sprintf(format, args...)})
	}

	usedBy := map[string]string{} // key -> the kind of its first use
	checkKey := func(kind string, index int, key string) {
		if key == "" {
			add(key, "%s number %d has no key", kind, index+1)
			return
		}
		if !wellFormed(key) {
			add(key, "the %s key %q may only have small letters, digits and hyphens", kind, key)
		}
		if first, ok := usedBy[key]; ok {
			add(key, "the %s key %q is already in use (%s)", kind, key, first)
			return
		}
		usedBy[key] = kind
	}
	milestones := map[string]bool{}
	for i, m := range plan.Milestones {
		checkKey("milestone", i, m.Key)
		milestones[m.Key] = true
	}
	epics := map[string]bool{}
	for i, e := range plan.Epics {
		checkKey("epic", i, e.Key)
		epics[e.Key] = true
	}
	tickets := map[string]bool{}
	filled := map[string]bool{} // epics that have a ticket
	for i, t := range plan.Tickets {
		checkKey("ticket", i, t.Key)
		tickets[t.Key] = true
		filled[t.Epic] = true
	}

	for _, e := range plan.Epics {
		if e.Milestone == "" {
			add(e.Key, "the epic has no milestone")
		} else if !milestones[e.Milestone] {
			add(e.Key, "the epic names the milestone %q, which does not exist", e.Milestone)
		}
		if !filled[e.Key] {
			add(e.Key, "the epic has no ticket")
		}
	}

	inScope := map[string]bool{}
	for _, item := range input.InScope {
		inScope[item] = true
	}
	covered := map[string]bool{}
	for _, t := range plan.Tickets {
		if t.Epic == "" {
			add(t.Key, "the ticket has no epic")
		} else if !epics[t.Epic] {
			add(t.Key, "the ticket names the epic %q, which does not exist", t.Epic)
		}
		if strings.TrimSpace(t.Goal) == "" {
			add(t.Key, "the ticket has no goal")
		}
		if countFilled(t.Build) == 0 {
			add(t.Key, "the ticket has nothing to build")
		}
		if n := countFilled(t.Acceptance); n < minAcceptance {
			add(t.Key, "the ticket needs at least %d acceptance criteria and has %d", minAcceptance, n)
		}
		for _, key := range t.After {
			if key == "" || !tickets[key] {
				add(t.Key, "the ticket waits for %q, which is not a ticket of the plan", key)
			}
		}
		for _, item := range t.Covers {
			if !inScope[item] {
				add(t.Key, "the ticket covers %q, which is not in the scope", item)
			}
			covered[item] = true
		}
	}

	for _, circle := range circles(plan.Tickets) {
		add(circle[0], "%s", circleText(circle))
	}

	for _, item := range input.InScope {
		if !covered[item] {
			add("", "no ticket covers %q of the scope", item)
			covered[item] = true // an item that is listed twice is one problem
		}
	}

	asked := map[string]bool{}
	for _, t := range plan.Tickets {
		for _, question := range t.Open {
			asked[question] = true
		}
	}
	for _, point := range input.OpenPoints {
		if !asked[point] {
			add("", "no ticket has the open point %q in open: write it there word for word, in each ticket that depends on it", point)
			asked[point] = true // the same for a point that is listed twice
		}
	}
	return problems
}

// wellFormed reports whether the key has only small letters, digits and hyphens.
func wellFormed(key string) bool {
	return key != "" && strings.Trim(key, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// countFilled counts the items that are more than white space.
func countFilled(items []string) int {
	n := 0
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			n++
		}
	}
	return n
}
