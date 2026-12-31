package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

// maxBody is the limit of a request body unless a route sets another one.
const maxBody = 1 << 20

// limitBody refuses a body above limit. A body that does not tell its length
// fails while the handler reads it; readJSON answers that with 413 as well.
func limitBody(limit int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > limit {
			writeTooLarge(w, limit)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// readJSON reads the body into v and refuses fields that v does not have. If it returns false, the error is answered.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		// Nothing but space may follow the value.
		if _, err = dec.Token(); errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeTooLarge(w, tooLarge.Limit)
	} else if field, ok := unknownField(err); ok {
		writeError(w, http.StatusBadRequest, "Leave out the unknown field "+field+".")
	} else {
		writeError(w, http.StatusBadRequest, "Send one valid JSON value of the documented form.")
	}
	return false
}

// unknownField returns the quoted name of the field that the decoder refused.
// The package json has no error type for it.
func unknownField(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	return strings.CutPrefix(err.Error(), "json: unknown field ")
}

func writeTooLarge(w http.ResponseWriter, limit int64) {
	writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Send at most %d bytes.", limit))
}

// writeError answers with one sentence that says what to do.
func writeError(w http.ResponseWriter, status int, sentence string) {
	writeJSON(w, status, map[string]string{"error": sentence})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		log.Printf("encode an answer: %v", err)
		status, b = http.StatusInternalServerError, []byte(`{"error": "Look at the output of Ideamill: the answer could not be written."}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(append(b, '\n')) // an error means that the browser is gone
}
