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

// Run does the steps one after the other until the last one, a drop, an error of a step that is needed, or the end of
// ctx. run is the state that New returned for the same steps. save gets each new state, the final one also after the end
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
		at.Began = ptr(now())
		store()
		says, err := one.do(ctx)
		at.Ended = ptr(now())
		var drop *Drop
		switch {
		case err == nil:
			at.Says = says
		case errors.As(err, &drop):
			at.Says = "Ideamill advises against the idea, so no plan is made."
			return end(session.QuickDropped, drop.Reason)
		case ctx.Err() != nil:
			at.Says = "The run ended before this step was done."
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
