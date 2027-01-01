package server

import (
	"context"
	"errors"
	"log"
	"maps"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

// reviewTimeout is for one question to the model with one more try.
const reviewTimeout = 2 * modelTimeout

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/review", s.reviewSpecification)
	})
}

// reviewSpecification lets a model look for gaps in the saved specification and answers with the report of GET quality.
func (s *Server) reviewSpecification(w http.ResponseWriter, r *http.Request) {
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
	id := r.PathValue("id")
	// The other steps change what is reviewed here, so they never run side by side.
	step := s.startStep(w, r, id, quickstart.StepReview, "review the specification")
	if step == nil {
		return
	}
	defer step.end()
	extendDeadlines(w, reviewTimeout+10*time.Second)
	sess, err := s.reviewStep(step.ctx, id, in.Hash)
	if err != nil {
		step.fail(w, err)
		return
	}
	report, err := s.qualityOf(sess)
	if err != nil {
		step.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// reviewStep lets a model that knows nothing of how the specification was made look for gaps in the saved one of the plan
// with that hash, and stores what it proved. An error stores nothing. The model works outside of the lock of the Store, so
// a plan or a specification that a person saved meanwhile wins. The caller holds the lock of startRound.
func (s *Server) reviewStep(caller context.Context, id, hash string) (*session.Session, error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	before := specHash(sess)
	switch {
	case sess.Plan == nil:
		return nil, errNoPlan
	case planHash(sess) != hash:
		return nil, errPlanChanged
	case before == "":
		return nil, errNoSpec
	case s.rubric == nil: // before the model is asked, because what Go finds needs it
		return nil, errNoRubric
	}

	ctx, cancel := s.stepContext(caller, reviewTimeout)
	defer cancel()
	known := quality.Check(quality.Input{Session: sess}, *s.rubric, nil).Findings
	findings, questions, err := review.WithPlainQuestions(ctx, s.reviewModel(), sess, known)
	if err != nil {
		if caller.Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		return nil, reviewError(err)
	}
	return storeStep(caller, store, id, func(v *session.Session) error {
		if planHash(v) != hash {
			return errPlanChanged
		}
		if specHash(v) != before {
			return errSpecChanged
		}
		v.Reviews[plan.HashSpec(v.Specs[hash])] = session.Review{Plan: hash, Findings: findings}
		maps.Copy(v.PlainQuestions, questions)
		return nil
	})
}

// reviewError says what to do after a review that gave nothing.
func reviewError(err error) error {
	const next = "then write the specification again"
	const stored = " Nothing was stored."
	sentence := specSentence(err, next)
	switch {
	case errors.Is(err, review.ErrNoModel):
		return &stepError{http.StatusServiceUnavailable, "Start Ideamill with a model, " + next + ": there is none now that could review it." + stored, err}
	case errors.Is(err, context.DeadlineExceeded):
		return &stepError{http.StatusGatewayTimeout, "Write the specification again, or use a faster model in --review-model: the review took too long." + stored, err}
	case sentence != "":
		return &stepError{http.StatusUnprocessableEntity, sentence, err}
	case errors.Is(err, openspec.ErrNoRequirement):
		return &stepError{http.StatusUnprocessableEntity, "Add a requirement, or allow the model to have the code of the repo, " + next + ": there is none that could be reviewed.", err}
	}
	return &stepError{http.StatusBadGateway, "Write the specification again, or look at the output of Ideamill: the model gave no usable review." + stored, err}
}
