package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

const (
	modelTimeout = 5 * time.Minute // for one call of the model
	// A round asks the model a second time after a bad answer.
	roundTimeout = 2*modelTimeout + time.Minute
)

func init() {
	register(func(s *Server) {
		// Run has refused a wrong choice already. Without Run it means no model.
		if p, err := newProvider(s.cfg); err == nil {
			s.provider = p
		}
		s.handle("POST /api/sessions/{id}/messages", s.sendMessage)
	})
}

// newProvider returns the model that --llm names. An empty name means claude.
func newProvider(cfg Config) (llm.Provider, error) {
	switch cfg.LLM {
	case "", "claude":
		return &llm.Claude{Model: cfg.Model, Timeout: modelTimeout}, nil
	case "fake":
		if cfg.Model == "" {
			return nil, errors.New("check --model: with --llm fake it is the path of the file with the answers")
		}
		p, err := llm.NewFake(cfg.Model)
		if err != nil {
			return nil, fmt.Errorf("check --model: %w", err)
		}
		return p, nil
	}
	return nil, fmt.Errorf("check --llm: use claude or fake, not %q", cfg.LLM)
}

// sendMessage takes what the person typed and runs one round.
func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeError(w, http.StatusBadRequest, "Write a message first: this one is empty.")
		return
	}
	s.runRound(w, r, in.Text)
}

// runRound runs one round of the interview with text and answers with the session. The
// model works outside of the lock of the Store, so that the session can be read and
// renamed meanwhile.
func (s *Server) runRound(w http.ResponseWriter, r *http.Request, text string) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// Before the session is read, so that a round always builds on the one before.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait for the answer to the last message, then send this one again.")
		return
	}
	defer s.endRound(id)
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if s.provider == nil {
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model: set --llm to claude, or to fake with a file in --model.")
		return
	}

	extendDeadlines(w, roundTimeout)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// A round takes longer than the end of the program waits.
	defer context.AfterFunc(s.life, cancel)()
	result, err := interview.Round(ctx, s.provider, sess, text)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writeError(w, http.StatusBadGateway, "Try again, or look at the output of Ideamill: the model gave no usable answer.")
		return
	}
	sess, err = store.Update(id, func(v *session.Session) error {
		v.Messages = append(v.Messages, result.Messages...)
		v.Questions = result.Questions
		v.Brief = result.Brief
		return nil
	})
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// startRound reports whether the session was free. Then endRound must follow.
func (s *Server) startRound(id string) bool {
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	if s.rounds[id] {
		return false
	}
	s.rounds[id] = true
	return true
}

func (s *Server) endRound(id string) {
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	delete(s.rounds, id)
}
