// Package loop improves a specification until it is good enough: check, review, stop or improve, and check again. Go decides
// what is better and when to stop, and refuses an improvement that changes what a person settled.
package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/session"
)

var (
	// ErrNoModel means that there is no model that could improve or review the specification.
	ErrNoModel = errors.New("there is no model")
	// ErrNoSpec means that the session has no plan, or no specification for it.
	ErrNoSpec = errors.New("the plan has no specification")
)

// Settings is what a run needs beside the session.
type Settings struct {
	Writer   llm.Provider // improves
	Reviewer llm.Provider // reviews
	Rubric   quality.Rubric
	Rounds   int           // improvements at most
	StepTime time.Duration // for one improvement or one review, with its second try; 0 for no limit

	// Progress gets the number of the improvement that runs, 0 before the first one, and the calls of the model so far. It
	// can be nil.
	Progress func(round, calls int)
}

// Result is the best revision with what the run wants to tell the person.
type Result struct {
	Plan    plan.Plan
	Spec    plan.Spec
	Code    session.DesignCode // what the design rests on; only if HasCode
	HasCode bool
	Review  *session.Review                  // nil if the revision was not reviewed
	Plain   map[string]session.PlainQuestion // for Session.PlainQuestions, also of findings that Review does not have
	Changed bool                             // the plan or the specification is another one than before

	// Details has the careful details of Spec that count, by the number of the requirement, for Session.NoteDetails. They can be
	// others than before also if Changed is false, because they are no part of the specification.
	Details map[string]session.Detail

	TakenOut []TakenOut // requirements that Spec does not have any more, in the order in which they went away

	Questions  []session.Question // new ones
	OpenPoints []string           // new ones, without the mark; only in the mode autonomous

	// PointNotes has the title and the recommendation of each of OpenPoints, for Session.PointNotes.
	PointNotes map[string]session.PointNote

	Revision session.Revision
	Reports  []session.Report // of the revision that the run started from, and of the best one if Changed
	Problem  error            // why the last round gave nothing, or nil

	// Refused is one sentence for the person if Go refused a part or all of an improvement, or "". It is also empty if the
	// run stopped with no_gain after an improvement of which nothing was refused, because then that is not the reason.
	Refused string
}

// TakenOut is a requirement that an improvement took out because another one says the same.
type TakenOut struct {
	ID       string
	Stays    string           // number of the other one
	Criteria []plan.Criterion // what it carried then
}

// revision is one state of the plan and its specification.
type revision struct {
	plan    plan.Plan
	spec    plan.Spec
	code    session.DesignCode
	hasCode bool
	review  *session.Review
	details map[string]session.Detail // as in the session

	takenOut []TakenOut // since the start of the run
}

// runner holds the state of one run.
type runner struct {
	Settings
	sess   *session.Session // a copy, whose questions and open points grow
	best   revision
	asked  []session.Asked
	round  int
	calls  int
	failed error // the last error of a provider, as against an answer that Go refused

	refused refusals

	questions []session.Question
	points    []string
	notes     map[string]session.PointNote // of points
}

// Run improves the specification of the present plan of the session and returns the best revision. It does not change the
// session. When ctx ends, the best revision so far comes back without an error. An error means that not even the first
// review was possible, and then there is nothing to store.
func Run(ctx context.Context, sess *session.Session, settings Settings) (*Result, error) {
	fail := func(err error) (*Result, error) { return nil, fmt.Errorf("improve the specification: %w", err) }
	if sess.Plan == nil {
		return fail(ErrNoSpec)
	}
	hash := plan.Hash(*sess.Plan)
	if _, ok := sess.Specs[hash]; !ok {
		return fail(ErrNoSpec)
	}
	if settings.Writer == nil || settings.Reviewer == nil {
		return fail(ErrNoModel)
	}
	began := time.Now().UTC().Round(0)
	own, err := clone(sess)
	if err != nil {
		return fail(err)
	}

	r := &runner{Settings: settings, sess: own, notes: map[string]session.PointNote{}}
	r.Writer, r.Reviewer = counted{settings.Writer, r}, counted{settings.Reviewer, r}
	r.best = revision{plan: *own.Plan, spec: own.Specs[hash]}
	r.best.code, r.best.hasCode = own.DesignCode[hash]
	r.best.details = own.DetailsWith(r.best.spec, nil)
	start := r.best
	answered := false
	if latest, ok := own.LatestRevision(); ok {
		r.asked = slices.Clone(latest.Asked)
		answered = latest.Answered || latest.Open > 0 && slices.ContainsFunc(own.Messages, func(m session.Message) bool {
			return m.Role == "person" && m.At.After(latest.Time)
		})
	}
	if answered {
		r.Rounds = min(r.Rounds, 1)
	}

	// The review that is there counts, unless the person said more since, or it may repeat code that is closed now.
	if present, ok := own.PresentReview(); ok && !answered && !r.closed() {
		r.best.review = &present
	}
	stop, problem := "", error(nil)
	if r.best.review == nil {
		if problem = r.lookAt(ctx, &r.best); problem != nil {
			if stop = stopOf(ctx, problem); stop == session.StopFailed {
				return fail(problem)
			}
		}
	}
	start.review = r.best.review
	if stop == "" {
		r.askReview()
		stop, problem = r.improve(ctx)
	}
	result := r.result(start, stop, problem)
	result.Reports = r.reports(start, began, result)
	result.Revision.Answered = answered && r.best.review == nil && stop == session.StopPerson && r.round == 0
	return result, nil
}

// improve runs the rounds and returns why it stopped.
func (r *runner) improve(ctx context.Context) (stop string, problem error) {
	for {
		work := r.work()
		switch {
		case r.judge(r.best).passed():
			return session.StopPassed, nil
		case len(work) == 0:
			return session.StopQuestions, nil
		case r.round >= r.Rounds:
			return session.StopLimit, nil
		}
		r.round++
		r.report()
		next, err := r.write(ctx, work)
		if err != nil {
			return stopOf(ctx, err), err
		}
		if same(next, r.best) { // one that only adds careful details is another one
			if len(r.work()) == 0 {
				return session.StopQuestions, nil
			}
			return session.StopNoGain, nil
		}
		if err := r.lookAt(ctx, &next); err != nil {
			return stopOf(ctx, err), err
		}
		// Both are judged with the same open questions. An equal one is no gain, so the older one stays.
		if !r.judge(next).betterThan(r.judge(r.best)) {
			if len(r.work()) == 0 {
				return session.StopQuestions, nil
			}
			return session.StopNoGain, nil
		}
		r.sess.LastScenarios = plan.LastScenarios(plan.LastScenarios(r.sess.LastScenarios, r.best.spec), next.spec)
		r.best = next
		r.askReview()
	}
}

// errRefused means that Go refused both answers of the model.
var errRefused = errors.New("the improvement was refused")

// stopOf says what an error means for the run.
func stopOf(ctx context.Context, err error) string {
	switch {
	case ctx.Err() != nil:
		return session.StopPerson
	case errors.Is(err, errRefused):
		return session.StopNoGain
	}
	return session.StopFailed
}

// counted is a model whose calls are counted.
type counted struct {
	llm.Provider
	run *runner
}

func (c counted) Complete(ctx context.Context, request llm.Request) (json.RawMessage, error) {
	c.run.calls++
	c.run.report()
	answer, err := c.Provider.Complete(ctx, request)
	c.run.failed = err
	return answer, err
}

func (r *runner) report() {
	if r.Progress != nil {
		r.Progress(r.round, r.calls)
	}
}

// step returns a context with the time of one step.
func (r *runner) step(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.StepTime <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, r.StepTime)
}

// lookAt lets the reviewer look at the revision. One that cannot become files has no review: the checks say what is wrong.
func (r *runner) lookAt(ctx context.Context, rev *revision) error {
	ctx, cancel := r.step(ctx)
	defer cancel()
	sess := r.at(*rev)
	known := quality.Check(quality.Input{Session: sess}, r.Rubric, nil).Findings
	findings, questions, err := review.WithPlainQuestions(ctx, r.Reviewer, sess, known)
	var bad *openspec.SpecError
	if errors.As(err, &bad) || errors.Is(err, openspec.ErrNoRequirement) {
		return nil
	}
	if err != nil {
		return err
	}
	rev.review = &session.Review{Plan: plan.Hash(rev.plan), Findings: findings}
	maps.Copy(r.sess.PlainQuestions, questions)
	return nil
}

// at returns the session with the revision in it. It shares everything else with the one of the runner.
func (r *runner) at(rev revision) *session.Session {
	s := *r.sess
	hash := plan.Hash(rev.plan)
	s.Plan = &rev.plan
	s.Specs = map[string]plan.Spec{hash: rev.spec}
	s.DesignCode = map[string]session.DesignCode{}
	if rev.hasCode {
		s.DesignCode[hash] = rev.code
	}
	s.Details = rev.details
	s.Reviews = map[string]session.Review{}
	if rev.review != nil {
		s.Reviews[plan.HashSpec(rev.spec)] = *rev.review
	}
	// The score looks there for the findings that wait for an answer.
	s.Revisions = map[string]session.Revision{"": {Asked: r.askedFor(rev)}}
	s.Checks = maps.Clone(s.Checks)
	s.RaiseCritical(rev.plan, rev.spec)
	return &s
}

// verdict is how good a revision is.
type verdict struct {
	report quality.Report
	checks []quality.Mandatory
}

func (r *runner) judge(rev revision) verdict {
	sess := r.at(rev)
	return verdict{r.check(sess, rev), quality.MandatoryChecks(sess, &r.Rubric)}
}

func (r *runner) check(sess *session.Session, rev revision) quality.Report {
	findings := []quality.Finding{}
	if rev.review != nil {
		findings = review.ForQuality(*rev.review)
	}
	return quality.Check(quality.Input{Session: sess}, r.Rubric, findings)
}

// fullScore is the score in which the findings that wait for an answer cost points too. Only the entry in `revisions` has it.
func (r *runner) fullScore(rev revision) int {
	sess := r.at(rev)
	sess.Revisions = nil
	return r.check(sess, rev).Score
}

// failed returns the names of the mandatory checks that fail. The threshold is one of them.
func (v verdict) failed() []string {
	names := []string{}
	for _, check := range v.checks {
		if !check.OK {
			names = append(names, check.Name)
		}
	}
	return names
}

func (v verdict) passed() bool { return len(v.failed()) == 0 }

func (v verdict) betterThan(old verdict) bool {
	if a, b := len(v.failed()), len(old.failed()); a != b {
		return a < b
	}
	return v.report.Score > old.report.Score
}

func same(a, b revision) bool { return sameTexts(a, b) && maps.Equal(a.details, b.details) }

// sameTexts compares what a person approves: the plan and the specification.
func sameTexts(a, b revision) bool {
	return plan.Hash(a.plan) == plan.Hash(b.plan) && plan.HashSpec(a.spec) == plan.HashSpec(b.spec)
}

func (r *runner) result(start revision, stop string, problem error) *Result {
	v := r.judge(r.best)
	open := map[string]bool{} // a question can have several entries, see askedAgain
	for _, one := range r.asked {
		if r.isOpen(one) {
			open[words(one.Text)] = true
		}
	}
	return &Result{
		Plan: r.best.plan, Spec: r.best.spec, Code: r.best.code, HasCode: r.best.hasCode, Review: r.best.review, Plain: r.sess.PlainQuestions,
		Changed: !sameTexts(r.best, start), Details: r.at(r.best).CarefulDetails(r.best.spec), TakenOut: r.best.takenOut, Questions: r.questions, OpenPoints: r.points, PointNotes: r.notes, Problem: problem,
		Refused: r.refused.sentence(stop),
		Revision: session.Revision{
			Time: time.Now().UTC().Round(0), Plan: plan.Hash(r.best.plan), Spec: r.best.spec,
			Report: session.RevisionReport{Score: r.fullScore(r.best), Threshold: v.report.Threshold, Failed: v.failed()},
			Stop:   stop, Rounds: r.round, Calls: r.calls, Asked: append([]session.Asked{}, r.asked...), Open: len(open),
		},
	}
}

// reports says how good the first and the best revision are. Both are judged now, so with the same open questions.
func (r *runner) reports(start revision, began time.Time, result *Result) []session.Report {
	end := result.Revision.Time
	if !result.Changed {
		return []session.Report{r.reportOf(r.best, end)}
	}
	if !began.Before(end) { // a coarse clock, or one that was set back
		began = end.Add(-time.Nanosecond)
	}
	return []session.Report{r.reportOf(start, began), r.reportOf(r.best, end)}
}

func (r *runner) reportOf(rev revision, at time.Time) session.Report {
	v := r.judge(rev)
	report := session.Report{
		Time: at, Plan: plan.Hash(rev.plan), SpecHash: plan.HashSpec(rev.spec), Spec: rev.spec,
		Score: v.report.Score, Threshold: v.report.Threshold, Failed: v.failed(),
		Categories: []session.CategoryPoints{}, Findings: []session.ReportFinding{}, Reviewed: rev.review != nil,
	}
	for _, c := range v.report.Categories {
		report.Categories = append(report.Categories, session.CategoryPoints(c))
	}
	for _, f := range v.report.Findings {
		report.Findings = append(report.Findings, session.ReportFinding{
			Category: f.Category, Severity: f.Severity, Place: f.Place, Evidence: f.Evidence, Wrong: f.Wrong, Write: f.Write, Lost: f.Lost,
		})
	}
	return report
}

// clone shares nothing with the session that it gets.
func clone(sess *session.Session) (*session.Session, error) {
	outer := *sess // MarshalJSON fills missing maps
	data, err := json.Marshal(&outer)
	if err != nil {
		return nil, fmt.Errorf("copy the session: %w", err)
	}
	var own session.Session
	if err := json.Unmarshal(data, &own); err != nil {
		return nil, fmt.Errorf("copy the session: %w", err)
	}
	return &own, nil
}
