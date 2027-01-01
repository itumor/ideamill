package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quickstart"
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

// writeRequirements lets the model word the criteria of the plan and answers with the stored specification.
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
	id := r.PathValue("id")
	// A round, the plan and the evidence change what the model gets here, so they never run side by side.
	step := s.startStep(w, r, id, quickstart.StepRequirements, "write the specification")
	if step == nil {
		return
	}
	defer step.end()
	extendDeadlines(w, writeSpecTimeout+10*time.Second)
	sess, failure, err := s.specStep(step.ctx, id, in.Hash)
	if err != nil {
		step.fail(w, err)
		return
	}
	report, err := reportSpec(sess)
	if err != nil {
		step.fail(w, err)
		return
	}
	failed := writeSpecFailure(failure)
	step.note(failed)
	writeJSON(w, http.StatusOK, writtenSpec{report, failed})
}

// specStep lets the model word the criteria that have no requirement or only a plain one, for the plan with that hash. If
// the model fails or is too slow, what it did not word is stored as plain requirements, and failure says why; err is nil
// then. The decisions that need no requirement and the careful details are stored in the same write.
// The same write notes which answers of the person the model got, if it did not fail.
// If caller is over, nothing is stored. The model works outside of the lock of the Store, so a plan or a
// specification that a person saved meanwhile wins. The caller holds the lock of startRound.
func (s *Server) specStep(caller context.Context, id, hash string) (sess *session.Session, failure, err error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, nil, err
	}
	if sess.Plan == nil {
		return nil, nil, errNoPlan
	}
	if planHash(sess) != hash {
		return nil, nil, errPlanChanged
	}

	ctx, cancel := s.stepContext(caller, writeSpecTimeout)
	defer cancel()
	before, answers := specHash(sess), sess.NewAnswers()
	spec, without, details, failure := requirements.WriteWithDetails(ctx, s.provider, sess) // spec is complete also after a failure
	if err := s.life.Err(); err != nil {                                                    // caller ends with the program too, but it can be a moment later
		return nil, nil, err
	}
	if failure != nil {
		log.Printf("session %s: %v", id, failure)
	}
	sess, err = storeStep(caller, store, id, func(v *session.Session) error {
		if planHash(v) != hash {
			return errPlanChanged
		}
		if specHash(v) != before {
			return errSpecChanged
		}
		if plan.HashSpec(spec) != before { // an equal one keeps the approval
			setSpec(v, spec)
		}
		v.NoteNoRequirement(without) // also beside an equal specification
		v.NoteDetails(details)
		if failure == nil { // otherwise the next writing asks about them again
			v.UseAnswers(answers)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return sess, failure, nil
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
