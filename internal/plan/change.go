package plan

import (
	"errors"
	"fmt"
	"slices"
)

// Kinds of a Change.
const (
	ChangeAdd     = "add"      // a new ticket
	ChangeTicket  = "change"   // another text for a ticket
	ChangeTakeOut = "take_out" // a ticket goes away
	ChangeSplit   = "split"    // a ticket becomes several; the first part keeps the key
)

// Change is one proposal for one ticket. A person takes it over or leaves it.
type Change struct {
	Kind    string   `json:"kind"`
	Key     string   `json:"key"`     // the ticket of the plan that it is about; empty for a new one
	Tickets []Ticket `json:"tickets"` // the new or changed ticket, the parts of a split, or none
	Drops   []string `json:"drops"`   // items of brief.in_scope that are not wanted any more, word for word
	Quote   string   `json:"quote"`   // words of the instruction that name the ticket
}

// Apply returns the plan after the changes and the items that leave the scope. p stays as it is, and so does each
// ticket that no change concerns. used are keys that no new ticket may have, such as those of issues.
//
// An item leaves the scope only when no ticket covers it any more, because a person can take over one change and leave
// another. For the same reason a changed ticket does not wait for tickets that are not in the new plan. Epics and
// milestones that become empty go away. The error names every change that does not fit the plan.
func Apply(p Plan, scope, used []string, changes []Change) (Plan, []string, error) {
	byKey, err := fit(p, scope, used, changes)
	if err != nil {
		return Plan{}, nil, err
	}

	next := p
	next.Tickets = []Ticket{}
	for _, t := range p.Tickets {
		if c, ok := byKey[t.Key]; ok {
			for _, given := range c.Tickets {
				given.After = waitForParts(given.After, t, byKey)
				next.Tickets = append(next.Tickets, given)
			}
			continue
		}
		t.After = without(waitForParts(t.After, t, byKey), func(key string) bool { return byKey[key].Kind == ChangeTakeOut })
		next.Tickets = append(next.Tickets, t)
	}
	for _, c := range changes {
		if c.Kind == ChangeAdd {
			next.Tickets = append(next.Tickets, c.Tickets...)
		}
	}

	given := map[string]bool{}
	for _, c := range changes {
		for _, t := range c.Tickets {
			given[t.Key] = true
		}
	}
	exists := map[string]bool{}
	covered := map[string]bool{}
	for _, t := range next.Tickets {
		exists[t.Key] = true
		for _, item := range t.Covers {
			covered[item] = true
		}
	}
	for i := range next.Tickets {
		if t := &next.Tickets[i]; given[t.Key] {
			t.After = without(t.After, func(key string) bool { return !exists[key] })
		}
	}

	next.Epics, next.Milestones = withoutEmptied(p, next.Tickets)
	var dropped []string
	for _, c := range changes {
		for _, item := range c.Drops {
			if !covered[item] && !slices.Contains(dropped, item) {
				dropped = append(dropped, item)
			}
		}
	}
	return next, dropped, nil
}

// fit checks each change against the plan and returns those that concern a ticket of it, by key.
func fit(p Plan, scope, used []string, changes []Change) (map[string]Change, error) {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	count := map[string]int{}
	taken := map[string]bool{}
	for _, key := range used {
		taken[key] = true
	}
	for _, m := range p.Milestones {
		taken[m.Key] = true
	}
	for _, e := range p.Epics {
		taken[e.Key] = true
	}
	for _, t := range p.Tickets {
		count[t.Key]++
		taken[t.Key] = true
	}
	checkNew := func(key string) {
		if !wellFormed(key) {
			refuse("the key %q of a new ticket must have small letters, digits and hyphens only", key)
		} else if taken[key] {
			refuse("the key %q of a new ticket is already in use: choose another one", key)
		}
		taken[key] = true
	}

	byKey := map[string]Change{}
	for i, c := range changes {
		for _, item := range c.Drops {
			if !slices.Contains(scope, item) {
				refuse("change number %d drops %q, which is not in the scope", i+1, item)
			}
		}
		if c.Kind == ChangeAdd {
			if len(c.Tickets) != 1 {
				refuse("change number %d adds %d tickets: give exactly one", i+1, len(c.Tickets))
				continue
			}
			if c.Key != "" && c.Key != c.Tickets[0].Key {
				refuse("change number %d adds a ticket and names another one, %q: leave its key empty", i+1, c.Key)
			}
			checkNew(c.Tickets[0].Key)
			continue
		}

		switch {
		case count[c.Key] == 0:
			refuse("change number %d names the ticket %q, which is not in the plan", i+1, c.Key)
			continue
		case count[c.Key] > 1:
			refuse("change number %d names the ticket %q, but %d tickets have this key", i+1, c.Key, count[c.Key])
			continue
		}
		if _, ok := byKey[c.Key]; ok {
			refuse("the ticket %q has more than one change: give only one", c.Key)
			continue
		}
		byKey[c.Key] = c
		switch c.Kind {
		case ChangeTicket:
			if len(c.Tickets) != 1 || c.Tickets[0].Key != c.Key {
				refuse("the change of the ticket %q must hold exactly this ticket with the same key", c.Key)
			}
		case ChangeTakeOut:
			if len(c.Tickets) != 0 {
				refuse("the ticket %q is taken out, so the change must hold no ticket", c.Key)
			}
		case ChangeSplit:
			if len(c.Tickets) < 2 || c.Tickets[0].Key != c.Key {
				refuse("the split of the ticket %q must hold at least two tickets, and the first one keeps the key", c.Key)
				continue
			}
			for _, part := range c.Tickets[1:] {
				checkNew(part.Key)
			}
		default:
			refuse("change number %d has the unknown kind %q: use add, change, take_out or split", i+1, c.Kind)
		}
	}
	return byKey, errors.Join(broken...)
}

// waitForParts returns after with all parts of each split ticket for which old waited already.
func waitForParts(after []string, old Ticket, byKey map[string]Change) []string {
	out := slices.Clone(after)
	for _, key := range after {
		c := byKey[key]
		if c.Kind != ChangeSplit || key == old.Key || !slices.Contains(old.After, key) {
			continue
		}
		for _, part := range c.Tickets {
			if !slices.Contains(out, part.Key) {
				out = append(out, part.Key)
			}
		}
	}
	return out
}

// without returns a new list without the keys that are gone.
func without(keys []string, gone func(string) bool) []string {
	return slices.DeleteFunc(slices.Clone(keys), gone)
}

// withoutEmptied leaves out the epics that lost their last ticket, and the milestones that lost their last epic by it.
// What was empty before stays, because only a person can say what it is for.
func withoutEmptied(p Plan, tickets []Ticket) ([]Epic, []Milestone) {
	had, has := map[string]bool{}, map[string]bool{}
	for _, t := range p.Tickets {
		had[t.Epic] = true
	}
	for _, t := range tickets {
		has[t.Epic] = true
	}
	epics := slices.DeleteFunc(slices.Clone(p.Epics), func(e Epic) bool { return had[e.Key] && !has[e.Key] })

	had, has = map[string]bool{}, map[string]bool{}
	for _, e := range p.Epics {
		had[e.Milestone] = true
	}
	for _, e := range epics {
		has[e.Milestone] = true
	}
	return epics, slices.DeleteFunc(slices.Clone(p.Milestones), func(m Milestone) bool { return had[m.Key] && !has[m.Key] })
}
