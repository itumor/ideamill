package requirements

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// askingForCorrections adds the list corrected to a schema that askingForDetails returned. It is asked for only while there are
// new answers of the person, and an answer without the list is accepted.
var askingForCorrections = strings.NewReplacer(
	`"no_requirement", "details"], "properties": {`, `"no_requirement", "details", "corrected"], "properties": {
"corrected": {"type": "array", "description": "Requirements that exist already and that a statement with new_answer changes; empty if there is none", "items": {
"type": "object", "additionalProperties": false, "required": ["id", "name", "text", "critical", "from", "scenarios"], "properties": {
"id": {"type": "string", "description": "The number of the requirement, such as R2"},
"name": {"type": "string"},
"text": {"type": "string", "description": "One sentence with one SHALL, at most 500 characters"},
"critical": {"type": "boolean"},
"from": {"type": "array", "items": {"type": "integer"}, "description": "Numbers of statements, with the one of the new answer"},
"scenarios": {"type": "array", "description": "All of them", "items": {
"type": "object", "additionalProperties": false, "required": ["id", "name", "given", "when", "then", "of", "test"], "properties": {
"id": {"type": "string", "description": "Empty for a new one"},
"name": {"type": "string"},
"given": {"type": "array", "items": {"type": "string"}},
"when": {"type": "array", "items": {"type": "string"}},
"then": {"type": "array", "items": {"type": "string"}},
"of": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["ticket", "text"], "properties": {
"ticket": {"type": "string"},
"text": {"type": "string", "description": "The criterion, word for word"}}}},
"test": {"type": "string"}}}}}}},`,
).Replace

// correction is a requirement of the answer together with the one that it replaces.
type correction struct {
	old, next plan.Requirement
	problems  []string // what Go finds without looking at the other requirements
}

// hasCorrectable reports whether a new answer can change a requirement of the epic.
func (w *writer) hasCorrectable(epic string) bool {
	return slices.ContainsFunc(w.spec.Requirements, func(r plan.Requirement) bool { return w.isCorrectable(r, epic) })
}

// isCorrectable reports whether the model may word the requirement again because of a new answer: no person worded it, it
// belongs to the epic, and it has a number. One that changes what the repo has needs the specifications of the repo, because
// Go checks it against them, and one that only removes something says nothing that an answer could contradict.
func (w *writer) isCorrectable(r plan.Requirement, epic string) bool {
	return len(w.answers) > 0 && r.ID != "" && r.Epic == epic && !r.Edited &&
		(r.IsNew() || len(w.existing) > 0 && r.Change != plan.Removed)
}

// show adds to what the model sees of a requirement all that it needs to word it again.
func (w *writer) show(one existing, r plan.Requirement, epic string) existing {
	if !w.isCorrectable(r, epic) {
		return one
	}
	one.Correctable, one.Critical, one.Scenarios = true, r.Critical, r.Scenarios
	for _, n := range w.sess.Sources(r.From) {
		if w.isLive(n) {
			one.From = append(one.From, n)
		}
	}
	return one
}

func (w *writer) isLive(number int) bool {
	return slices.ContainsFunc(w.statements, func(s statement) bool { return s.Number == number })
}

// corrections joins the list corrected with the requirements of base, and returns what cannot be joined as reasons.
// Without a new answer nothing was asked, so nothing counts.
func (w *writer) corrections(given []plan.Requirement, base plan.Spec, epic string) ([]correction, []string) {
	list, reasons := []correction{}, []string{}
	if len(w.answers) == 0 {
		return list, reasons
	}
	for _, g := range given {
		g.ID = strings.TrimSpace(g.ID)
		i := slices.IndexFunc(base.Requirements, func(r plan.Requirement) bool { return g.ID != "" && r.ID == g.ID })
		switch {
		case i < 0:
			reasons = append(reasons, fmt.Sprintf("corrected names %q, which is not the id of one of requirements", g.ID))
		case base.Requirements[i].Edited:
			reasons = append(reasons, fmt.Sprintf("corrected names %s, which a person worded: leave it out", g.ID))
		case !w.isCorrectable(base.Requirements[i], epic):
			reasons = append(reasons, fmt.Sprintf("corrected names %s, which is not correctable: leave it out", g.ID))
		case slices.ContainsFunc(list, func(c correction) bool { return c.old.ID == g.ID }):
			reasons = append(reasons, fmt.Sprintf("corrected has %s twice: the first entry counts", g.ID))
		default:
			list = append(list, w.correct(base.Requirements[i], g))
		}
	}
	return list, reasons
}

// correct puts the words of the model into the old requirement. Go keeps its number, its epic, its kind and what it changes in
// the repo.
func (w *writer) correct(old, g plan.Requirement) correction {
	c := correction{old: old, next: old}
	refuse := func(format string, args ...any) { c.problems = append(c.problems, fmt.Sprintf(format, args...)) }
	next := &c.next
	next.Name, next.Text, next.From = oneLine(g.Name), oneLine(g.Text), g.From
	next.Critical = old.Critical || g.Critical || w.isCritical(*next)
	next.Scenarios = []plan.Scenario{}
	for _, s := range g.Scenarios {
		s.Name, s.Test, s.Plain = oneLine(s.Name), oneLine(s.Test), false
		s.Given, s.When, s.Then = steps(s.Given), steps(s.When), steps(s.Then)
		i := slices.IndexFunc(old.Scenarios, func(was plan.Scenario) bool { return was.ID == s.ID })
		if i < 0 {
			s.ID = "" // Go gives the number of a new one
		} else if was := old.Scenarios[i]; was.Plain {
			s.Plain = slices.Equal(steps(was.Given), s.Given) && slices.Equal(steps(was.When), s.When) && slices.Equal(steps(was.Then), s.Then)
		}
		next.Scenarios = append(next.Scenarios, s)
	}
	if !old.IsNew() {
		name := old.Name // the repo knows it by its name
		if old.Change == plan.Renamed {
			next.Name = name
		}
		*next = w.tidyChange(*next, name)
	}

	if !slices.ContainsFunc(w.answers, func(st session.Statement) bool { return slices.Contains(next.From, numberOf(st.ID)) }) {
		refuse("from names no statement with new_answer: correct only what such a statement changes")
	}
	before, after := criteriaIn(old), criteriaIn(*next)
	for _, one := range before {
		if !slices.Contains(after, one) {
			refuse("it lost the criterion %q of the ticket %q: each one stays in of of a scenario", one.Text, one.Ticket)
		}
	}
	for _, one := range after {
		if !slices.Contains(before, one) {
			refuse("it names the criterion %q of the ticket %q, which it did not have: leave it out", one.Text, one.Ticket)
		}
	}
	c.problems = append(c.problems, w.ownProblems(*next, after)...)
	if len(w.existing) > 0 && next.Name != "" && !w.isUnread(*next) {
		c.problems = append(c.problems, openspec.Problems(w.existing, *next)...)
		c.problems = append(c.problems, w.silentChanges(*next)...)
	}
	return c
}

// usableCorrections returns the corrections without a problem, and for the others the reasons. One that has the same name as
// another requirement of its capability is a problem too.
func (w *writer) usableCorrections(base plan.Spec, list []correction) ([]correction, []string) {
	reasons := []string{}
	for {
		numbered, err := plan.ReplaceSpec(plan.Plan{}, w.old, corrected(base, list), w.sess.LastScenarios)
		if err != nil {
			if len(list) > 0 {
				reasons = append(reasons, err.Error())
			}
			return nil, reasons
		}
		problems := plan.CheckSpec(w.plan, numbered)
		good := []correction{}
		for _, c := range list {
			found := slices.Clone(c.problems)
			for _, r := range numbered.Requirements {
				if r.ID != c.old.ID {
					if r.Folder() == c.next.Folder() && strings.EqualFold(oneLine(r.Name), oneLine(c.next.Name)) {
						found = append(found, fmt.Sprintf("the requirement %s has the name %q too", r.ID, r.Name))
					}
					continue
				}
				for _, problem := range problems {
					if problem.Key == r.ID || slices.ContainsFunc(r.Scenarios, func(s plan.Scenario) bool { return s.ID == problem.Key }) {
						found = append(found, problem.Text)
					}
				}
			}
			if len(found) == 0 {
				good = append(good, c)
			}
			for _, text := range found {
				reasons = append(reasons, fmt.Sprintf("corrected requirement %s (%q): %s", c.old.ID, c.next.Name, text))
			}
		}
		if len(good) == len(list) {
			return good, reasons
		}
		list = good // again, because an old name can be back now
	}
}

// corrected returns a copy of the specification with the corrections in place of the old requirements. A scenario that the
// model did not see, because its criteria were open, stays.
func corrected(spec plan.Spec, list []correction) plan.Spec {
	spec.Requirements = slices.Clone(spec.Requirements)
	for i, r := range spec.Requirements {
		for _, c := range list {
			if r.ID != c.old.ID {
				continue
			}
			next := c.next
			next.Scenarios = slices.Clone(next.Scenarios)
			for _, s := range r.Scenarios {
				if !slices.ContainsFunc(c.old.Scenarios, func(was plan.Scenario) bool { return was.ID == s.ID }) {
					next.Scenarios = append(next.Scenarios, s)
				}
			}
			spec.Requirements[i] = next
		}
	}
	return spec
}

// criteriaIn returns the criteria that the requirement carries, each once.
func criteriaIn(r plan.Requirement) []plan.Criterion {
	list := []plan.Criterion{}
	for _, s := range r.Scenarios {
		for _, c := range s.Of {
			if !slices.Contains(list, c) {
				list = append(list, c)
			}
		}
	}
	return list
}

// numberOf returns 7 for S7, and 0 for what is no number of a statement.
func numberOf(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "S"))
	if err != nil {
		return 0
	}
	return n
}
