package server

import (
	"bytes"
	"errors"
	"log"
	"net/http"

	"github.com/itumor/ideamill/internal/openspec"
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions/{id}/openspec.zip", s.getOpenSpec)
	})
}

// getOpenSpec answers with the saved plan as OpenSpec files. The plan needs no approval,
// because nothing leaves this machine.
func (s *Server) getOpenSpec(w http.ResponseWriter, r *http.Request) {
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
	if len(problemsOf(sess)) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "Correct the errors of the plan first, then download the files.")
		return
	}
	files, err := openSpecFiles(sess)
	if errors.Is(err, openspec.ErrNoRequirement) {
		writeError(w, http.StatusUnprocessableEntity, `Word at least one acceptance criterion as "When X, Y", such as "When the list is empty, the page says so": OpenSpec needs a condition and a result.`)
		return
	}
	if sentence := specSentence(err, "download the files"); sentence != "" {
		writeError(w, http.StatusUnprocessableEntity, sentence)
		return
	}
	// The archive is made in memory, so that an error can still be answered as one.
	var b bytes.Buffer
	if err == nil {
		err = openspec.Zip(&b, files)
	}
	if err != nil {
		log.Printf("session %s: %v", sess.ID, err)
		writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the OpenSpec files could not be made.")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="ideamill-`+sess.ID+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b.Bytes()) // an error means that the browser is gone
}
