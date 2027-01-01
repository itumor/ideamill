package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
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
		if p, err := reviewerFrom(s.cfg, os.Getenv); err == nil {
			s.reviewer = p
		}
		s.handle("POST /api/sessions/{id}/messages", s.sendMessage)
	})
}

// newProvider returns the model that --llm names. An empty name means claude.
// Keys come straight from the environment, so that no Config holds one.
func newProvider(cfg Config) (llm.Provider, error) {
	return providerFrom(cfg, os.Getenv)
}

// CheckProvider returns the error with which Run would refuse the choice of the
// model, or of the one for the review. The key of anthropic is read with getenv.
func CheckProvider(cfg Config, getenv func(string) string) error {
	if _, err := providerFrom(cfg, getenv); err != nil {
		return err
	}
	_, err := reviewerFrom(cfg, getenv)
	return err
}

// ProviderFor returns the model that cfg names, as Run would use it, for a command that asks a
// model without a server. The key of anthropic is read with getenv.
func ProviderFor(cfg Config, getenv func(string) string) (llm.Provider, error) {
	return providerFrom(cfg, getenv)
}

// providerFrom is the only place that decides whether a choice is usable.
func providerFrom(cfg Config, getenv func(string) string) (llm.Provider, error) {
	switch cfg.LLM {
	case "", "claude":
		return &llm.Claude{Model: cfg.Model, Timeout: modelTimeout, WithoutSettings: true}, nil
	case "anthropic":
		p, err := llm.NewAnthropic(getenv(llm.AnthropicKeyVariable), cfg.Model)
		if err != nil {
			return nil, err // not p: a nil *llm.Anthropic in a Provider is not nil
		}
		return p, nil
	case "openai":
		p, err := llm.NewOpenAI(cfg.LLMURL, cfg.Model)
		if err != nil {
			return nil, fmt.Errorf("check --llm openai: %w", err)
		}
		return p, nil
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
	return nil, fmt.Errorf("check --llm: use claude, anthropic, openai or fake, not %q", cfg.LLM)
}

// reviewerFrom returns the model of --review-model at the same provider, or nil if none is named.
func reviewerFrom(cfg Config, getenv func(string) string) (llm.Provider, error) {
	if cfg.ReviewModel == "" {
		return nil, nil
	}
	other := cfg
	other.Model = cfg.ReviewModel
	// The page tells by --model alone where the words go, so it must not promise that they stay on this machine.
	place := llm.SendsTo(other.LLM, other.LLMURL, other.Model)
	if place != "" && llm.SendsTo(cfg.LLM, cfg.LLMURL, cfg.Model) == "" {
		return nil, fmt.Errorf("check --review-model: name a model that runs on this machine, as that of --model does, because %q sends your words to %s", cfg.ReviewModel, place)
	}
	p, err := providerFrom(other, getenv)
	if err != nil {
		return nil, fmt.Errorf("check --review-model, which is used in place of --model: %w", err)
	}
	return p, nil
}

// reviewModel returns the model that reviews a specification, or nil without a usable one.
func (s *Server) reviewModel() llm.Provider {
	if s.cfg.ReviewModel == "" {
		return s.provider
	}
	return s.reviewer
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

// runRound runs one round of the interview with text and answers with the session.
func (s *Server) runRound(w http.ResponseWriter, r *http.Request, text string) {
	id := r.PathValue("id")
	// Before the session is read, so that a round always builds on the one before.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait for the answer to the last message, then send this one again.")
		return
	}
	defer s.endRound(id)
	extendDeadlines(w, roundTimeout+10*time.Second)
	sess, err := s.interviewStep(r.Context(), id, text)
	writeStep(w, sess, err)
}

// interviewStep runs one round of the interview with what the person said and returns the stored session, see interviewRound.
func (s *Server) interviewStep(caller context.Context, id, text string) (*session.Session, error) {
	sess, _, err := s.interviewRound(caller, id, text)
	return sess, err
}

// interviewRound is interviewStep for a caller that also needs the verdict, which the session does not keep. The model works
// outside of the lock of the Store, so that the session can be read and renamed meanwhile. The caller holds the lock of startRound.
func (s *Server) interviewRound(caller context.Context, id, text string) (*session.Session, *interview.Result, error) {
	store, before, err := s.openSession(id) // before is what the model sees
	if err != nil {
		return nil, nil, err
	}
	if s.provider == nil {
		return nil, nil, errNoProvider
	}

	ctx, cancel := s.stepContext(caller, roundTimeout)
	defer cancel()
	result, err := interview.Round(ctx, s.provider, before, text)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			log.Printf("session %s: %v", id, err)
		}
		return nil, nil, &stepError{http.StatusBadGateway, "Try again, or look at the output of Ideamill: the model gave no usable answer.", err}
	}
	sess, err := storeStep(caller, store, id, func(v *session.Session) error {
		message := len(v.Messages) // the index of what the person said
		v.Messages = append(v.Messages, result.Messages...)
		v.Questions = result.Questions
		v.Brief = result.Brief
		v.NumberStatements(message, result.Replaced)
		v.Quotes = result.Quotes
		v.Proposal = result.Proposal
		storeFacts(v, before, result.Facts)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return sess, result, nil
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
