package server

import (
	"errors"
	"io"
	"net/http"

	"github.com/itumor/ideamill/internal/notes"
)

const maxNotes = 1 << 20

func init() {
	register(func(s *Server) {
		s.handleLimit("POST /api/sessions/{id}/notes", maxNotes, s.sendNotes)
	})
}

// sendNotes takes a file as the body and runs one round with its text. The name in the
// query tells the format by its ending and is used for nothing else.
func (s *Server) sendNotes(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeTooLarge(w, tooLarge.Limit)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "Send the file again: it did not arrive completely.")
		return
	}
	text, err := notes.Read(r.URL.Query().Get("name"), data)
	switch {
	case err == nil:
		s.runRound(w, r, text)
	case errors.Is(err, notes.ErrEnding):
		writeError(w, http.StatusUnsupportedMediaType, "Choose a .txt, .md, .vtt or .srt file, or paste the text.")
	case errors.Is(err, notes.ErrEmpty):
		writeError(w, http.StatusBadRequest, "Choose a file with text in it: this one has none.")
	default:
		writeError(w, http.StatusBadRequest, "Save the notes as a text file in UTF-8 and send them again: this file is not readable text.")
	}
}
