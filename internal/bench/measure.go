package bench

import (
	"slices"
	"strings"
	"unicode"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
)

// measure computes everything but the calls and the time.
func measure(c Case, made product) Result {
	result := newResult(c)
	m := &result.Measures

	carried := carriedInFiles(made)
	criteria, kept := 0, 0
	for _, t := range made.plan.Tickets {
		for _, criterion := range t.Acceptance {
			if strings.TrimSpace(criterion) == "" {
				continue
			}
			criteria++
			if carried[plan.Criterion{Ticket: t.Key, Text: criterion}] || inFiles(made.files, t.Epic, criterion) {
				kept++
			}
		}
	}
	m.CriteriaKept = share(kept, criteria)

	m.WithTicket, m.WithTest = traced(made.plan, made.spec)

	var requirements, questions []text
	for _, r := range made.spec.Requirements {
		requirements = append(requirements, requirementText(r))
	}
	for _, q := range made.questions {
		questions = append(questions, textOf(q.Title, q.Text))
	}
	var found [][]string
	found, result.Missing = sorted(c.Expect, requirements)
	m.Expected = share(len(found), len(c.Expect))
	result.Forbidden, _ = sorted(c.Forbid, requirements)
	m.Forbidden = share(len(result.Forbidden), len(c.Forbid))
	found, result.NotAsked = sorted(c.MustAsk, questions)
	m.Asked = share(len(found), len(c.MustAsk))

	valid := made.filesErr == nil
	m.OpenSpec = &valid
	if !valid {
		result.OpenSpecError = made.filesErr.Error()
	}
	return result
}

// share returns nil if there is nothing of which a part could be counted.
func share(count, of int) *Share {
	if of == 0 {
		return nil
	}
	return &Share{Count: count, Of: of}
}

// inFiles reports whether a requirement in the spec.md of the epic has the whole criterion.
func inFiles(files []openspec.File, epic, criterion string) bool {
	want := textOf(criterion)
	for _, f := range files {
		if !strings.HasSuffix(f.Name, "/specs/"+epic+"/spec.md") {
			continue
		}
		for i, requirement := range strings.Split(f.Text, "\n### Requirement:") {
			// The files write < as &lt; where HTML could start.
			if i > 0 && strings.Contains(string(textOf(strings.ReplaceAll(requirement, "&lt;", "<"))), string(want)) {
				return true
			}
		}
	}
	return false
}

// carriedInFiles returns the criteria that a scenario carries whose requirement stands with its number in a spec.md.
// Plain scenarios do not count: Go wrote them, so they do not show that somebody worded the criterion.
func carriedInFiles(made product) map[plan.Criterion]bool {
	lines := map[string]bool{}
	for _, f := range made.files {
		if !strings.HasSuffix(f.Name, "/spec.md") {
			continue
		}
		for i, requirement := range strings.Split(f.Text, "\n### Requirement:") {
			if i == 0 {
				continue // what stands before the first requirement
			}
			for line := range strings.Lines(requirement) {
				lines[strings.TrimSpace(line)] = true
			}
		}
	}
	carried := map[plan.Criterion]bool{}
	for _, r := range made.spec.Requirements {
		if !lines["<!-- "+r.ID+" -->"] {
			continue
		}
		for _, s := range r.Scenarios {
			if s.Plain {
				continue
			}
			for _, c := range s.Of {
				carried[c] = true
			}
		}
	}
	return carried
}

// traced counts the requirements that lead to a ticket of the plan, and those that say how they are tested. Go
// cannot write a test into a scenario, so the second is unknown while Go wrote all of them.
func traced(p plan.Plan, spec plan.Spec) (ticket, test *Share) {
	tickets := map[string]bool{}
	for _, t := range p.Tickets {
		tickets[t.Key] = true
	}
	withTicket, withTest, written := 0, 0, false
	for _, r := range spec.Requirements {
		if slices.ContainsFunc(r.Scenarios, func(s plan.Scenario) bool {
			return slices.ContainsFunc(s.Of, func(c plan.Criterion) bool { return tickets[c.Ticket] })
		}) {
			withTicket++
		}
		if slices.ContainsFunc(r.Scenarios, func(s plan.Scenario) bool { return strings.TrimSpace(s.Test) != "" }) {
			withTest++
		}
		written = written || slices.ContainsFunc(r.Scenarios, func(s plan.Scenario) bool { return !s.Plain })
	}
	ticket = share(withTicket, len(spec.Requirements))
	if written {
		test = share(withTest, len(spec.Requirements))
	}
	return ticket, test
}

func requirementText(r plan.Requirement) text {
	parts := []string{r.Name, r.Text}
	for _, s := range r.Scenarios {
		parts = append(parts, s.Name)
		parts = slices.Concat(parts, s.Given, s.When, s.Then)
	}
	return textOf(parts...)
}

// sorted separates the groups that one of the texts has from the others. Neither list is nil.
func sorted(groups [][]string, texts []text) (found, missing [][]string) {
	found, missing = [][]string{}, [][]string{}
	for _, group := range groups {
		if slices.ContainsFunc(texts, func(t text) bool { return t.has(group) }) {
			found = append(found, group)
		} else {
			missing = append(missing, group)
		}
	}
	return found, missing
}

// text is a text in small letters without punctuation, with one space around each word.
type text string

func textOf(parts ...string) text {
	words := strings.FieldsFunc(strings.ToLower(strings.Join(parts, " ")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
	return text(" " + strings.Join(words, " ") + " ")
}

// has reports whether the text has every word or phrase of the group. The last word of each may go on, so "archiv"
// finds "archive" and "archived", but "chive" does not.
func (t text) has(group []string) bool {
	for _, phrase := range group {
		if !strings.Contains(string(t), strings.TrimSuffix(string(textOf(phrase)), " ")) {
			return false
		}
	}
	return true
}
