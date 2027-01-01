package session

import (
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestReviewOutdated(t *testing.T) {
	p, other := plan.Plan{Summary: "Plants"}, plan.Plan{Summary: "Trees"}
	hash := plan.Hash(p)
	spec, edited := plan.Spec{Last: 1}, plan.Spec{Last: 2}
	specs := func(one plan.Spec) map[string]plan.Spec { return map[string]plan.Spec{hash: one} }
	reviewed := map[string]Review{plan.HashSpec(spec): {Plan: hash}}
	for name, one := range map[string]struct {
		sess Session
		want bool
	}{
		"reviewed":              {Session{Plan: &p, Specs: specs(spec), Reviews: reviewed}, false},
		"changed":               {Session{Plan: &p, Specs: specs(edited), Reviews: reviewed}, true},
		"never reviewed":        {Session{Plan: &p, Specs: specs(spec), Reviews: map[string]Review{}}, false},
		"reviews are nil":       {Session{Plan: &p, Specs: specs(spec)}, false},
		"review of another one": {Session{Plan: &p, Specs: specs(spec), Reviews: map[string]Review{plan.HashSpec(spec): {Plan: plan.Hash(other)}}}, false},
		"another plan, changed": {Session{Plan: &p, Specs: specs(edited), Reviews: map[string]Review{plan.HashSpec(spec): {Plan: plan.Hash(other)}}}, true},
		"no specification":      {Session{Plan: &other, Specs: specs(spec), Reviews: reviewed}, false},
		"no plan":               {Session{Specs: specs(spec), Reviews: reviewed}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := one.sess.ReviewOutdated(); got != one.want {
				t.Errorf("got %v, want %v", got, one.want)
			}
		})
	}
}
