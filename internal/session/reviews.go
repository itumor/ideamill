package session

import "github.com/itumor/ideamill/internal/plan"

// Review is what the independent reviewer found in one specification.
type Review struct {
	// Plan is the plan that the specification belonged to. The specification can stay equal when the plan changes, and
	// the findings are about both.
	Plan     string          `json:"plan_sha256"`
	Findings []ReviewFinding `json:"findings"` // never nil once it was stored
}

// ReviewFinding is one gap or one contradiction with the words that prove it. Go found Quote and Against word for word
// in what the reviewer got. All other texts are those of a model.
type ReviewFinding struct {
	Category string `json:"category"` // one of quality.Categories
	Severity string `json:"severity"` // blocker, major, minor
	Place    string `json:"place"`    // a number such as S1, R1 or R1.1, the key of a ticket, a file, or a part such as Design
	Quote    string `json:"quote"`
	Against  string `json:"against,omitempty"` // the second quote of a contradiction
	Wrong    string `json:"wrong"`             // what is wrong
	Write    string `json:"write"`             // what to write instead
	Asks     string `json:"asks,omitempty"`    // the question, if only the person can decide
}

// PresentReview returns the review of the present plan with its present specification, if there is one. Every other one
// does not count, but it counts again when a person takes the change back.
func (s *Session) PresentReview() (Review, bool) {
	if s.Plan == nil {
		return Review{}, false
	}
	hash := plan.Hash(*s.Plan)
	spec, ok := s.Specs[hash]
	if !ok {
		return Review{}, false
	}
	review, ok := s.Reviews[plan.HashSpec(spec)]
	if !ok || review.Plan != hash {
		return Review{}, false
	}
	return review, true
}

// ReviewOutdated reports whether the present specification needs a new review: there is a review, but none of exactly this
// text. One that was never reviewed is not concerned, and neither is one that was reviewed for another plan. Nothing is
// stored for it, so it ends when a person takes the change back.
func (s *Session) ReviewOutdated() bool {
	if s.Plan == nil || len(s.Reviews) == 0 {
		return false
	}
	spec, ok := s.Specs[plan.Hash(*s.Plan)]
	if !ok {
		return false
	}
	_, reviewed := s.Reviews[plan.HashSpec(spec)]
	return !reviewed
}

// LiveStatements returns the statements that are in the brief now, by number.
func (s *Session) LiveStatements() []Statement {
	live := []Statement{}
	for _, id := range sortedIDs(s.Statements) {
		if st := s.Statements[id]; !st.Gone {
			live = append(live, st)
		}
	}
	return live
}
