package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/session"
)

// reviewTimeout is for one question to the model with one more try.
const reviewTimeout = 2 * modelTimeout

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/review", s.reviewSpecification)
	})
}

// reviewSpecification lets a model that knows nothing of how the specification was made look for gaps in the saved one,
// stores what it proved and answers with the report of GET quality. An error stores nothing. The model works outside of
// the lock of the Store, so a plan or a specification that a person saved meanwhile wins.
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
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// The other steps change what is reviewed here, so they never run side by side.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then review the specification.")
		return
	}
	defer s.endRound(id)
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	before := specHash(sess)
	switch {
	case sess.Plan == nil:
		writePlanError(w, errNoPlan)
		return
	case planHash(sess) != in.Hash:
		writePlanError(w, errPlanChanged)
		return
	case before == "":
		writePlanError(w, errNoSpec)
		return
	case s.rubric == nil: // before the model is asked, because the answer needs it
		writeQualityError(w, errNoRubric)
		return
	}

	extendDeadlines(w, reviewTimeout+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), reviewTimeout)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	known := quality.Check(quality.Input{Session: sess}, *s.rubric, nil).Findings
	findings, err := review.Review(ctx, s.reviewModel(), sess, known)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writeReviewError(w, err)
		return
	}
	sess, err = store.Update(id, func(v *session.Session) error {
		if planHash(v) != in.Hash {
			return errPlanChanged
		}
		if specHash(v) != before {
			return errSpecChanged
		}
		v.Reviews[plan.HashSpec(v.Specs[in.Hash])] = session.Review{Plan: in.Hash, Findings: findings}
		return nil
	})
	if err != nil {
		writePlanError(w, err)
		return
	}
	report, err := s.qualityOf(sess)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// writeReviewError says what to do after a review that gave nothing.
func writeReviewError(w http.ResponseWriter, err error) {
	const next = "then write the specification again"
	const stored = " Nothing was stored."
	sentence := specSentence(err, next)
	switch {
	case errors.Is(err, review.ErrNoModel):
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model, "+next+": there is none now that could review it."+stored)
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "Write the specification again, or use a faster model in --review-model: the review took too long."+stored)
	case sentence != "":
		writeError(w, http.StatusUnprocessableEntity, sentence)
	case errors.Is(err, openspec.ErrNoRequirement):
		writeError(w, http.StatusUnprocessableEntity, "Add a requirement, or allow the model to have the code of the repo, "+next+": there is none that could be reviewed.")
	default:
		writeError(w, http.StatusBadGateway, "Write the specification again, or look at the output of Ideamill: the model gave no usable review."+stored)
	}
}
