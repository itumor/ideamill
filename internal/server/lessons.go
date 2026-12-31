package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/itumor/ideamill/internal/lessons"
	"github.com/itumor/ideamill/internal/session"
)

// lessonsRound takes the place of a session id in startRound. No id looks like it.
const lessonsRound = "lessons"

func init() {
	register(func(s *Server) {
		s.handle("GET /api/lessons", s.listLessons)
		s.handle("POST /api/lessons", s.lookForLessons)
		s.handle("POST /api/lessons/{id}/accept", s.decideLesson((*lessons.Book).Accept))
		s.handle("POST /api/lessons/{id}/reject", s.decideLesson((*lessons.Book).Reject))
		s.handle("POST /api/lessons/{id}/off", s.decideLesson((*lessons.Book).TurnOff))
	})
}

// lessonsAnswer is everything that the page shows about the rules.
type lessonsAnswer struct {
	Rules      []lessonEntry      `json:"rules"` // the oldest first
	Comparison lessons.Comparison `json:"comparison"`
}

// lessonEntry is a rule with the results of the tickets whose plan was made without it and with it.
type lessonEntry struct {
	lessons.Rule
	Before lessons.Count `json:"before"`
	After  lessons.Count `json:"after"`
}

// lessonBook returns the only Book of this server and opens it at the first use, as sessions does with the Store.
func (s *Server) lessonBook() (*lessons.Book, error) {
	s.lessonsMu.Lock()
	defer s.lessonsMu.Unlock()
	if s.lessons == nil {
		b, err := lessons.Open(s.cfg.Data)
		if err != nil {
			return nil, err
		}
		s.lessons = b
	}
	return s.lessons, nil
}

// activeLessons returns the texts of the rules that count for a new plan, and their ids for the session.
func (s *Server) activeLessons() ([]string, session.KeySet, error) {
	book, err := s.lessonBook()
	if err != nil {
		return nil, nil, err
	}
	active, err := book.Active()
	if err != nil {
		return nil, nil, err
	}
	texts, ids := []string{}, session.KeySet{}
	for _, rule := range active {
		texts = append(texts, rule.Text)
		ids[rule.ID] = true
	}
	return texts, ids, nil
}

// lessonParts returns the Book and the sessions that can be read. If it returns false, the error is answered.
func (s *Server) lessonParts(w http.ResponseWriter) (*lessons.Book, []*session.Session, bool) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return nil, nil, false
	}
	book, err := s.lessonBook()
	if err != nil {
		writeLessonsError(w, err)
		return nil, nil, false
	}
	sessions, ok := allSessions(w, store)
	return book, sessions, ok
}

func (s *Server) listLessons(w http.ResponseWriter, r *http.Request) {
	if book, sessions, ok := s.lessonParts(w); ok {
		writeLessons(w, book, sessions)
	}
}

func writeLessons(w http.ResponseWriter, book *lessons.Book, sessions []*session.Session) {
	all, err := book.List()
	if err != nil {
		writeLessonsError(w, err)
		return
	}
	out := lessonsAnswer{Rules: make([]lessonEntry, 0, len(all)), Comparison: lessons.Compare(sessions)}
	for _, rule := range all {
		before, after := lessons.Effect(rule.ID, sessions)
		out.Rules = append(out.Rules, lessonEntry{rule, before, after})
	}
	writeJSON(w, http.StatusOK, out)
}

// lookForLessons lets the model propose rules from the results of the tickets and answers with all rules.
func (s *Server) lookForLessons(w http.ResponseWriter, r *http.Request) {
	if !readJSON(w, r, &struct{}{}) {
		return
	}
	if !s.startRound(lessonsRound) {
		writeError(w, http.StatusConflict, "Wait until Ideamill has finished looking for rules, then load the page again.")
		return
	}
	defer s.endRound(lessonsRound)
	book, sessions, ok := s.lessonParts(w)
	if !ok {
		return
	}
	if s.provider == nil {
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model.")
		return
	}
	// A broken file is no fault of the model, so it is not told as one.
	if _, err := book.List(); err != nil {
		writeLessonsError(w, err)
		return
	}

	extendDeadlines(w, roundTimeout)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	_, err := lessons.Propose(ctx, s.provider, book, sessions)
	if errors.Is(err, lessons.ErrTooFew) {
		writeLessonsError(w, err)
		return
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("rules: %v", err)
		}
		writeError(w, http.StatusBadGateway, "Try again, or look at the output of Ideamill: no rules could be proposed.")
		return
	}
	writeLessons(w, book, sessions)
}

// decideLesson is the route of a decision. It answers with all rules.
func (s *Server) decideLesson(decide func(*lessons.Book, string) (lessons.Rule, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !readJSON(w, r, &struct{}{}) {
			return
		}
		book, sessions, ok := s.lessonParts(w)
		if !ok {
			return
		}
		if _, err := decide(book, r.PathValue("id")); err != nil {
			writeLessonsError(w, err)
			return
		}
		writeLessons(w, book, sessions)
	}
}

func writeLessonsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, lessons.ErrNotFound):
		writeError(w, http.StatusNotFound, "Load the page again: there is no such rule.")
	case errors.Is(err, lessons.ErrTooFew):
		writeError(w, http.StatusConflict, fmt.Sprintf("Wait for more results: a rule needs at least %d tickets that were merged or got stuck, and one of them that got stuck.", lessons.MinTickets))
	case errors.Is(err, lessons.ErrFull):
		writeError(w, http.StatusConflict, fmt.Sprintf("Turn off a rule first: %d are accepted, and more are not possible.", lessons.MaxAccepted))
	case errors.Is(err, lessons.ErrAccepted):
		writeError(w, http.StatusConflict, "Turn the rule off if you do not want it: it was accepted already.")
	case errors.Is(err, lessons.ErrNotAccepted):
		writeError(w, http.StatusConflict, "Load the page again: the rule is not accepted, so it cannot be turned off.")
	default:
		log.Printf("rules: %v", err)
		writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the file with the rules could not be used.")
	}
}
