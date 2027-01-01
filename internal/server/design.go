package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"time"

	"github.com/itumor/ideamill/internal/design"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

// designTimeout is for one question to the model with one more try.
const designTimeout = 2 * modelTimeout

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/design", s.writeDesign)
	})
}

// writeDesign lets the model write the technical design and answers with the stored specification. If the model fails, the
// answer says so in failed.
func (s *Server) writeDesign(w http.ResponseWriter, r *http.Request) {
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
	// A round, the plan, the evidence and the requirements change what the model gets here, so they never run side by side.
	step := s.startStep(w, r, id, quickstart.StepDesign, "write the design")
	if step == nil {
		return
	}
	defer step.end()
	extendDeadlines(w, designTimeout+10*time.Second)
	sess, failure, err := s.designStep(step.ctx, id, in.Hash)
	if err != nil {
		step.fail(w, err)
		return
	}
	report, err := reportSpec(sess)
	if err != nil {
		step.fail(w, err)
		return
	}
	failed := writeDesignFailure(failure, report.Spec.Design != nil)
	step.note(failed)
	writeJSON(w, http.StatusOK, writtenSpec{report, failed})
}

// designStep lets the model write the technical design of the plan with that hash, which must have requirements. If the
// model fails, nothing is stored: then failure says why, err is nil, and the session is the one that is stored. The model
// works outside of the lock of the Store, so a plan or a specification that a person saved meanwhile wins. The caller holds
// the lock of startRound.
func (s *Server) designStep(caller context.Context, id, hash string) (sess *session.Session, failure, err error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, nil, err
	}
	before := specHash(sess)
	switch {
	case sess.Plan == nil:
		return nil, nil, errNoPlan
	case planHash(sess) != hash:
		return nil, nil, errPlanChanged
	case before == "":
		return nil, nil, errNoSpec
	}

	ctx, cancel := s.stepContext(caller, designTimeout)
	defer cancel()
	written, code, failure := design.Write(ctx, s.provider, sess)
	unchanged := func(v *session.Session) error {
		if planHash(v) != hash {
			return errPlanChanged
		}
		if specHash(v) != before {
			return errSpecChanged
		}
		return nil
	}
	if failure != nil {
		log.Printf("session %s: %v", id, failure)
		if err := caller.Err(); err != nil {
			return nil, nil, fmt.Errorf("write the design: %w", err)
		}
		if sess, err = store.Get(id); err == nil {
			err = unchanged(sess)
		}
	} else {
		sess, err = storeStep(caller, store, id, func(v *session.Session) error {
			if err := unchanged(v); err != nil {
				return err
			}
			next := v.Specs[hash]
			next.Design = &written
			// Other code gives other links in design.md, so that needs a new approval too.
			if plan.HashSpec(next) != before || !reflect.DeepEqual(v.DesignCode[hash], code) {
				setSpec(v, next)
				v.DesignCode[hash] = code
			}
			return nil
		})
	}
	if err != nil {
		return nil, nil, err
	}
	return sess, failure, nil
}

// writeDesignFailure returns the sentence for the person, or "" without an error. kept says that there is an older design.
func writeDesignFailure(err error, kept bool) string {
	stays := " The specification stays without a technical design."
	if kept {
		stays = " The technical design stays as it was."
	}
	switch {
	case err == nil:
		return ""
	case errors.Is(err, design.ErrNoModel):
		return "Start Ideamill with a model, then write the specification again: there is none now." + stays
	case errors.Is(err, context.DeadlineExceeded):
		return "Write the specification again, or use a faster model: the design took too long." + stays
	default:
		return "Write the specification again, or look at the output of Ideamill: the model gave no usable design." + stays
	}
}

// noteEdited remembers that a person looked at the design for the present plan when they changed it.
func noteEdited(v *session.Session, old, next plan.Spec) {
	if next.Design == nil || reflect.DeepEqual(old.Design, next.Design) {
		return
	}
	hash := planHash(v)
	code := v.DesignCode[hash]
	code.Plan = hash
	if code.Evidence == nil {
		code.Evidence = []session.Evidence{}
	}
	v.DesignCode[hash] = code
}

// designEvidenceProblems checks the design against the evidence that it was written with.
func designEvidenceProblems(v *session.Session, spec plan.Spec) []plan.Problem {
	if spec.Design == nil {
		return nil
	}
	known := []string{}
	for _, e := range v.DesignCode[planHash(v)].Evidence {
		known = append(known, e.ID)
	}
	return plan.CheckDesignEvidence(*spec.Design, known)
}
