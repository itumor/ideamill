// Package compare says what became different from one revision of a specification to another: the points, the findings,
// the requirements and the technical design. It compares by numbers and places, so something that was only reworded is not
// taken for something new.
package compare

import (
	"slices"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// Difference is what changed from the first revision to the second one. No list is nil.
type Difference struct {
	Before       int          `json:"before"` // the score of the first one
	After        int          `json:"after"`
	Change       int          `json:"change"` // points gained, or lost if it is below 0
	Categories   []Category   `json:"categories"`
	Findings     Findings     `json:"findings"`
	Requirements Requirements `json:"requirements"`
	Design       Design       `json:"design"`
}

// Category is what one category got in both revisions. One that a revision does not know is not counted there.
type Category struct {
	Name   string                 `json:"name"`
	Before session.CategoryPoints `json:"before"`
	After  session.CategoryPoints `json:"after"`
	Change int                    `json:"change"`
}

// Findings has the findings of both revisions.
type Findings struct {
	Gone  []session.ReportFinding `json:"gone"`
	New   []session.ReportFinding `json:"new"`
	Still []session.ReportFinding `json:"still"` // as the second revision has them
}

// Requirements has those that are not equal in both revisions.
type Requirements struct {
	Added   []plan.Requirement `json:"added"`
	Changed []Changed          `json:"changed"`
	Removed []plan.Requirement `json:"removed"`
}

// Changed is a requirement that has the same number in both revisions, and something else that is different.
type Changed struct {
	ID     string           `json:"id"`
	Parts  []string         `json:"parts"` // what is different, by the names of the fields in JSON
	Before plan.Requirement `json:"before"`
	After  plan.Requirement `json:"after"`
}

// The kinds of an entry of a design.
const (
	KindPart      = "part"
	KindDecision  = "decision"
	KindNotNeeded = "not_needed" // a topic that does not apply
)

// Design has the entries of the technical design that are not equal in both revisions.
type Design struct {
	Added   []DesignEntry  `json:"added"`
	Changed []DesignChange `json:"changed"`
	Removed []DesignEntry  `json:"removed"`
}

// DesignEntry is a part, a decision or a topic that does not apply. What its kind does not have is empty.
type DesignEntry struct {
	Kind         string   `json:"kind"`
	Topic        string   `json:"topic"` // empty for a decision
	Text         string   `json:"text"`  // of a part, or what was decided
	Why          string   `json:"why"`
	Alternatives []string `json:"alternatives"`
	Evidence     []string `json:"evidence"`
}

// DesignChange is an entry that both revisions have, with different words.
type DesignChange struct {
	Kind   string      `json:"kind"`
	Parts  []string    `json:"parts"` // what is different, by the names of the fields in JSON
	Before DesignEntry `json:"before"`
	After  DesignEntry `json:"after"`
}

// Reports compares two revisions, a being the one before b.
func Reports(a, b session.Report) Difference {
	return Difference{
		Before: a.Score, After: b.Score, Change: b.Score - a.Score,
		Categories:   categories(a.Categories, b.Categories),
		Findings:     findings(a.Findings, b.Findings),
		Requirements: requirements(a.Spec.Requirements, b.Spec.Requirements),
		Design:       design(a.Spec.Design, b.Spec.Design),
	}
}

// categories has those of b in their order, and then those that only a has.
func categories(a, b []session.CategoryPoints) []Category {
	out := []Category{}
	at := func(list []session.CategoryPoints, name string) session.CategoryPoints {
		if i := slices.IndexFunc(list, func(c session.CategoryPoints) bool { return c.Name == name }); i >= 0 {
			return list[i]
		}
		return session.CategoryPoints{Name: name}
	}
	seen := map[string]bool{}
	for _, c := range slices.Concat(b, a) {
		if seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		before, after := at(a, c.Name), at(b, c.Name)
		out = append(out, Category{Name: c.Name, Before: before, After: after, Change: after.Points - before.Points})
	}
	return out
}

// findings pairs those of the same category at the same place, because a model words the same gap in another way each time.
// Equal ones are paired first, so that of several at one place the right one is gone.
func findings(a, b []session.ReportFinding) Findings {
	type spot struct{ category, place string }
	of := func(f session.ReportFinding) spot { return spot{f.Category, f.Place} }
	oldPaired, newPaired := make([]bool, len(a)), make([]bool, len(b))
	pair := func(fits func(x, y session.ReportFinding) bool) {
		for j, y := range b {
			for i, x := range a {
				if !newPaired[j] && !oldPaired[i] && fits(x, y) {
					oldPaired[i], newPaired[j] = true, true
				}
			}
		}
	}
	pair(func(x, y session.ReportFinding) bool {
		x.Lost, y.Lost = 0, 0 // the points depend on the other findings
		return x == y
	})
	pair(func(x, y session.ReportFinding) bool { return of(x) == of(y) })

	out := Findings{Gone: []session.ReportFinding{}, New: []session.ReportFinding{}, Still: []session.ReportFinding{}}
	for i, x := range a {
		if !oldPaired[i] {
			out.Gone = append(out.Gone, x)
		}
	}
	for j, y := range b {
		if newPaired[j] {
			out.Still = append(out.Still, y)
		} else {
			out.New = append(out.New, y)
		}
	}
	return out
}

// numbered finds a requirement by its number. A specification with a problem can have a number twice; nth tells them apart.
type numbered struct {
	id  string
	nth int
}

func byNumber(list []plan.Requirement) ([]numbered, map[numbered]plan.Requirement) {
	keys, found, times := []numbered{}, map[numbered]plan.Requirement{}, map[string]int{}
	for _, r := range list {
		key := numbered{r.ID, times[r.ID]}
		times[r.ID]++
		keys, found[key] = append(keys, key), r
	}
	return keys, found
}

func requirements(a, b []plan.Requirement) Requirements {
	out := Requirements{Added: []plan.Requirement{}, Changed: []Changed{}, Removed: []plan.Requirement{}}
	oldKeys, before := byNumber(a)
	newKeys, after := byNumber(b)
	for _, key := range newKeys {
		old, ok := before[key]
		switch now := after[key]; {
		case !ok:
			out.Added = append(out.Added, now)
		case !equal(old, now):
			out.Changed = append(out.Changed, Changed{ID: key.id, Parts: changedParts(old, now), Before: old, After: now})
		}
	}
	for _, key := range oldKeys {
		if _, ok := after[key]; !ok {
			out.Removed = append(out.Removed, before[key])
		}
	}
	return out
}

// changedParts compares one field after the other.
func changedParts(a, b plan.Requirement) []string {
	parts := []string{}
	for _, field := range []struct {
		name string
		only func(r plan.Requirement) plan.Requirement
	}{
		{"name", func(r plan.Requirement) plan.Requirement { return plan.Requirement{Name: r.Name} }},
		{"text", func(r plan.Requirement) plan.Requirement { return plan.Requirement{Text: r.Text} }},
		{"scenarios", func(r plan.Requirement) plan.Requirement { return plan.Requirement{Scenarios: r.Scenarios} }},
		{"from", func(r plan.Requirement) plan.Requirement { return plan.Requirement{From: r.From} }},
		{"kind", func(r plan.Requirement) plan.Requirement { return plan.Requirement{Kind: r.Kind} }},
		{"critical", func(r plan.Requirement) plan.Requirement { return plan.Requirement{Critical: r.Critical} }},
		{"epic", func(r plan.Requirement) plan.Requirement { return plan.Requirement{Epic: r.Epic} }},
		{"change", func(r plan.Requirement) plan.Requirement {
			return plan.Requirement{Change: r.Change, Spec: r.Spec, Was: r.Was, Reason: r.Reason, Migration: r.Migration}
		}},
	} {
		if !equal(field.only(a), field.only(b)) {
			parts = append(parts, field.name)
		}
	}
	return parts
}

// equal takes a missing list for an empty one. Who wrote a requirement is no part of what it says.
func equal(a, b plan.Requirement) bool {
	a.Edited, b.Edited = false, false
	hash := func(r plan.Requirement) string { return plan.HashSpec(plan.Spec{Requirements: []plan.Requirement{r}}) }
	return hash(a) == hash(b)
}

// entriesOf lists the parts, the decisions and the topics that do not apply. Without a design there are none. The depth is
// left out: it follows from the plan and the requirements.
func entriesOf(d *plan.Design) []DesignEntry {
	if d == nil {
		return nil
	}
	list := func(of []string) []string { return append([]string{}, of...) } // never nil
	var out []DesignEntry
	for _, p := range d.Parts {
		out = append(out, DesignEntry{Kind: KindPart, Topic: p.Topic, Text: p.Text, Alternatives: list(nil), Evidence: list(p.Evidence)})
	}
	for _, one := range d.Decisions {
		out = append(out, DesignEntry{Kind: KindDecision, Text: one.What, Why: one.Why, Alternatives: list(one.Alternatives), Evidence: list(one.Evidence)})
	}
	for _, skip := range d.NotNeeded {
		out = append(out, DesignEntry{Kind: KindNotNeeded, Topic: skip.Topic, Why: skip.Why, Alternatives: list(nil), Evidence: list(nil)})
	}
	return out
}

// design pairs parts and topics by their topic. A decision has no number, so it is paired by what was decided, then by its
// reason, then by its alternatives. If as many decisions are left in both, they are the same ones in other words, in order.
func design(a, b *plan.Design) Design {
	old, now := entriesOf(a), entriesOf(b)
	oldPaired, partner := make([]bool, len(old)), make([]int, len(now))
	for j := range partner {
		partner[j] = -1
	}
	pair := func(fits func(x, y DesignEntry) bool) {
		for j, y := range now {
			for i, x := range old {
				if partner[j] < 0 && !oldPaired[i] && x.Kind == y.Kind && fits(x, y) {
					oldPaired[i], partner[j] = true, i
				}
			}
		}
	}
	isDecision := func(e DesignEntry) bool { return e.Kind == KindDecision }
	pair(func(x, y DesignEntry) bool { return len(designParts(x, y)) == 0 && x.Topic == y.Topic })
	pair(func(x, y DesignEntry) bool { return !isDecision(y) && x.Topic == y.Topic })
	pair(func(x, y DesignEntry) bool { return isDecision(y) && x.Text == y.Text })
	pair(func(x, y DesignEntry) bool { return isDecision(y) && y.Why != "" && x.Why == y.Why })
	pair(func(x, y DesignEntry) bool {
		return isDecision(y) && len(y.Alternatives) > 0 && slices.Equal(x.Alternatives, y.Alternatives)
	})
	left := 0
	for j, y := range now {
		if isDecision(y) && partner[j] < 0 {
			left++
		}
	}
	for i, x := range old {
		if isDecision(x) && !oldPaired[i] {
			left--
		}
	}
	if left == 0 {
		pair(func(_, y DesignEntry) bool { return isDecision(y) })
	}

	out := Design{Added: []DesignEntry{}, Changed: []DesignChange{}, Removed: []DesignEntry{}}
	for j, y := range now {
		if partner[j] < 0 {
			out.Added = append(out.Added, y)
		} else if x := old[partner[j]]; len(designParts(x, y)) > 0 {
			out.Changed = append(out.Changed, DesignChange{Kind: y.Kind, Parts: designParts(x, y), Before: x, After: y})
		}
	}
	for i, x := range old {
		if !oldPaired[i] {
			out.Removed = append(out.Removed, x)
		}
	}
	return out
}

// designParts names the fields that are different in two entries of the same kind and topic.
func designParts(a, b DesignEntry) []string {
	parts := []string{}
	for _, field := range []struct {
		name string
		same bool
	}{
		{"text", a.Text == b.Text},
		{"why", a.Why == b.Why},
		{"alternatives", slices.Equal(a.Alternatives, b.Alternatives)},
		{"evidence", slices.Equal(a.Evidence, b.Evidence)},
	} {
		if !field.same {
			parts = append(parts, field.name)
		}
	}
	return parts
}
