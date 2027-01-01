package server

import (
	"errors"
	"net/http"

	"github.com/itumor/ideamill/internal/session"
)

var errNoEntry = errors.New("the statement has no entry in no_requirement")

func init() {
	register(func(s *Server) {
		s.handle("DELETE /api/sessions/{id}/no_requirement/{statement}", s.needRequirement)
	})
}

// needRequirement takes a decision out of those that need no requirement, because the person says so. Then its gap counts,
// and the model cannot put it back. The plan, the specification and their approval stay as they are.
func (s *Server) needRequirement(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Update(r.PathValue("id"), func(v *session.Session) error {
		if !v.RequireRequirement(r.PathValue("statement")) {
			return errNoEntry
		}
		return nil
	})
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, sess)
	case errors.Is(err, errNoEntry):
		writeError(w, http.StatusNotFound, "Load the page again: this statement is not among the decisions without a requirement.")
	default:
		writeSessionError(w, err)
	}
}
