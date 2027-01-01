package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality/loop"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

const (
	defaultSpecRounds = 3
	maxSpecRounds     = 20

	// improveStepTimeout is for one improvement or one review, each with one more try.
	improveStepTimeout = 2 * modelTimeout

	// savesSpec is the call with which a person saves the specification.
	savesSpec = "PUT /api/sessions/{id}/spec"

	stopOff = "off" // --spec-rounds is 0; no run has this reason
)

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/improve", s.improveSpecification)
		s.handle("GET /api/sessions/{id}/improve", s.getImproving)
		s.handle("POST /api/sessions/{id}/improve/stop", s.stopImproving)
	})
}

// specRounds returns how often a specification is improved at most.
func specRounds(cfg Config) (int, error) {
	if cfg.SpecRounds == "" {
		return defaultSpecRounds, nil
	}
	n, err := strconv.Atoi(cfg.SpecRounds)
	if err != nil || n < 0 || n > maxSpecRounds {
		return 0, fmt.Errorf("use a whole number from 0 to %d, not %q", maxSpecRounds, cfg.SpecRounds)
	}
	return n, nil
}

// improveProgress is how far a run got.
type improveProgress struct {
	Running bool `json:"running"`
	Round   int  `json:"round"` // the improvement that runs, 0 before the first one
	Limit   int  `json:"limit"`
	Calls   int  `json:"calls"` // calls of the model so far
}

// improving is a run that can be watched and stopped.
type improving struct {
	stop context.CancelFunc

	mu  sync.Mutex // guards now
	now improveProgress
}

func (i *improving) set(round, calls int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.now.Round, i.now.Calls = round, calls
}

func (i *improving) get() improveProgress {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.now
}

// improvedSpec is the report of the stored specification after a run.
type improvedSpec struct {
	qualityReport
	Stop    string `json:"stop"`              // why it ended: one of the reasons of a session.Revision, or off
	Rounds  int    `json:"rounds"`            // improvements that were tried
	Calls   int    `json:"calls"`             // calls of the model
	Asked   int    `json:"asked"`             // new questions and open points
	Changed bool   `json:"changed"`           // the specification is another one now and needs a new approval
	Refused string `json:"refused,omitempty"` // one sentence if a part or all of an improvement was refused
}

// improveSpecification improves the saved specification and answers with the report of the best revision. Meanwhile the run
// can be watched and stopped. It goes on when the person leaves the page.
func (s *Server) improveSpecification(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash string `json:"plan_sha256"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Hash == "" {
		writeError(w, http.StatusBadRequest, "Send the plan_sha256 of the plan that you looked at.")
		return
	}
	rounds, err := specRounds(s.cfg)
	if err != nil {
		writeStepError(w, badRounds(err))
		return
	}
	id := r.PathValue("id")
	// The other steps change what is improved here, so they never run side by side.
	step := s.startStep(w, r, id, quickstart.StepImprove, "improve the specification")
	if step == nil {
		return
	}
	defer step.end()
	// The first review, and an improvement with its review in each round.
	extendDeadlines(w, time.Duration(1+2*rounds)*improveStepTimeout+10*time.Second)
	run := &improving{stop: func() { step.stop(errStepStopped) }, now: improveProgress{Running: true, Limit: rounds}}
	s.improving.Store(id, run)
	defer s.improving.Delete(id)
	sess, out, err := s.improveStep(step.ctx, id, in.Hash, run.set)
	if err != nil {
		step.fail(w, err)
		return
	}
	out.qualityReport, err = s.qualityOf(sess)
	if err != nil {
		step.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// improveStep improves the saved specification of the plan with that hash until it is good enough, and stores the best
// revision, also when ctx ends before that. Beside the session it returns why it ended and the counts, without the report.
// progress gets the number of the improvement that runs and the calls of the model so far; it can be nil. The model works
// on a copy and outside of the lock of the Store, so a plan or a specification that a person saved meanwhile wins, and so
// does a statement that they confirmed meanwhile. The caller holds the lock of startRound.
func (s *Server) improveStep(ctx context.Context, id, hash string, progress func(round, calls int)) (*session.Session, improvedSpec, error) {
	fail := func(err error) (*session.Session, improvedSpec, error) { return nil, improvedSpec{}, err }
	rounds, err := specRounds(s.cfg)
	if err != nil {
		return fail(badRounds(err))
	}
	store, sess, err := s.openSession(id)
	if err != nil {
		return fail(err)
	}
	before := specHash(sess)
	switch {
	case sess.Plan == nil:
		return fail(errNoPlan)
	case planHash(sess) != hash:
		return fail(errPlanChanged)
	case before == "":
		return fail(errNoSpec)
	case s.rubric == nil:
		return fail(errNoRubric)
	case rounds == 0:
		return sess, improvedSpec{Stop: stopOff}, nil
	}

	// Each review and each improvement has a time limit of its own.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	result, err := loop.Run(ctx, sess, loop.Settings{
		Writer: s.provider, Reviewer: s.reviewModel(), Rubric: *s.rubric, Rounds: rounds, StepTime: improveStepTimeout, Progress: progress,
	})
	if err != nil {
		log.Printf("session %s: %v", id, err)
		return fail(improveError(err))
	}
	if result.Problem != nil && result.Revision.Stop != session.StopPerson {
		log.Printf("session %s: improve the specification: %v", id, result.Problem)
	}
	began := sess
	// Not storeStep, because the best revision is stored also after the end of ctx.
	sess, err = store.Update(id, func(v *session.Session) error {
		if planHash(v) != hash {
			return errPlanChanged
		}
		if specHash(v) != before {
			return errSpecChanged
		}
		if err := loop.CheckConfirmed(began, result, v.ConfirmedStatements()); err != nil {
			return err
		}
		storeImproved(v, result)
		return nil
	})
	if errors.Is(err, loop.ErrConfirmedMeanwhile) {
		return fail(&stepError{http.StatusConflict, "Improve the specification again: a decision was confirmed meanwhile, and the result words it in another way, so nothing was stored.", err})
	}
	if err != nil {
		return fail(err)
	}
	return sess, improvedSpec{
		Stop: result.Revision.Stop, Rounds: result.Revision.Rounds, Calls: result.Revision.Calls,
		Asked: len(result.Questions) + len(result.OpenPoints), Changed: result.Changed,
		Refused: result.Refused,
	}, nil
}

func badRounds(err error) error {
	return &stepError{http.StatusInternalServerError, "Correct the number in --spec-rounds and start Ideamill again.", err}
}

// storeImproved puts the best revision into the session: the plan, the specification, the review and the questions together.
func storeImproved(v *session.Session, result *loop.Result) {
	if result.Changed {
		if plan.Hash(result.Plan) != planHash(v) {
			setPlan(v, result.Plan)
		}
		setSpec(v, result.Spec)
		for _, one := range result.TakenOut {
			v.TakenOut[one.ID] = session.TakenOut{Reason: one.Stays + " stays and says the same.", Criteria: one.Criteria}
		}
		if result.HasCode {
			v.DesignCode[planHash(v)] = result.Code
		}
	}
	v.NoteDetails(result.Details) // also beside an equal specification; what the person refused meanwhile stays refused
	if result.Review != nil {
		v.Reviews[specHash(v)] = *result.Review
		maps.Copy(v.PlainQuestions, result.Plain) // the Store keeps those of the reviews that are there
	}
	v.Questions = append(v.Questions, result.Questions...)
	for _, point := range result.OpenPoints {
		v.Brief.Risks = append(v.Brief.Risks, session.OpenPointMark+point)
	}
	maps.Copy(v.PointNotes, result.PointNotes)
	v.Revisions[specHash(v)] = result.Revision
	delete(v.Refused, specHash(v)) // what an earlier run said about the same specification
	if result.Refused != "" {
		v.Refused[specHash(v)] = result.Refused
	}
	for _, report := range result.Reports {
		v.AddReport(report)
	}
}

// getImproving says how far the run of a session is. Without one, running is false.
func (s *Server) getImproving(w http.ResponseWriter, r *http.Request) {
	if run, ok := s.improvingOf(w, r); ok {
		writeJSON(w, http.StatusOK, run)
	}
}

// stopImproving ends the run of a session. The call that started it then stores the best revision so far and answers.
func (s *Server) stopImproving(w http.ResponseWriter, r *http.Request) {
	if run, ok := s.improving.Load(r.PathValue("id")); ok {
		run.(*improving).stop()
	}
	s.getImproving(w, r)
}

// improvingOf returns false if it has answered with an error.
func (s *Server) improvingOf(w http.ResponseWriter, r *http.Request) (improveProgress, bool) {
	if run, ok := s.improving.Load(r.PathValue("id")); ok {
		return run.(*improving).get(), true
	}
	store, err := s.sessions()
	if err == nil {
		_, err = store.Get(r.PathValue("id"))
	}
	if err != nil {
		writeSessionError(w, err)
		return improveProgress{}, false
	}
	return improveProgress{}, true
}

// improveError says what to do after a run that could not even begin.
func improveError(err error) error {
	const stored = " Nothing was stored."
	switch {
	case errors.Is(err, loop.ErrNoModel):
		return &stepError{http.StatusServiceUnavailable, "Start Ideamill with a model, then improve the specification again: there is none now." + stored, err}
	case errors.Is(err, context.DeadlineExceeded):
		return &stepError{http.StatusGatewayTimeout, "Improve the specification again, or use a faster model: the review took too long." + stored, err}
	}
	return &stepError{http.StatusBadGateway, "Improve the specification again, or look at the output of Ideamill: the model gave no usable review." + stored, err}
}

// noteDesign remembers what a person changes in the design with the call next, so that no improvement words it again. It
// does so just before next stores the design: an entry counts only while the design has exactly these words, and NoteDesign
// keeps those that stand in the design now, so a call that next refuses changes nothing for the design that stays. Only one
// call at a time does both, because the note of another one in between would drop words that are not stored yet.
func (s *Server) noteDesign(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		// next reads the same again, and then the error if there was one.
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(data), r.Body), r.Body}
		var in struct {
			Hash     string    `json:"plan_sha256"`
			SpecHash string    `json:"spec_sha256"`
			Spec     plan.Spec `json:"spec"`
		}
		if err == nil && json.Unmarshal(data, &in) == nil && in.Spec.Design != nil {
			s.savingSpec.Lock()
			defer s.savingSpec.Unlock()
			if err := s.storeDesignEdits(r.PathValue("id"), in.Hash, in.SpecHash, in.Spec.Design); err != nil && !errors.Is(err, errNothingEdited) {
				writeSessionError(w, err)
				return
			}
		}
		next(w, r)
	}
}

var errNothingEdited = errors.New("no person changed the design")

func (s *Server) storeDesignEdits(id, hash, before string, design *plan.Design) error {
	store, err := s.sessions()
	if err != nil {
		return err
	}
	_, err = store.Update(id, func(v *session.Session) error {
		old := v.Specs[hash].Design
		if v.Plan == nil || planHash(v) != hash || specHash(v) != before || !v.NoteDesign(old, design) {
			return errNothingEdited // also if next refuses the call
		}
		return nil
	})
	return err
}
