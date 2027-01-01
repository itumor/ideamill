package server

import (
	"errors"
	"net/http"

	"github.com/itumor/ideamill/internal/session"
)

var errNoDetail = errors.New("the requirement has no entry in details")

func init() {
	register(func(s *Server) {
		s.handle("DELETE /api/sessions/{id}/details/{requirement}", s.refuseDetail)
	})
}

// refuseDetail takes a requirement out of the careful details, because the person says that nobody needs it. Then its gap
// counts, and the model cannot put it back. The plan, the specification and their approval stay as they are.
func (s *Server) refuseDetail(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Update(r.PathValue("id"), func(v *session.Session) error {
		if !v.RefuseDetail(r.PathValue("requirement")) {
			return errNoDetail
		}
		return nil
	})
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, sess)
	case errors.Is(err, errNoDetail):
		writeError(w, http.StatusNotFound, "Load the page again: this requirement is not among those that Ideamill added.")
	default:
		writeSessionError(w, err)
	}
}
