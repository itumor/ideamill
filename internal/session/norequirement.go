package session

import (
	"maps"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
)

// NoRequirement says why a decision needs no requirement: it is not about what the program does. It belongs to the text
// that the decision had then.
type NoRequirement struct {
	Text   string `json:"text"`   // of the statement
	Reason string `json:"reason"` // one sentence of the model
	Needed bool   `json:"needed"` // a person said that it needs a requirement all the same; the model cannot change that
}

// WithoutRequirement returns the reasons of the decisions that need no requirement, by the number of the statement. An entry
// counts only for a decision in the brief that still has the same text, that no requirement of spec names, and of which
// no person said that it needs one.
func (s *Session) WithoutRequirement(spec plan.Spec) map[string]string {
	named := namedBy(s.FollowSpec(spec))
	reasons := map[string]string{}
	for id, entry := range s.NoRequirement {
		if s.fits(id, entry) && !entry.Needed && !named[id] {
			reasons[id] = entry.Reason
		}
	}
	return reasons
}

// NoteNoRequirement stores what the model says about decisions, by the number of the statement. It leaves out an entry
// that does not fit its statement, and one for a decision of which a person said that it needs a requirement.
func (s *Session) NoteNoRequirement(entries map[string]NoRequirement) {
	all := maps.Clone(s.NoRequirement)
	if all == nil {
		all = map[string]NoRequirement{}
	}
	for id, entry := range entries {
		if s.fits(id, entry) && !s.NeedsRequirement(id) {
			entry.Needed = false
			all[id] = entry
		}
	}
	s.NoRequirement = all
}

// NeedsRequirement reports whether a person said that the decision, as it is worded now, needs a requirement.
func (s *Session) NeedsRequirement(id string) bool {
	entry, ok := s.NoRequirement[id]
	return ok && entry.Needed && s.fits(id, entry)
}

// RequireRequirement takes the entry of the decision away for good. It reports false if there is none.
func (s *Session) RequireRequirement(id string) bool {
	entry, ok := s.NoRequirement[id]
	if !ok || !s.fits(id, entry) {
		return false
	}
	entry.Needed = true
	s.NoRequirement[id] = entry
	return true
}

// fits reports whether the entry has a reason and is about a decision in the brief with the same text.
func (s *Session) fits(id string, entry NoRequirement) bool {
	st, ok := s.Statements[id]
	return ok && !st.Gone && st.Kind == KindDecision && SameText(st.Text, entry.Text) && strings.TrimSpace(entry.Reason) != ""
}

// keepNoRequirement drops the entries that do not count any more: those that do not fit their statement, and those that a
// requirement of the present plan names. The word of a person stays as long as the text does.
func (s *Session) keepNoRequirement() {
	named := map[string]bool{}
	if s.Plan != nil {
		named = namedBy(s.FollowSpec(s.Specs[plan.Hash(*s.Plan)]))
	}
	kept := maps.Clone(s.NoRequirement)
	maps.DeleteFunc(kept, func(id string, entry NoRequirement) bool {
		return !s.fits(id, entry) || named[id] && !entry.Needed
	})
	s.NoRequirement = kept
}

// namedBy returns the numbers of the statements that a requirement names as its source.
func namedBy(spec plan.Spec) map[string]bool {
	named := map[string]bool{}
	for _, r := range spec.Requirements {
		for _, n := range r.From {
			named[idPrefix+strconv.Itoa(n)] = true
		}
	}
	return named
}
