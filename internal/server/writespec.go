package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/requirements"
	"github.com/itumor/ideamill/internal/session"
)

// writeSpecTimeout is for the questions about all epics together, each with one more try.
const writeSpecTimeout = 30 * time.Minute

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/spec", s.writeRequirements)
	})
}

// writtenSpec is the specification after the model worked on it.
type writtenSpec struct {
	specReport
	Failed string `json:"failed,omitempty"` // what the person can do if the model did not do all of it
}

// writeRequirements lets the model word the criteria that have no requirement or only a plain one. If the model fails,
// what it did not word is stored as plain requirements. The model works outside of the lock of the Store, so a plan
// or a specification that a person saved meanwhile wins.
func (s *Server) writeRequirements(w http.ResponseWriter, r *http.Request) {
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
	// A round, the plan and the evidence change what the model gets here, so they never run side by side.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then write the specification.")
		return
	}
	defer s.endRound(id)
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if sess.Plan == nil {
		writePlanError(w, errNoPlan)
		return
	}
	if planHash(sess) != in.Hash {
		writePlanError(w, errPlanChanged)
		return
	}

	extendDeadlines(w, writeSpecTimeout+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), writeSpecTimeout)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	before := specHash(sess)
	spec, failure := requirements.Write(ctx, s.provider, sess) // spec is complete also after a failure
	if failure != nil {
		log.Printf("session %s: %v", id, failure)
	}
	sess, err = store.Update(id, func(v *session.Session) error {
		if planHash(v) != in.Hash {
			return errPlanChanged
		}
		if specHash(v) != before {
			return errSpecChanged
		}
		if plan.HashSpec(spec) != before { // an equal one keeps the approval
			setSpec(v, spec)
		}
		return nil
	})
	if err != nil {
		writePlanError(w, err)
		return
	}
	report, err := reportSpec(sess)
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, writtenSpec{report, writeSpecFailure(failure)})
}

// writeSpecFailure returns the sentence for the person, or "" without an error.
func writeSpecFailure(err error) string {
	const stored = " Plain requirements were stored for the criteria that it did not word."
	switch {
	case err == nil:
		return ""
	case errors.Is(err, requirements.ErrNoModel):
		return "Start Ideamill with a model, then write the specification again: there is none now." + stored
	case errors.Is(err, context.DeadlineExceeded):
		return "Write the specification again, or use a faster model: it took too long." + stored
	default:
		return "Write the specification again, or look at the output of Ideamill: the model failed." + stored
	}
}
