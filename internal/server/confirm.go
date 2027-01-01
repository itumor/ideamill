package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/session"
)

var errNoAssumption = errors.New("the statement is not an assumption of the brief")

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/assumptions/confirm", s.confirmAssumptions)
	})
}

// confirmAssumptions makes decisions of assumptions, word for word, because the person says that they are right. It asks no
// model, and it does all of them or none. The plan and the specification stay as they are.
func (s *Server) confirmAssumptions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Statements []string `json:"statements"` // S4
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Statements) == 0 {
		writeError(w, http.StatusBadRequest, "Name at least one assumption in statements, such as S4.")
		return
	}
	id := r.PathValue("id")
	// A step builds on the brief that it read, so the brief does not change below it.
	if !s.startNamed(w, id, "confirm this again", work{}) {
		return
	}
	defer s.endRound(id)
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Update(id, func(v *session.Session) error { return confirm(v, in.Statements) })
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, sess)
	case errors.Is(err, errNoAssumption):
		writeError(w, http.StatusNotFound, "Load the page again: one of these is not among the assumptions any more, so nothing was confirmed.")
	default:
		writeSessionError(w, err)
	}
}

// confirm moves the assumptions with these numbers to the decisions and notes it as a message of the person.
func confirm(v *session.Session, ids []string) error {
	live := v.Assumptions()
	texts := []string{}
	for _, id := range ids {
		i := slices.IndexFunc(live, func(st session.Statement) bool { return st.ID == id })
		if i < 0 {
			return errNoAssumption
		}
		if !slices.Contains(texts, live[i].Text) {
			texts = append(texts, live[i].Text)
		}
	}

	message := len(v.Messages)
	v.Messages = append(v.Messages, session.Message{Role: "person", Text: confirmation(texts), At: time.Now().UTC().Round(0)})
	if v.Quotes == nil {
		v.Quotes = map[string]session.Quote{}
	}
	for _, text := range texts {
		same := func(other string) bool { return session.SameText(other, text) }
		v.Brief.Assumptions = slices.DeleteFunc(v.Brief.Assumptions, same)
		if !slices.ContainsFunc(v.Brief.Decisions, func(d session.Decision) bool { return same(d.What) }) {
			v.Brief.Decisions = append(v.Brief.Decisions, session.Decision{What: text})
			v.Quotes[text] = session.Quote{Said: text}
		}
	}
	v.NumberStatements(message, nil)
	withdraw(v) // nobody has to answer any more what counts in place of a refuted one
	return nil
}

// confirmation is what the person says with the button. Each assumption begins a line, because the page finds the name of a
// part of the proposal there. One has the words that the page sent before there was this call.
func confirmation(texts []string) string {
	if len(texts) == 1 {
		return "Yes, this assumption is right: " + inOneLine(texts[0])
	}
	lines := []string{"Yes, these assumptions are right:"}
	for _, text := range texts {
		lines = append(lines, inOneLine(text))
	}
	return strings.Join(lines, "\n")
}
