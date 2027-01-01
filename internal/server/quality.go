package server

import (
	"net/http"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
)

func init() {
	register(func(s *Server) {
		// Run has refused a rubric that cannot be used already.
		if rubric, err := quality.Load(s.cfg.Rubric); err == nil {
			s.rubric = &rubric
		}
		s.handle("GET /api/sessions/{id}/quality", s.getQuality)
	})
}

// qualityReport is the score of the present plan with its specification. All of it comes from one reading of the session.
type qualityReport struct {
	Hash     string `json:"plan_sha256"`
	SpecHash string `json:"spec_sha256"`
	quality.Report
	Checks []quality.Mandatory `json:"checks"` // all of them, also those that pass
}

// getQuality computes the report anew at each call and stores nothing.
func (s *Server) getQuality(w http.ResponseWriter, r *http.Request) {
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
	if sess.Plan == nil {
		writePlanError(w, errNoPlan)
		return
	}
	hash := planHash(sess)
	spec, ok := sess.Specs[hash]
	if !ok {
		writePlanError(w, errNoSpec)
		return
	}
	if s.rubric == nil {
		writeError(w, http.StatusInternalServerError, "Correct the file that --rubric names and start Ideamill again.")
		return
	}
	writeJSON(w, http.StatusOK, qualityReport{
		Hash: hash, SpecHash: plan.HashSpec(spec), Report: quality.Check(quality.Input{Session: sess}, *s.rubric, nil),
		Checks: quality.MandatoryChecks(sess, s.rubric),
	})
}
