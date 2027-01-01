package session

import (
	"maps"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
)

// Detail says why a requirement that nobody asked for is no gap: it is only a careful detail that protects a confirmed
// statement. It belongs to the text that the requirement had then.
type Detail struct {
	Text      string `json:"text"`      // of the requirement
	Statement string `json:"statement"` // number of the confirmed statement that it protects: S1
	Reason    string `json:"reason"`    // one sentence of the model
	Refused   bool   `json:"refused"`   // a person said that nobody needs it; the model cannot change that
}

// CarefulDetails returns the entries that count for spec, by the number of the requirement. An entry counts only for a
// requirement without a source that still has the same text, with a reason, for a confirmed statement in the brief, and if no
// person refused it.
func (s *Session) CarefulDetails(spec plan.Spec) map[string]Detail {
	counting := map[string]Detail{}
	for _, r := range spec.Requirements {
		if entry, ok := s.Details[r.ID]; ok && s.protects(r, entry) && !s.RefusedDetail(r) {
			counting[r.ID] = entry
		}
	}
	return counting
}

// DetailsWith returns what Details becomes with spec and with what the model says about its requirements, by their number.
// It leaves out every entry that does not count for spec, old or new. What a person refused stays. The session stays as it is.
func (s *Session) DetailsWith(spec plan.Spec, entries map[string]Detail) map[string]Detail {
	next := *s
	next.Details = maps.Clone(s.Details)
	if next.Details == nil {
		next.Details = map[string]Detail{}
	}
	for _, r := range spec.Requirements {
		if entry, ok := entries[r.ID]; ok && s.protects(r, entry) && !s.RefusedDetail(r) {
			entry.Refused = false
			next.Details[r.ID] = entry
		}
	}
	counting := next.CarefulDetails(spec)
	maps.DeleteFunc(next.Details, func(id string, entry Detail) bool {
		_, ok := counting[id]
		return !ok && !entry.Refused
	})
	return next.Details
}

// NoteDetails stores what the model says about requirements of the present plan, see DetailsWith.
func (s *Session) NoteDetails(entries map[string]Detail) {
	s.Details = s.DetailsWith(s.presentSpec(), entries)
}

// RefusedDetail reports whether a person said that nobody needs the requirement. That holds for its number, also with other
// words, and for its words, also with another number, because a requirement that is written again gets a new one.
func (s *Session) RefusedDetail(r plan.Requirement) bool {
	if r.ID != "" && s.Details[r.ID].Refused {
		return true
	}
	for _, entry := range s.Details {
		if entry.Refused && SameText(entry.Text, r.Text) {
			return true
		}
	}
	return false
}

// RefuseDetail takes the entry of the requirement away for good. It reports false if there is none that counts.
func (s *Session) RefuseDetail(id string) bool {
	entry, ok := s.CarefulDetails(s.presentSpec())[id]
	if !ok {
		return false
	}
	entry.Refused = true
	s.Details[id] = entry
	return true
}

// protects reports whether the entry has a reason and a confirmed statement, and is about this requirement without a source.
func (s *Session) protects(r plan.Requirement, entry Detail) bool {
	st, ok := s.Statements[entry.Statement]
	return ok && !st.Gone && st.Confirmed && len(r.From) == 0 && SameText(r.Text, entry.Text) && strings.TrimSpace(entry.Reason) != ""
}

// presentSpec returns the specification of the present plan, which is empty if there is none.
func (s *Session) presentSpec() plan.Spec {
	if s.Plan == nil {
		return plan.Spec{}
	}
	return s.Specs[plan.Hash(*s.Plan)]
}
