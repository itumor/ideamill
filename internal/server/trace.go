package server

import (
	"net/http"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/trace"
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions/{id}/trace", s.getTrace)
	})
}

// traceReport is the trace of the present plan with its specification. All of it comes from one reading of the session.
type traceReport struct {
	Hash     string `json:"plan_sha256"`
	SpecHash string `json:"spec_sha256"`
	trace.Trace
}

func (s *Server) getTrace(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, traceReport{hash, plan.HashSpec(spec), trace.Of(sess)})
}
