package session

import (
	"maps"
	"slices"

	"github.com/itumor/ideamill/internal/plan"
)

// States of a technical assumption.
const (
	CheckConfirmed = "confirmed" // the code says the same
	CheckRefuted   = "refuted"   // the code says something else
	CheckUnknown   = "unknown"   // nobody knows
)

// Check is what the code says about a technical assumption.
type Check struct {
	State    string  `json:"state"`    // confirmed, refuted, unknown
	Evidence []Proof `json:"evidence"` // empty only if the state is unknown
	Critical bool    `json:"critical"` // a ticket of high risk or a critical requirement rests on it
}

// Proof is a quote of the code on which a Check rests. Go found it word for word in the file.
type Proof struct {
	Repo  string `json:"repo"`   // owner/name
	File  string `json:"file"`   // path in the repo
	Line  int    `json:"line"`   // where the quote starts, counted from 1
	Quote string `json:"quote"`  // word for word
	Says  string `json:"says"`   // what it says about the assumption
	Hash  string `json:"sha256"` // of the whole text of the file as it was read
}

// Assumptions returns the assumptions that are in the brief now, by number.
func (s *Session) Assumptions() []Statement {
	live := []Statement{}
	for _, id := range sortedIDs(s.Statements) {
		if st := s.Statements[id]; st.Kind == KindAssumption && !st.Gone {
			live = append(live, st)
		}
	}
	return live
}

// DropChanged makes each check unknown that rests on a file of repo whose text is another one now. hashes has the
// SHA-256 of the present texts by path. A file that is not there is gone.
func (s *Session) DropChanged(repo string, hashes map[string]string) {
	s.forget(func(p Proof) bool {
		hash, ok := hashes[p.File]
		return p.Repo == repo && (!ok || hash != p.Hash)
	})
}

// RaiseCritical marks the checks on which a critical requirement rests, or one with a scenario of a ticket of high
// risk. It takes no mark away, because the model can have named a ticket for it.
func (s *Session) RaiseCritical(p plan.Plan, spec plan.Spec) {
	high := map[string]bool{}
	for _, t := range p.Tickets {
		high[t.Key] = t.Risk == "high"
	}
	critical := map[int]bool{} // numbers of statements
	for _, r := range spec.Requirements {
		matters := r.Critical || slices.ContainsFunc(r.Scenarios, func(one plan.Scenario) bool {
			return slices.ContainsFunc(one.Of, func(c plan.Criterion) bool { return high[c.Ticket] })
		})
		for _, n := range r.From {
			critical[n] = critical[n] || matters
		}
	}
	checks := maps.Clone(s.Checks)
	for id, check := range checks {
		check.Critical = check.Critical || critical[number(id)]
		checks[id] = check
	}
	s.Checks = checks
}

// forget makes each check unknown that has a proof which does not hold any more.
func (s *Session) forget(lapsed func(Proof) bool) {
	checks := maps.Clone(s.Checks)
	for id, check := range checks {
		if check.Evidence == nil || slices.ContainsFunc(check.Evidence, lapsed) {
			check.State, check.Evidence = CheckUnknown, []Proof{}
			checks[id] = check
		}
	}
	s.Checks = checks
}

// keepChecks drops the checks of statements that are gone or have other words than in old.
func (s *Session) keepChecks(old map[string]Statement) {
	checks := maps.Clone(s.Checks)
	maps.DeleteFunc(checks, func(id string, _ Check) bool {
		now, ok := s.Statements[id]
		before, known := old[id]
		return !ok || now.Gone || now.Kind != KindAssumption || known && !SameText(before.Text, now.Text)
	})
	s.Checks = checks
}
