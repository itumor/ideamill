package requirements

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

// correct stores the plain specification of the session after a person changed the requirement that carries the criterion.
func correct(t *testing.T, criterion string, edited bool, criteria ...string) (*model, plan.Requirement, plan.Spec) {
	t.Helper()
	sess := sessionWith(criteria...)
	spec := plan.Complete(*sess.Plan, plan.Spec{})
	mine, _ := scenarioOf(t, spec, criterion)
	for i := range spec.Requirements {
		if r := &spec.Requirements[i]; r.ID == mine.ID {
			r.Name, r.Text, r.Edited = "Mine", "The page SHALL do what I say.", edited
			r.Scenarios[0].Then = []string{"my own step"}
			mine = *r
		}
	}
	store(sess, spec)
	m := &model{}
	for _, text := range criteria {
		if text != criterion || !edited {
			m.answers = append(m.answers, reply(t, requirement("Worded "+text, text)))
		}
	}
	return m, mine, write(t, m, sess)
}

func TestEditedRequirementKeepsItsText(t *testing.T) {
	m, mine, spec := correct(t, named, true, named, placed)
	now, s := scenarioOf(t, spec, named)
	one := func(r plan.Requirement) plan.Spec { return plan.Spec{Requirements: []plan.Requirement{r}} }
	if plan.HashSpec(one(mine)) != plan.HashSpec(one(now)) { // a missing list counts as an empty one
		t.Errorf("the corrected requirement changed from %+v to %+v", mine, now)
	}
	if !now.Edited || !s.Plain {
		t.Errorf("a mark is lost: %+v", now)
	}
	if got := m.asked(t, 0).Criteria; !slices.Equal(got, []plan.Criterion{{Ticket: "remind", Text: placed}}) {
		t.Errorf("the model was asked for %v", got)
	}
	if _, other := scenarioOf(t, spec, placed); other.Plain {
		t.Error("the other requirement was not worded")
	}
}

func TestNoModelIsAskedForAnEditedRequirement(t *testing.T) {
	if m, _, _ := correct(t, named, true, named); len(m.prompts) != 0 {
		t.Errorf("the model was asked %d times", len(m.prompts))
	}
	// Without the mark it is worded as before.
	m, _, spec := correct(t, named, false, named)
	if r, s := scenarioOf(t, spec, named); len(m.prompts) != 1 || s.Plain || r.Name == "Mine" {
		t.Errorf("asked %d times, got %+v", len(m.prompts), r)
	}
}
