// Package quickstart goes from one message to a finished specification. It has the order of the steps and the state of a
// run, and knows the steps only as functions, so it needs no model, no store and no server.
package quickstart

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/itumor/ideamill/internal/session"
)

// Names of the steps.
const (
	StepRepo         = "repo"
	StepInterview    = "interview"
	StepPlan         = "plan"
	StepCode         = "code"
	StepAssumptions  = "assumptions"
	StepRequirements = "requirements"
	StepDesign       = "design"
	StepReview       = "review"
	StepImprove      = "improve"
)

// Step does one step and returns one sentence with its result.
type Step func(ctx context.Context) (string, error)

// Steps has the work of each step. Repo is nil if the session has no repo; all others are needed here.
type Steps struct {
	Repo         Step
	Interview    Step // returns a *Drop if the idea should be dropped
	Plan         Step
	Code         Step
	Assumptions  Step
	Requirements Step
	Design       Step
	Review       Step
	Improve      Step
}

// Drop is the error of the interview that ends a run without a plan.
type Drop struct{ Reason string }

func (d *Drop) Error() string { return "advised against the idea: " + d.Reason }

// NoAnswer is the error of a step in which the model gave no usable answer or was too slow. A step that is needed is
// tried once more after it, and after no other error.
type NoAnswer struct {
	Err error

	// Stored is what the step says after the second try if something was stored with which the run can go on all the same.
	// If it is empty, the run ends.
	Stored string
}

func (n *NoAnswer) Error() string { return n.Err.Error() }
func (n *NoAnswer) Unwrap() error { return n.Err }

// cutShort is what a step says that had no result when the run was stopped. First knows such a step by it.
const cutShort = "The run ended before this step was done."

type step struct {
	name   string
	needed bool // an error ends the run; the other steps are only a help
	do     Step
}

// order returns the steps of a run in their order.
func (s Steps) order() []step {
	list := []step{
		{StepRepo, false, s.Repo},
		{StepInterview, true, s.Interview},
		{StepPlan, true, s.Plan},
		{StepCode, false, s.Code},
		{StepAssumptions, false, s.Assumptions},
		{StepRequirements, true, s.Requirements},
		{StepDesign, false, s.Design},
		{StepReview, false, s.Review},
		{StepImprove, false, s.Improve},
	}
	if s.Repo == nil {
		list = list[1:]
	}
	return list
}

// New returns the state of a run in which no step began.
func New(steps Steps) session.Quick {
	run := session.Quick{State: session.QuickRunning, Began: now(), Steps: []session.QuickStep{}}
	for _, one := range steps.order() {
		run.Steps = append(run.Steps, session.QuickStep{Name: one.name})
	}
	return run
}

// First returns the name of the step with which a run goes on that ended or was cut off: the one where it ended, or the
// next one if that has its result. It is empty if all steps are done. A step that is only a help is done also with a problem.
func First(run session.Quick) string {
	last := -1 // the one that began last
	for i, one := range run.Steps {
		if one.Began != nil {
			last = i
		}
	}
	for i, one := range run.Steps {
		if one.Ended == nil || one.Says == cutShort || run.State == session.QuickFailed && i == last {
			return one.Name
		}
	}
	return ""
}

// Done returns run with the step of that name as done, for a result that was stored although the run does not know it.
func Done(run session.Quick, name, says string) session.Quick {
	run.Steps = slices.Clone(run.Steps)
	for i := range run.Steps {
		if at := &run.Steps[i]; at.Name == name {
			if at.Began == nil {
				at.Began = ptr(now())
			}
			at.Ended, at.Says = ptr(now()), says
		}
	}
	return run
}

// Resume returns the state with which Run goes on with an ended run at the step first: those before it stay as they
// are, and it and all after it have not begun. With an empty first all steps are done.
func Resume(run session.Quick, steps Steps, first string) session.Quick {
	next := New(steps)
	next.Began = run.Began
	for i := range next.Steps {
		if next.Steps[i].Name == first {
			break
		}
		for _, old := range run.Steps {
			if old.Name == next.Steps[i].Name {
				next.Steps[i] = old
			}
		}
	}
	return next
}

// CutOff returns the final state of a run that the end of the program cut off before it could store one.
func CutOff(run session.Quick, reason string) session.Quick {
	run.Steps = slices.Clone(run.Steps)
	for i := range run.Steps {
		if at := &run.Steps[i]; at.Began != nil && at.Ended == nil {
			at.Ended, at.Says = ptr(now()), cutShort
		}
	}
	run.State, run.Reason, run.Ended = session.QuickStopped, reason, ptr(now())
	return run
}

// Run does the steps one after the other until the last one, a drop, an error of a step that is needed, or the end of
// ctx. run is the state that New or Resume returned for the same steps; what is done in it is not done again. save gets each new state, the final one also after the end
// of ctx. explain turns the error of a step, and the cause for which ctx ended, into one sentence that says what to do.
func Run(ctx context.Context, run session.Quick, steps Steps, explain func(error) string, save func(session.Quick)) session.Quick {
	store := func() {
		copied := run
		copied.Steps = slices.Clone(run.Steps)
		save(copied)
	}
	end := func(state, reason string) session.Quick {
		run.State, run.Reason, run.Ended = state, reason, ptr(now())
		store()
		return run
	}
	run.Steps = slices.Clone(run.Steps)
	for i, one := range steps.order() {
		if ctx.Err() != nil {
			break
		}
		at := &run.Steps[i]
		if at.Ended != nil {
			continue
		}
		at.Began = ptr(now())
		store()
		says, err := one.do(ctx)
		var none *NoAnswer
		if one.needed && ctx.Err() == nil && errors.As(err, &none) {
			says, err = one.do(ctx)
			if ctx.Err() == nil && errors.As(err, &none) && none.Stored != "" {
				says, err = none.Stored, nil
			}
		}
		at.Ended = ptr(now())
		var drop *Drop
		switch {
		case err == nil:
			at.Says = says
		case errors.As(err, &drop):
			at.Says = "Ideamill advises against the idea, so no plan is made."
			return end(session.QuickDropped, drop.Reason)
		case ctx.Err() != nil:
			at.Says = cutShort
		default:
			at.Says = explain(err)
			if one.needed {
				return end(session.QuickFailed, `The step "`+one.name+`" failed. `+at.Says)
			}
		}
	}
	if ctx.Err() != nil {
		return end(session.QuickStopped, explain(context.Cause(ctx)))
	}
	return end(session.QuickReady, "")
}

func ptr[T any](v T) *T { return &v }

// now has no monotonic part, so a time is the same after it was read from a file.
func now() time.Time { return time.Now().UTC().Round(0) }
