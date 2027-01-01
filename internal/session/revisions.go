package session

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/plan"
)

// maxRevisions is how many revisions stay in a session.
const maxRevisions = 20

// Why improving a specification stopped.
const (
	StopPassed    = "passed"    // the threshold is reached and no mandatory check fails
	StopLimit     = "limit"     // all rounds were used
	StopNoGain    = "no_gain"   // the last round brought nothing better
	StopQuestions = "questions" // only a person can go on
	StopPerson    = "stopped"   // the person stopped it
	StopFailed    = "failed"    // the model gave no answer
)

// Revision is the best specification that one run of improving found.
type Revision struct {
	Time   time.Time      `json:"time"`
	Plan   string         `json:"plan_sha256"` // the plan that the specification belongs to
	Spec   plan.Spec      `json:"spec"`
	Report RevisionReport `json:"report"`
	Stop   string         `json:"stop"`   // one of the reasons above
	Rounds int            `json:"rounds"` // improvements that were tried
	Calls  int            `json:"calls"`  // calls of the model

	// Asked has every question that improving ever put to the person in this session, so that none comes again. Open is
	// how many of them nobody had answered when the revision was stored.
	Asked []Asked `json:"asked"`
	Open  int     `json:"open"`

	// Answered means that the person had answered one of them and stopped the run before a review looked at the answer, so
	// that the next run still has to.
	Answered bool `json:"answered"`
}

// RevisionReport is how good the revision was.
type RevisionReport struct {
	Score     int      `json:"score"`
	Threshold int      `json:"threshold"`
	Failed    []string `json:"failed"` // names of the mandatory checks that failed
}

// Asked is a question that improving put to the person, with what it was about.
type Asked struct {
	Text  string `json:"text"`
	Place string `json:"place"`
	Quote string `json:"quote"`
	About string `json:"about"` // what is wrong there; it tells findings without a quote apart
}

// LatestRevision returns the newest revision, if there is one.
func (s *Session) LatestRevision() (Revision, bool) {
	keys := s.revisionsByAge()
	if len(keys) == 0 {
		return Revision{}, false
	}
	return s.Revisions[keys[0]], true
}

// revisionsByAge returns the keys of the revisions, the newest first.
func (s *Session) revisionsByAge() []string {
	return slices.SortedFunc(maps.Keys(s.Revisions), func(a, b string) int {
		return cmp.Or(s.Revisions[b].Time.Compare(s.Revisions[a].Time), cmp.Compare(a, b))
	})
}

// keepNewestRevisions drops the oldest ones above the limit, and what was refused in a run whose revision is gone.
func (s *Session) keepNewestRevisions() {
	keys := s.revisionsByAge()
	for _, key := range keys[min(len(keys), maxRevisions):] {
		delete(s.Revisions, key)
	}
	maps.DeleteFunc(s.Refused, func(key, _ string) bool {
		_, ok := s.Revisions[key]
		return !ok
	})
}

// NoteDesign remembers each entry of the design that a person words in another way than it is in old. It reports whether
// there is one. The next design need not be stored yet: what the person wrote before is kept as long as it stands in old
// or in another specification of the session, so a next design that is refused takes nothing away.
func (s *Session) NoteDesign(old, next *plan.Design) bool {
	noted := false
	before := designEntries(old)
	standing := []map[string]string{before}
	for _, spec := range s.Specs {
		standing = append(standing, designEntries(spec.Design))
	}
	for name, text := range designEntries(next) {
		if was, ok := before[name]; ok && was == text {
			continue
		}
		if s.DesignEdits == nil {
			s.DesignEdits = map[string][]string{}
		}
		texts := []string{text}
		for _, kept := range s.DesignEdits[name] {
			stands := slices.ContainsFunc(standing, func(d map[string]string) bool {
				is, ok := d[name]
				return ok && is == kept
			})
			if kept != text && stands {
				texts = append(texts, kept)
			}
		}
		s.DesignEdits[name] = texts
		noted = true
	}
	return noted
}

// PartCorrected reports whether the text of this part of the design is the one that a person wrote.
func (s *Session) PartCorrected(part plan.DesignPart) bool {
	return s.corrected(&plan.Design{Parts: []plan.DesignPart{part}})
}

// DecisionCorrected is PartCorrected for a decision of the design.
func (s *Session) DecisionCorrected(one plan.DesignDecision) bool {
	return s.corrected(&plan.Design{Decisions: []plan.DesignDecision{one}})
}

// SkipCorrected is PartCorrected for a topic that does not apply.
func (s *Session) SkipCorrected(skip plan.DesignSkip) bool {
	return s.corrected(&plan.Design{NotNeeded: []plan.DesignSkip{skip}})
}

func (s *Session) corrected(one *plan.Design) bool {
	for name, text := range designEntries(one) {
		if slices.Contains(s.DesignEdits[name], text) {
			return true
		}
	}
	return false
}

// designEntries returns the words of a design by the name of the entry.
func designEntries(d *plan.Design) map[string]string {
	entries := map[string]string{}
	if d == nil {
		return entries
	}
	for _, part := range d.Parts {
		entries["part "+part.Topic] = part.Text
	}
	for _, one := range d.Decisions {
		entries["decision "+one.What] = strings.Join(append([]string{one.Why}, one.Alternatives...), "\n")
	}
	for _, skip := range d.NotNeeded {
		entries["not needed "+skip.Topic] = skip.Why
	}
	return entries
}
