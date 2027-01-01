package loop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// list is one of the lists of an answer.
type list int

const (
	inRequirements list = iota
	inTakeOut
	inParts
	inDecisions
	inNotNeeded
	inTickets
	inQuestions
)

// entry is one entry of an answer: the list in which it stands, and its place there.
type entry struct {
	list list
	at   int
}

// refusals is what Go refused in a run.
type refusals struct {
	left, used int  // changes that were left out, and changes that were taken, of all improvements
	last       int  // how many were left out of the last improvement
	whole      bool // the last improvement was refused as a whole
}

// note counts the changes of an improvement that Go took.
func (r *refusals) note(left, used int) {
	r.left, r.used, r.last = r.left+left, r.used+used, left
}

// sentence says what was refused, or returns "". Without gain the person reads it as the reason why the run ended, so it is
// empty then if nothing of the last improvement was refused.
func (r refusals) sentence(stop string) string {
	switch {
	case r.whole:
		return "Ideamill could not use the last improvement, because it did not fit the rules for a specification."
	case r.left == 0 || stop == session.StopNoGain && r.last == 0:
		return ""
	case r.left == 1:
		return fmt.Sprintf("Ideamill could not use 1 of %d changes, because it did not fit the rules for a specification.", r.left+r.used)
	}
	return fmt.Sprintf("Ideamill could not use %d of %d changes, because they did not fit the rules for a specification.", r.left, r.left+r.used)
}

// remainder is what stays of an answer that was refused.
type remainder struct {
	answer
	next       revision
	left, used int // changes that were left out, and those that are in next
}

// leaveOut takes only what the reasons name out of the answer: a scenario without a criterion, or else the whole entry. It
// puts the rest into the best revision by the same rules as every answer. A careful detail goes with its requirement. ok is false if nothing is left, not even a question, or
// if the rest is refused too. second is nil if the answer could not be read.
func (r *runner) leaveOut(second *answer, q question) (rest remainder, ok bool) {
	if second == nil {
		return remainder{}, false
	}
	a, scenarios, left := r.withoutSourceless(*second)
	c := r.apply(a, q)
	if len(c.reasons) > 0 {
		blamed := []entry{}
		for _, one := range c.blamed {
			if !slices.Contains(blamed, one) {
				blamed = append(blamed, one)
			}
		}
		if len(blamed) == 0 {
			return remainder{}, false
		}
		left += len(blamed)
		for _, one := range blamed {
			if one.list == inRequirements {
				delete(scenarios, one.at) // they count with their requirement
			}
		}
		a = a.without(blamed)
		c = r.apply(a, q)
	}
	// A question changes no revision, but it is something that is left.
	if len(c.reasons) > 0 || same(c.next, r.best) && len(a.Questions) == 0 {
		return remainder{}, false
	}
	for _, n := range scenarios {
		left += n
	}
	return remainder{answer: a, next: c.next, left: left, used: c.used}, true
}

// withoutSourceless returns the answer without the scenarios that name no criterion though they need one, see
// plan.CheckSpec. One that is in the best revision gets its old words back. A new requirement without any other scenario
// goes as a whole and is counted in left. scenarios has how many were left out, by the place of the requirement.
func (r *runner) withoutSourceless(a answer) (_ answer, scenarios map[int]int, left int) {
	gone := map[string]bool{}
	for _, d := range a.TakeOut {
		gone[strings.TrimSpace(d.ID)] = true
	}
	kept := []requirement{}
	scenarios = map[int]int{}
	for _, g := range a.Requirements {
		old, _ := requirementOf(r.best.spec, g.ID)
		if gone[g.ID] || old.Change == plan.Modified || old.Change == plan.Renamed {
			kept = append(kept, g)
			continue
		}
		n := 0
		list := []scenario{}
		for _, s := range g.Scenarios {
			i := slices.IndexFunc(old.Scenarios, func(was plan.Scenario) bool { return s.ID != "" && was.ID == s.ID })
			switch {
			case len(s.Of) > 0 || gone[s.ID] || i >= 0 && len(old.Scenarios[i].Of) == 0:
				list = append(list, s)
				continue
			case i >= 0:
				list = append(list, seenScenario(old.Scenarios[i]))
			}
			n++
		}
		if g.ID == "" && n > 0 && len(list) == 0 {
			left++
			continue
		}
		g.Scenarios = list
		if n > 0 {
			scenarios[len(kept)] = n
		}
		kept = append(kept, g)
	}
	a.Requirements = kept
	return a, scenarios, left
}

// without returns the answer without these entries.
func (a answer) without(entries []entry) answer {
	a.Requirements = leave(a.Requirements, inRequirements, entries)
	a.TakeOut = leave(a.TakeOut, inTakeOut, entries)
	a.Design.Parts = leave(a.Design.Parts, inParts, entries)
	a.Design.Decisions = leave(a.Design.Decisions, inDecisions, entries)
	a.Design.NotNeeded = leave(a.Design.NotNeeded, inNotNeeded, entries)
	a.Tickets = leave(a.Tickets, inTickets, entries)
	a.Questions = leave(a.Questions, inQuestions, entries)
	return a
}

func leave[T any](all []T, in list, entries []entry) []T {
	kept := []T{}
	for i, one := range all {
		if !slices.Contains(entries, entry{in, i}) {
			kept = append(kept, one)
		}
	}
	return kept
}

// requirementEntry returns the entry that made the requirement at this place, if the answer has one.
func (c *change) requirementEntry(at int) []entry {
	if at < 0 || at >= len(c.givenAt) || c.givenAt[at] < 0 {
		return nil
	}
	return []entry{{inRequirements, c.givenAt[at]}}
}

func (c *change) ticketEntries(key string) []entry {
	found := []entry{}
	for i, g := range c.a.Tickets {
		if g.Key == key {
			found = append(found, entry{inTickets, i})
		}
	}
	return found
}

// without returns the entries that took a criterion away: changed requirements that had it before, and what goes away with it.
func (c *change) without(criterion plan.Criterion) []entry {
	had := func(list []plan.Scenario) bool {
		return slices.ContainsFunc(list, func(s plan.Scenario) bool { return slices.Contains(s.Of, criterion) })
	}
	found := []entry{}
	for i, g := range c.a.Requirements {
		if old, _, ok := c.numbered(g.ID); ok && !c.goes(g.ID) && had(old.Scenarios) {
			found = append(found, entry{inRequirements, i})
		}
	}
	for _, d := range c.doubles {
		old, one, _ := c.numbered(d.ID)
		if one != nil {
			old.Scenarios = []plan.Scenario{*one}
		}
		if had(old.Scenarios) {
			found = append(found, entry{inTakeOut, c.outAt[d.ID]})
		}
	}
	return found
}

// entriesAt returns the entries that a problem of form is about. key is the one of a plan.Problem in the specification that
// the answer leads to.
func (c *change) entriesAt(spec plan.Spec, key, text string) []entry {
	if key == plan.DesignKey {
		return c.designEntries(text)
	}
	if found := c.ticketEntries(key); len(found) > 0 {
		return found
	}
	parts := requirementPlace.FindStringSubmatch(key)
	if parts == nil {
		return nil
	}
	named, ok := requirementOf(spec, parts[1])
	if !ok {
		return nil
	}
	// ReplaceSpec keeps the order of the new ones, and only what it adds itself stands behind them.
	fresh := []int{}
	for i, at := range c.givenAt {
		if at >= 0 && c.a.Requirements[at].ID == "" {
			fresh = append(fresh, i)
		}
	}
	twins := []entry{}
	for _, r := range spec.Requirements {
		_, isOld := requirementOf(c.best.spec, r.ID)
		found := []entry{}
		if isOld {
			found = c.returned(r.ID)
		} else if len(fresh) > 0 {
			found, fresh = c.requirementEntry(fresh[0]), fresh[1:]
		}
		if r.ID == named.ID && len(found) > 0 {
			return found
		}
		if strings.EqualFold(oneLine(r.Name), oneLine(named.Name)) {
			twins = append(twins, found...)
		}
	}
	return twins // the one with the problem is as it was, so another one took its name
}

// requirementsNamed returns the entries that return the requirement with this number.
func (c *change) requirementsNamed(id string) []entry {
	found := []entry{}
	for i, g := range c.a.Requirements {
		if g.ID == id {
			found = append(found, entry{inRequirements, i})
		}
	}
	return found
}

// returned returns the entries that change the requirement with this number: the one that returns it, or else those that
// take one of its scenarios out.
func (c *change) returned(id string) []entry {
	found := c.requirementsNamed(id)
	if len(found) > 0 {
		return found
	}
	for _, d := range c.doubles {
		if r, one, _ := c.numbered(d.ID); one != nil && r.ID == id {
			found = append(found, entry{inTakeOut, c.outAt[d.ID]})
		}
	}
	return found
}

// designEntries returns the entries of the design that the text names, or all of them if it names none.
func (c *change) designEntries(text string) []entry {
	named, all := []entry{}, []entry{}
	add := func(in list, at int, name string) {
		all = append(all, entry{in, at})
		if strings.Contains(text, fmt.Sprintf("%q", name)) {
			named = append(named, entry{in, at})
		}
	}
	for i, part := range c.a.Design.Parts {
		add(inParts, i, plan.TopicName(part.Topic))
	}
	for i, one := range c.a.Design.Decisions {
		add(inDecisions, i, strings.TrimSpace(one.What))
	}
	for i, skip := range c.a.Design.NotNeeded {
		add(inNotNeeded, i, plan.TopicName(skip.Topic))
	}
	if len(named) > 0 {
		return named
	}
	return all
}
