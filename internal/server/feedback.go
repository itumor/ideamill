package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/feedback"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

var (
	errNotPublished    = errors.New("the session is not published")
	errNoSuchTicket    = errors.New("the plan has no such ticket")
	errNoSuchFeedback  = errors.New("the session has no such feedback")
	errNothingToAnswer = errors.New("the feedback has no open question")
)

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/feedback", s.takeFeedback)
	})
}

// feedbackRequest is new feedback, or with Answers the answer to what Ideamill asked back.
type feedbackRequest struct {
	Text    string `json:"text"`
	Ticket  string `json:"ticket"`  // key of the ticket, empty for the whole
	Answers string `json:"answers"` // number of the feedback whose question the text answers, such as F1
}

// takeFeedback runs one round about what the person said and stores their words with what the model made of them.
// An error stores nothing; the page keeps the words.
func (s *Server) takeFeedback(w http.ResponseWriter, r *http.Request) {
	var in feedbackRequest
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeError(w, http.StatusBadRequest, "Say how it is first: the text is empty.")
		return
	}
	if in.Answers != "" && in.Ticket != "" {
		writeError(w, http.StatusBadRequest, "Leave out the ticket: an answer belongs to the ticket of its question.")
		return
	}
	said := time.Now().UTC().Round(0) // before the model works; without a monotonic part, as in the file
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// Two answers to one question never run side by side, and no new plan is made meanwhile.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then send your words again.")
		return
	}
	defer s.endRound(id)
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	entry, err := feedbackFor(sess, in, said)
	if err != nil {
		writeFeedbackError(w, err)
		return
	}
	if s.provider == nil {
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model.")
		return
	}

	extendDeadlines(w, roundTimeout)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	entry, err = feedback.Round(ctx, s.provider, sess, entry)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writeError(w, http.StatusBadGateway, "Try again, or look at the output of Ideamill: the model gave no usable answer.")
		return
	}
	sess, err = store.Update(id, func(v *session.Session) error {
		// The plan can be edited while the model works.
		if _, err := feedbackFor(v, in, said); err != nil {
			return err
		}
		if in.Answers != "" {
			v.Feedback[in.Answers] = entry
		} else {
			v.AddFeedback(entry)
		}
		return nil
	})
	if err != nil {
		writeFeedbackError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// feedbackFor returns the entry with the new words in it, or why the session does not take them.
func feedbackFor(sess *session.Session, in feedbackRequest, said time.Time) (session.Feedback, error) {
	if sess.Stage != session.StagePublished {
		return session.Feedback{}, errNotPublished
	}
	if in.Answers != "" {
		entry, ok := sess.Feedback[in.Answers]
		if !ok {
			return session.Feedback{}, errNoSuchFeedback
		}
		if entry.Question == "" || entry.Answer != "" {
			return session.Feedback{}, errNothingToAnswer
		}
		entry.Answer, entry.Answered = in.Text, &said
		return entry, nil
	}
	if in.Ticket != "" && (sess.Plan == nil || !slices.ContainsFunc(sess.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == in.Ticket })) {
		return session.Feedback{}, errNoSuchTicket
	}
	return session.Feedback{Ticket: in.Ticket, Said: in.Text, At: said}, nil
}

func writeFeedbackError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNotPublished):
		writeError(w, http.StatusConflict, "Publish the plan first: Ideamill asks how it is only about a published plan.")
	case errors.Is(err, errNoSuchTicket):
		writeError(w, http.StatusNotFound, "Load the page again and choose a ticket of the plan: this one is not in it.")
	case errors.Is(err, errNoSuchFeedback):
		writeError(w, http.StatusNotFound, "Load the page again: the session has no such feedback.")
	case errors.Is(err, errNothingToAnswer):
		writeError(w, http.StatusConflict, "Load the page again: this feedback has no open question.")
	default:
		writeSessionError(w, err)
	}
}
