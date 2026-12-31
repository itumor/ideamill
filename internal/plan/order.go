package plan

import (
	"fmt"
	"slices"
	"strings"
)

// Order returns the tickets in waves. The tickets of a wave can be built side by side: everything they wait for
// is in an earlier wave. Inside a wave they keep the order of the plan.
// A key that is used twice, an unknown key in `after` and a circle are errors.
func Order(plan Plan) ([][]Ticket, error) {
	known := map[string]bool{}
	for _, t := range plan.Tickets {
		if known[t.Key] {
			return nil, fmt.Errorf("order tickets: the key %q is used twice", t.Key)
		}
		known[t.Key] = true
	}
	for _, t := range plan.Tickets {
		for _, key := range t.After {
			if !known[key] {
				return nil, fmt.Errorf("order tickets: %q waits for %q, which is not a ticket of the plan", t.Key, key)
			}
		}
	}

	var waves [][]Ticket
	done := map[string]bool{} // tickets of earlier waves
	rest := plan.Tickets
	for len(rest) > 0 {
		var wave, later []Ticket
		for _, t := range rest {
			if slices.ContainsFunc(t.After, func(key string) bool { return !done[key] }) {
				later = append(later, t)
			} else {
				wave = append(wave, t)
			}
		}
		if len(wave) == 0 {
			var texts []string
			for _, circle := range circles(rest) {
				texts = append(texts, circleText(circle))
			}
			return nil, fmt.Errorf("order tickets: %s", strings.Join(texts, "; "))
		}
		for _, t := range wave {
			done[t.Key] = true
		}
		waves = append(waves, wave)
		rest = later
	}
	return waves, nil
}

// circleText names every ticket of a circle.
func circleText(keys []string) string {
	if len(keys) == 1 {
		return fmt.Sprintf("the ticket %s waits for itself", keys[0])
	}
	return "these tickets wait for each other in a circle: " + strings.Join(keys, ", ")
}

// circles returns the groups of tickets that wait for each other, directly or through others. Circles that share
// a ticket are one group. The keys of a group and the groups themselves are in the order of the plan.
// Unknown keys in `after` are skipped, and tickets with the same key count as one.
func circles(tickets []Ticket) [][]string {
	after := map[string][]string{}
	position := map[string]int{}
	for i, t := range tickets {
		if _, ok := position[t.Key]; !ok {
			position[t.Key] = i
		}
		after[t.Key] = append(after[t.Key], t.After...)
	}

	// Tarjan's algorithm for strongly connected components.
	var found [][]string
	var stack []string
	number := map[string]int{} // order of the first visit, from 1
	low := map[string]int{}    // smallest number that can be reached
	onStack := map[string]bool{}
	var visit func(key string)
	visit = func(key string) {
		number[key] = len(number) + 1
		low[key] = number[key]
		stack = append(stack, key)
		onStack[key] = true
		for _, next := range after[key] {
			if _, ok := position[next]; !ok {
				continue
			}
			if number[next] == 0 {
				visit(next)
				low[key] = min(low[key], low[next])
			} else if onStack[next] {
				low[key] = min(low[key], number[next])
			}
		}
		if low[key] != number[key] {
			return
		}
		start := slices.Index(stack, key)
		group := slices.Clone(stack[start:])
		stack = stack[:start]
		for _, member := range group {
			onStack[member] = false
		}
		if len(group) > 1 || slices.Contains(after[key], key) {
			slices.SortFunc(group, func(a, b string) int { return position[a] - position[b] })
			found = append(found, group)
		}
	}
	for _, t := range tickets {
		if number[t.Key] == 0 {
			visit(t.Key)
		}
	}
	slices.SortFunc(found, func(a, b []string) int { return position[a[0]] - position[b[0]] })
	return found
}
