package requirements

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// maxOffered is the size of the existing requirements in one question, in bytes of JSON.
const maxOffered = 60_000

//go:embed existing.md
var existingRules string

// offered is a requirement of the repo as the model gets it.
type offered struct {
	Spec string `json:"spec"` // folder of the capability
	session.ExistingRequirement
}

// changeSchema is schema with the fields for a change of an existing requirement.
var changeSchema = strings.NewReplacer(
	`"from", "scenarios"]`, `"from", "scenarios", "change", "spec", "was", "reason", "migration"]`,
	`"scenarios": {"type": "array", "items": {`, `"change": {"type": "string", "enum": ["added", "modified", "removed", "renamed"]},
"spec": {"type": "string", "description": "The spec of the existing requirement, copied exactly; empty for a new behavior of its own"},
"was": {"type": "string", "description": "The old name of a renamed requirement, copied exactly, otherwise empty"},
"reason": {"type": "string", "description": "Why it is removed, or which scenarios go away and why, otherwise empty"},
"migration": {"type": "string", "description": "Of a removed requirement: what people do instead, otherwise empty"},
"scenarios": {"type": "array", "items": {`,
).Replace(schema)

// specsOf returns the specifications of the present repo. Those of a private repo go to the model only while a person
// allows it, as its evidence.
func specsOf(sess *session.Session) []session.Capability {
	code := sess.Code[sess.Repo]
	if code.Private && !code.Allowed {
		return nil
	}
	return code.Specs
}

// offer returns the existing requirements for the question about one epic, those that share the most words with it
// first, as many as there is room for. One that a requirement in base changes already is not offered again.
func (w *writer) offer(epic plan.Epic, tickets []plan.Ticket, base plan.Spec) []offered {
	taken := map[string]bool{}
	for _, r := range base.Requirements {
		if !r.IsNew() {
			taken[r.Folder()+"\n"+r.Target()] = true
		}
	}
	about := map[string]bool{}
	texts := []string{epic.Key, epic.Title, epic.Goal}
	for _, t := range tickets {
		texts = append(append(texts, t.Title, t.Goal), t.Acceptance...)
	}
	for _, word := range wordsOf(texts...) {
		about[word] = true
	}

	type candidate struct {
		offered
		fits int
	}
	var list []candidate
	for _, c := range w.existing {
		for _, r := range c.Requirements {
			if taken[c.Name+"\n"+r.Name] {
				continue
			}
			texts := []string{c.Name, r.Name, r.Text}
			for _, s := range r.Scenarios {
				texts = append(append(append(texts, s.Name, s.Text), s.When...), s.Then...)
			}
			one := candidate{offered: offered{c.Name, r}}
			for _, word := range wordsOf(texts...) {
				if about[word] {
					one.fits++
				}
			}
			list = append(list, one)
		}
	}
	slices.SortStableFunc(list, func(a, b candidate) int { return cmp.Compare(b.fits, a.fits) })
	var out []offered
	left := maxOffered
	for _, one := range list {
		data, err := json.Marshal(one.offered)
		if err != nil || len(data) > left {
			continue
		}
		left -= len(data)
		out = append(out, one.offered)
	}
	return out
}

// wordsOf returns the words with at least four letters, each once and in small letters.
func wordsOf(texts ...string) []string {
	words := strings.FieldsFunc(strings.ToLower(strings.Join(texts, " ")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	words = slices.DeleteFunc(words, func(s string) bool { return utf8.RuneCountInString(s) < 4 })
	slices.Sort(words)
	return slices.Compact(words)
}

// tidyChange completes what an answer says about an existing requirement. The model leaves out what stays, and Go
// copies it, so that no word of it changes by accident. name is the one of the answer with all its spaces.
func (w *writer) tidyChange(r plan.Requirement, name string) plan.Requirement {
	r.Change, r.Spec, r.Was = strings.TrimSpace(r.Change), strings.TrimSpace(r.Spec), strings.TrimSpace(r.Was)
	r.Reason, r.Migration = oneLine(r.Reason), oneLine(r.Migration)
	if len(w.existing) == 0 { // the model was not asked for a change
		r.Change, r.Spec, r.Was, r.Reason, r.Migration = "", "", "", "", ""
		return r
	}
	if r.IsNew() {
		r.Change, r.Was, r.Reason, r.Migration = "", "", "", "" // nothing was there before
		return r
	}
	if r.Change != plan.Renamed {
		r.Name = strings.TrimSpace(name) // it has to be exactly the one that exists
		if r.Was == r.Name {
			r.Was = ""
		}
	}
	old, ok := openspec.Target(w.existing, r)
	if !ok {
		return r // the check says so
	}
	if r.Text == "" {
		r.Text = old.Text
	}
	r.Text = openspec.OldText(old, r.Text) // with its paragraphs and lists
	if r.Change == plan.Removed {
		return r
	}
	used := map[int]bool{}
	for i := range r.Scenarios {
		s := &r.Scenarios[i]
		if len(s.Given)+len(s.When)+len(s.Then) > 0 {
			continue
		}
		for j, was := range old.Scenarios {
			if !used[j] && oneLine(was.Name) == s.Name {
				s.Given, s.When, s.Then = steps(was.Given), steps(was.When), steps(was.Then)
				used[j] = true
				break
			}
		}
	}
	return r
}

// isUnread reports whether r is a new requirement of its own epic, and nobody knows what the repo says about a capability
// with this name. The model cannot change that, so its words are kept. The export refuses it and says why.
func (w *writer) isUnread(r plan.Requirement) bool {
	return r.IsNew() && r.Folder() == r.Epic &&
		slices.ContainsFunc(w.existing, func(c session.Capability) bool { return c.Name == r.Epic && c.Unread != "" })
}

// silentChanges finds scenarios of a changed requirement that say something new without a criterion.
func (w *writer) silentChanges(r plan.Requirement) []string {
	old, ok := openspec.Target(w.existing, r)
	if !ok || r.Change == plan.Removed {
		return nil
	}
	var out []string
	for _, s := range r.Scenarios {
		stays := slices.ContainsFunc(old.Scenarios, func(was session.ExistingScenario) bool {
			return oneLine(was.Name) == s.Name && (was.Text != "" || // only the model can write its steps
				slices.Equal(steps(was.Given), s.Given) && slices.Equal(steps(was.When), s.When) && slices.Equal(steps(was.Then), s.Then))
		})
		if len(s.Of) == 0 && !stays {
			out = append(out, fmt.Sprintf("the scenario %q is not as it stands in the repo and names no criterion: copy its name and leave its steps empty, or name the criterion", s.Name))
		}
	}
	return out
}
