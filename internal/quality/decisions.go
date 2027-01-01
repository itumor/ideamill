package quality

import (
	"maps"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// CriticalAssumption is an assumption that keeps the specification from being ready.
type CriticalAssumption struct {
	session.Statement
	Refuted bool // the code says something else; otherwise nobody knows whether it is true
}

// CriticalAssumptions returns the assumptions against which the gate has a reason. One that was not compared with the code is
// unknown. It is critical by the same rule as a check: if a critical requirement or a ticket of high risk rests on it. A small
// choice of Ideamill is nothing to confirm. The session stays as it is.
func CriticalAssumptions(sess *session.Session) []CriticalAssumption {
	found := []CriticalAssumption{}
	if sess.Plan == nil {
		return found
	}
	assumptions := sess.Assumptions()
	judged := session.Session{Checks: maps.Clone(sess.Checks)}
	if judged.Checks == nil {
		judged.Checks = map[string]session.Check{}
	}
	for _, st := range assumptions {
		if _, ok := judged.Checks[st.ID]; !ok {
			judged.Checks[st.ID] = session.Check{State: session.CheckUnknown}
		}
	}
	judged.RaiseCritical(*sess.Plan, sess.Specs[plan.Hash(*sess.Plan)])
	for _, st := range assumptions {
		check := judged.Checks[st.ID]
		if sess.SmallChoice(st) || !check.Critical || check.State == session.CheckConfirmed {
			continue
		}
		found = append(found, CriticalAssumption{Statement: st, Refuted: check.State == session.CheckRefuted})
	}
	return found
}

// Missing returns what Ready finds beside the decisions of a person: how many points are missing to the threshold, and how many
// other reasons there are.
func Missing(sess *session.Session, rubric *Rubric) (points, others int) {
	scored := false
	for _, check := range MandatoryChecks(sess, rubric) {
		switch {
		case check.Name == MustOpen, check.Name == MustAssumptions, check.Name == MustReview:
		case check.Name == MustScore && !check.OK && rubric != nil:
			scored = true
		default:
			others += len(check.Reasons)
		}
	}
	if scored {
		report := scoreOf(sess, *rubric)
		points = report.Threshold - report.Score
	}
	if sess.ReviewOutdated() {
		others++ // once, as in Ready
	}
	return points, others
}
