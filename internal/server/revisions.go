package server

import (
	"net/http"

	"github.com/itumor/ideamill/internal/quality/compare"
	"github.com/itumor/ideamill/internal/session"
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions/{id}/revisions", s.getRevisions)
	})
}

// revisionReport is a report with the hash that names it in the address of a comparison.
type revisionReport struct {
	Hash string `json:"hash"`
	session.Report
}

// getRevisions returns the reports of all revisions, the newest first, or what is different from revision a to b.
func (s *Server) getRevisions(w http.ResponseWriter, r *http.Request) {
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
	query := r.URL.Query()
	if !query.Has("a") && !query.Has("b") {
		out := []revisionReport{}
		for _, key := range sess.ReportsByAge() {
			out = append(out, revisionReport{key, sess.Reports[key]})
		}
		writeJSON(w, http.StatusOK, map[string]any{"revisions": out})
		return
	}
	a, b := query.Get("a"), query.Get("b")
	if a == "" || b == "" {
		writeError(w, http.StatusBadRequest, "Send the hashes of two revisions, a for the one before and b for the one after.")
		return
	}
	before, okA := sess.Reports[a]
	after, okB := sess.Reports[b]
	if !okA || !okB {
		writeError(w, http.StatusNotFound, "Load the page again and choose two revisions from the table: one of these does not exist.")
		return
	}
	writeJSON(w, http.StatusOK, compare.Reports(before, after))
}
