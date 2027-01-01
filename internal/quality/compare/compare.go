// Package compare says what became different from one revision of a specification to another: the points, the findings and
// the requirements. It compares by numbers and places, so something that was only reworded is not taken for something new.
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

// Reports compares two revisions, a being the one before b.
func Reports(a, b session.Report) Difference {
	return Difference{
		Before: a.Score, After: b.Score, Change: b.Score - a.Score,
		Categories:   categories(a.Categories, b.Categories),
		Findings:     findings(a.Findings, b.Findings),
		Requirements: requirements(a.Spec.Requirements, b.Spec.Requirements),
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
