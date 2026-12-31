package server

import (
	"errors"
	"net/http"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

var (
	errNoSpec      = errors.New("the plan has no specification")
	errSpecChanged = errors.New("the specification changed meanwhile")
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions/{id}/spec", s.getSpec)
		s.handle("PUT /api/sessions/{id}/spec", s.saveSpec)
	})
}

// specReport is the specification of the present plan. All of it comes from one reading of the session.
type specReport struct {
	Hash     string         `json:"plan_sha256"`
	SpecHash string         `json:"spec_sha256"`
	Spec     plan.Spec      `json:"spec"`
	Problems []plan.Problem `json:"problems"` // they do not block the approval
}

func (s *Server) getSpec(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeSpec(w, sess)
}

// saveSpec stores the requirements and the design that the person edited, also with problems, so that no work
// gets lost. It replaces only the specification that the page showed, for the plan that it showed.
func (s *Server) saveSpec(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash     string     `json:"plan_sha256"`
		SpecHash string     `json:"spec_sha256"` // empty if there was none
		Spec     *plan.Spec `json:"spec"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Hash == "" || in.Spec == nil {
		writeError(w, http.StatusBadRequest, "Send the whole spec and the plan_sha256 of the plan that it belongs to.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Update(r.PathValue("id"), func(v *session.Session) error {
		if v.Plan == nil {
			return errNoPlan
		}
		if planHash(v) != in.Hash {
			return errPlanChanged
		}
		if specHash(v) != in.SpecHash {
			return errSpecChanged
		}
		next, err := plan.ReplaceSpec(*v.Plan, v.Specs[in.Hash], *in.Spec, v.LastScenarios)
		if err != nil {
			return err
		}
		if plan.HashSpec(next) == in.SpecHash {
			return nil // keeps the approval
		}
		old := v.Specs[in.Hash]
		setSpec(v, next)
		noteEdited(v, old, next)
		return nil
	})
	if errors.Is(err, plan.ErrSpecNumber) {
		writeError(w, http.StatusBadRequest, "Use lower numbers for the requirements, the scenarios and last.")
		return
	}
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeSpec(w, sess)
}

// setSpec stores the specification of the present plan and takes the approval back, as setPlan does.
func setSpec(v *session.Session, next plan.Spec) {
	hash := planHash(v)
	// The old one too: it has the numbers of the scenarios that go away now.
	v.LastScenarios = plan.LastScenarios(plan.LastScenarios(v.LastScenarios, v.Specs[hash]), next)
	v.Specs[hash] = next
	if next.Design == nil {
		delete(v.DesignCode, hash)
	}
	v.RaiseCritical(*v.Plan, next)
	v.Stage = session.StagePlanned
}

func writeSpec(w http.ResponseWriter, v *session.Session) {
	report, err := reportSpec(v)
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func reportSpec(v *session.Session) (specReport, error) {
	if v.Plan == nil {
		return specReport{}, errNoPlan
	}
	hash := planHash(v)
	spec, ok := v.Specs[hash]
	if !ok {
		return specReport{}, errNoSpec
	}
	problems := append([]plan.Problem{}, plan.CheckSpec(*v.Plan, spec)...)
	problems = append(problems, designEvidenceProblems(v, spec)...)
	return specReport{hash, plan.HashSpec(spec), spec, problems}, nil
}

// specHash returns "" if the present plan has no specification.
func specHash(v *session.Session) string {
	spec, ok := v.Specs[planHash(v)]
	if !ok {
		return ""
	}
	return plan.HashSpec(spec)
}
