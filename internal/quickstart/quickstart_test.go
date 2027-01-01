package quickstart

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

var allSteps = []string{
	StepRepo, StepInterview, StepPlan, StepCode, StepAssumptions, StepRequirements, StepDesign, StepReview, StepImprove,
}

// fakes are steps that note their names in did. The step with the name in errs returns that error.
func fakes(did *[]string, errs map[string]error) Steps {
	do := func(name string) Step {
		return func(context.Context) (string, error) {
			*did = append(*did, name)
			return "Did " + name + ".", errs[name]
		}
	}
	return Steps{
		Repo: do(StepRepo), Interview: do(StepInterview), Plan: do(StepPlan), Code: do(StepCode), Assumptions: do(StepAssumptions),
		Requirements: do(StepRequirements), Design: do(StepDesign), Review: do(StepReview), Improve: do(StepImprove),
	}
}

func explain(err error) string { return "Try again: " + err.Error() + "." }

func run(ctx context.Context, steps Steps) (end session.Quick, saved []session.Quick) {
	end = Run(ctx, New(steps), steps, explain, func(q session.Quick) { saved = append(saved, q) })
	return end, saved
}

func TestRunOrder(t *testing.T) {
	var did []string
	steps := fakes(&did, nil)
	end, saved := run(t.Context(), steps)
	if !slices.Equal(did, allSteps) {
		t.Errorf("the order is %q", did)
	}
	if end.State != session.QuickReady || end.Reason != "" || end.Ended == nil {
		t.Errorf("ended as %+v", end)
	}
	for i, s := range end.Steps {
		if s.Name != allSteps[i] || s.Says != "Did "+s.Name+"." || s.Began == nil || s.Ended == nil {
			t.Errorf("step %+v", s)
		}
	}
	// Each state is as it was when it was saved, and the last one is the end.
	if first := saved[0]; first.State != session.QuickRunning || first.Steps[0].Began == nil || first.Steps[0].Ended != nil || first.Steps[1].Began != nil {
		t.Errorf("first saved %+v", first)
	}
	if last := saved[len(saved)-1]; last.State != session.QuickReady {
		t.Errorf("last saved %+v", last)
	}

	did = nil
	steps.Repo = nil
	if end, _ := run(t.Context(), steps); !slices.Equal(did, allSteps[1:]) || len(end.Steps) != len(did) {
		t.Errorf("without a repo the order is %q", did)
	}
}

func TestRunWithProblem(t *testing.T) {
	needed := []string{StepInterview, StepPlan, StepRequirements}
	for i, name := range allSteps {
		t.Run(name, func(t *testing.T) {
			var did []string
			end, _ := run(t.Context(), fakes(&did, map[string]error{name: errors.New("no answer")}))
			if says := end.Steps[i].Says; says != "Try again: no answer." {
				t.Errorf("the step says %q", says)
			}
			if !slices.Contains(needed, name) {
				if end.State != session.QuickReady || len(did) != len(allSteps) {
					t.Errorf("state %q after %q", end.State, did)
				}
				return
			}
			if end.State != session.QuickFailed || len(did) != i+1 {
				t.Errorf("state %q after %q", end.State, did)
			}
			if !strings.Contains(end.Reason, name) || !strings.Contains(end.Reason, "Try again") {
				t.Errorf("the reason is %q", end.Reason)
			}
		})
	}
}

func TestRunDrop(t *testing.T) {
	var did []string
	end, _ := run(t.Context(), fakes(&did, map[string]error{StepInterview: &Drop{"A list is enough."}}))
	if end.State != session.QuickDropped || end.Reason != "A list is enough." || !slices.Equal(did, allSteps[:2]) || end.Steps[1].Says == "" {
		t.Errorf("after %q: %+v", did, end)
	}
}

func TestRunStopped(t *testing.T) {
	for _, late := range []bool{false, true} { // whether the step returns its result all the same
		var did []string
		steps := fakes(&did, nil)
		ctx, cancel := context.WithCancelCause(t.Context())
		steps.Plan = func(ctx context.Context) (string, error) {
			cancel(errors.New("somebody stopped it"))
			if late {
				return "Made.", nil
			}
			return "", ctx.Err()
		}
		end, saved := run(ctx, steps)
		if end.State != session.QuickStopped || end.Reason != "Try again: somebody stopped it." || !slices.Equal(did, allSteps[:2]) {
			t.Errorf("after %q: %+v", did, end)
		}
		if end.Steps[2].Says == "" || end.Steps[3].Began != nil || saved[len(saved)-1].State != session.QuickStopped {
			t.Errorf("steps %+v", end.Steps)
		}
	}
}
