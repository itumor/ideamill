package quickstart

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestResumeWhereItEnded(t *testing.T) {
	for _, name := range []string{StepInterview, StepPlan, StepRequirements} {
		var did []string
		failed, _ := run(t.Context(), fakes(&did, map[string]error{name: errors.New("no answer")}))
		if first := First(failed); first != name {
			t.Errorf("failed in %s: goes on with %q", name, first)
		}

		did = nil
		steps := fakes(&did, nil)
		end := Run(t.Context(), Resume(failed, steps, name), steps, explain, func(session.Quick) {})
		i := slices.Index(allSteps, name)
		if end.State != session.QuickReady || end.Reason != "" || !slices.Equal(did, allSteps[i:]) {
			t.Errorf("failed in %s: did %q and ended as %+v", name, did, end)
		}
		if !end.Began.Equal(failed.Began) || !end.Steps[0].Ended.Equal(*failed.Steps[0].Ended) {
			t.Errorf("failed in %s: what was done is not kept: %+v", name, end)
		}
	}
}

func TestFirstAfterStop(t *testing.T) {
	for late, want := range map[bool]string{false: StepPlan, true: StepCode} { // whether the step has its result all the same
		var did []string
		steps := fakes(&did, nil)
		ctx, cancel := context.WithCancel(t.Context())
		steps.Plan = func(ctx context.Context) (string, error) {
			cancel()
			if late {
				return "Made.", nil
			}
			return "", ctx.Err()
		}
		if end, _ := run(ctx, steps); First(end) != want {
			t.Errorf("late %t: goes on with %q, want %q", late, First(end), want)
		}
	}
}

func TestFirstCountsProblemOfHelp(t *testing.T) {
	var did []string
	end, _ := run(t.Context(), fakes(&did, map[string]error{StepCode: errors.New("no code"), StepRequirements: errors.New("no answer")}))
	if first := First(end); first != StepRequirements {
		t.Errorf("goes on with %q", first)
	}
}

func TestCutOff(t *testing.T) {
	var did []string
	steps := fakes(&did, nil)
	_, saved := run(t.Context(), steps)
	i := slices.IndexFunc(saved, func(q session.Quick) bool { return q.Steps[2].Began != nil })
	cut := CutOff(saved[i], "It was closed.")
	if cut.State != session.QuickStopped || cut.Reason != "It was closed." || cut.Ended == nil {
		t.Errorf("cut off as %+v", cut)
	}
	if cut.Steps[2].Ended == nil || cut.Steps[2].Says == "" || cut.Steps[3].Began != nil {
		t.Errorf("steps %+v", cut.Steps)
	}
	if first := First(cut); first != StepPlan || First(saved[i]) != first {
		t.Errorf("goes on with %q", first)
	}
}

func TestDoneStepIsNotRepeated(t *testing.T) {
	var did []string
	steps := fakes(&did, nil)
	known := Done(New(steps), StepRepo, "It is there.")
	end := Run(t.Context(), known, steps, explain, func(session.Quick) {})
	if !slices.Equal(did, allSteps[1:]) || end.Steps[0].Says != "It is there." || end.Steps[0].Began == nil {
		t.Errorf("did %q: %+v", did, end.Steps[0])
	}
}

func TestSecondTry(t *testing.T) {
	gone := &NoAnswer{Err: errors.New("no answer")}
	tests := []struct {
		name, step string
		errs       []error // of the tries; later ones have none
		tries      int
		state      string
	}{
		{"second answer is usable", StepPlan, []error{gone}, 2, session.QuickReady},
		{"no usable answer twice", StepPlan, []error{gone, gone}, 2, session.QuickFailed},
		{"another error", StepPlan, []error{errors.New("no space")}, 1, session.QuickFailed},
		{"something else is stored", StepRequirements, []error{gone, &NoAnswer{Err: gone.Err, Stored: "Plain ones."}}, 2, session.QuickReady},
		{"step is only a help", StepDesign, []error{gone}, 1, session.QuickReady},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var did []string
			tries := 0
			do := func(context.Context) (string, error) {
				tries++
				if tries <= len(tt.errs) {
					return "", tt.errs[tries-1]
				}
				return "Made.", nil
			}
			steps := fakes(&did, nil)
			switch tt.step {
			case StepPlan:
				steps.Plan = do
			case StepRequirements:
				steps.Requirements = do
			case StepDesign:
				steps.Design = do
			}
			end, _ := run(t.Context(), steps)
			if tries != tt.tries || end.State != tt.state {
				t.Errorf("%d tries, ended as %+v", tries, end)
			}
			if says := end.Steps[slices.Index(allSteps, tt.step)].Says; says == "" {
				t.Error("the step says nothing")
			}
		})
	}
}

func TestNoSecondTryAfterStop(t *testing.T) {
	var did []string
	tries := 0
	steps := fakes(&did, nil)
	ctx, cancel := context.WithCancel(t.Context())
	steps.Plan = func(context.Context) (string, error) {
		tries++
		cancel()
		return "", &NoAnswer{Err: errors.New("no answer")}
	}
	if end, _ := run(ctx, steps); tries != 1 || end.State != session.QuickStopped {
		t.Errorf("%d tries, ended as %+v", tries, end)
	}
}
