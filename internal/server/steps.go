package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/session"
)

// The steps from an idea to a finished specification are functions of their own, so that the program can run them without
// a request: interviewStep, repoStep, evidenceStep, assumptionsStep, planStep, settleStep, specStep, designStep, reviewStep and
// improveStep. quick.go runs them one after the other. Each one gets a context and the id of the session, and returns the stored session or an error.
//
// A step does not take the lock of startRound, so that a caller can hold it for several steps in a row. Whoever calls a
// step takes the lock first and gives it back with endRound. Only repoStep also works without it: a person can choose
// another repo while the model works, and the other steps look after that themselves.
//
// A step ends with its context, with the program and at its own time limit. The routes of the page take that context from
// startStep in running.go, so it does not end with the request; only repoStep gets the one of the request. When it is over,
// nothing is stored, see storeStep. Only improveStep stores its best revision then, because that is how a person stops it.

// stepError is an error of a step together with what a route answers because of it.
type stepError struct {
	status   int
	sentence string // says what to do
	err      error  // the cause, or nil
}

func (e *stepError) Error() string {
	if e.err == nil {
		return e.sentence
	}
	return e.err.Error()
}

func (e *stepError) Unwrap() error { return e.err }

// errNoProvider is for the steps that cannot begin without a model.
var errNoProvider = &stepError{status: http.StatusServiceUnavailable, sentence: "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model."}

// writeStepError answers with the error of a step.
func writeStepError(w http.ResponseWriter, err error) {
	var known *stepError
	switch {
	case errors.As(err, &known):
		writeError(w, known.status, known.sentence)
	case errors.Is(err, context.Canceled): // whoever made the request is gone, so this is no fault to log
		writeError(w, http.StatusBadGateway, "Try again: the call ended before its work was done, so nothing was stored.")
	default:
		writeQualityError(w, err) // knows the errors of plans, specifications and sessions too
	}
}

// writeAnyStepError is writeStepError that also knows the error of the accepted rules, which only the plan reads.
func writeAnyStepError(w http.ResponseWriter, err error) {
	if errors.Is(err, errRules) {
		writeLessonsError(w, err)
		return
	}
	writeStepError(w, err)
}

// writeStep answers with the session that a step stored, or with its error.
func writeStep(w http.ResponseWriter, sess *session.Session, err error) {
	if err != nil {
		writeStepError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// openSession returns the Store and the session as it is stored now.
func (s *Server) openSession(id string) (*session.Store, *session.Session, error) {
	store, err := s.sessions()
	if err != nil {
		return nil, nil, err
	}
	sess, err := store.Get(id)
	if err != nil {
		return nil, nil, err
	}
	return store, sess, nil
}

// stepContext returns the context for the work of a step, which ends with ctx, with the program and after limit.
func (s *Server) stepContext(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	stop := context.AfterFunc(s.life, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// storeStep is store.Update for the result of a step. It stores nothing if ctx is over. ctx is the context of the caller and
// not the one of stepContext, because requirements are stored also when the model reached the time limit of the step.
func storeStep(ctx context.Context, store *session.Store, id string, change func(*session.Session) error) (*session.Session, error) {
	return store.Update(id, func(v *session.Session) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return change(v)
	})
}
