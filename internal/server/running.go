package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

// What works for a session beside the steps that package quickstart names.
const (
	workQuick    = "quick"    // a run through all steps
	workFeedback = "feedback" // a round about what the person said of the result
	workChanges  = "changes"  // proposals for changes of the plan, or taking them over
	workSettle   = "settle"   // answers to the open questions
)

// untilOver says for each name what has to happen before something else can begin. It follows the word "until".
var untilOver = map[string]string{
	quickstart.StepInterview:    "the last message is answered",
	quickstart.StepPlan:         "the plan is made",
	quickstart.StepCode:         "the code is read",
	quickstart.StepAssumptions:  "the assumptions are checked",
	quickstart.StepRequirements: "the requirements are written",
	quickstart.StepDesign:       "the design is written",
	quickstart.StepReview:       "the specification is reviewed",
	quickstart.StepImprove:      "the specification is improved",
	workQuick:                   "the run through all steps has ended",
	workFeedback:                "the feedback is worked through",
	workChanges:                 "the changes of the plan are ready",
	workSettle:                  "the open questions are settled",
}

// sendAgain is what a person does with a message that was refused.
const sendAgain = "send this again"

// errStepStopped is the cause with which a person ends a step of the page.
var errStepStopped = &stepError{status: http.StatusConflict, sentence: "Start this step again when you want it: you stopped it, so nothing of it was stored."}

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions/{id}/step", s.getStep)
		s.handle("POST /api/sessions/{id}/step/stop", s.stopStep)
	})
}

// work is what holds the lock of startRound for a session.
type work struct {
	name  string // empty for a lock without a name
	began time.Time
	stop  context.CancelCauseFunc // nil if stopStep must leave it alone
}

// takeRound takes the lock of startRound for next and returns nil, or returns what holds it. Then endRound must follow.
func (s *Server) takeRound(id string, next *work) (holder *work) {
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	if holder := s.rounds[id]; holder != nil {
		return holder
	}
	s.rounds[id] = next
	if next.name != "" {
		delete(s.problems, id) // it was about the work before this one
	}
	return nil
}

// startRound reports whether the session was free. Then endRound must follow. The lock has no name.
func (s *Server) startRound(id string) bool { return s.takeRound(id, &work{}) == nil }

func (s *Server) endRound(id string) {
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	delete(s.rounds, id)
}

// startNamed is startRound for work with a name. If the session is not free, it answers with 409 and returns false: then is
// what the person can do later, such as "make the plan".
func (s *Server) startNamed(w http.ResponseWriter, id, then string, next work) bool {
	next.began = time.Now().UTC().Round(0)
	holder := s.takeRound(id, &next)
	if holder == nil {
		return true
	}
	writeError(w, http.StatusConflict, busySentence(holder.name, then))
	return false
}

// busySentence says what to wait for. Without a known name it cannot say what works.
func busySentence(name, then string) string {
	until, known := untilOver[name]
	switch {
	case known:
		return "Wait until " + until + ", then " + then + "."
	case then == sendAgain:
		return "Wait for the answer to the last message, then send this one again."
	}
	return "Wait until the model has finished its work for this session, then " + then + "."
}

// pageStep is a step that the page started and that goes on without it.
type pageStep struct {
	s       *Server
	id      string
	ctx     context.Context // for the step
	stop    context.CancelCauseFunc
	unlife  func() bool
	request context.Context // over when nobody waits for the answer any more
}

// startStep takes the lock of the session for a step of the page, as startNamed does. It returns nil if it has answered
// with 409. Otherwise end must follow.
//
// The context of the step has the values of the request, but ends only with the program or when a person stops it. The time
// limit is not in it, because each step sets its own: storeStep must know whether a step was ended or was only too slow.
func (s *Server) startStep(w http.ResponseWriter, r *http.Request, id, name, then string) *pageStep {
	ctx, stop := context.WithCancelCause(context.WithoutCancel(r.Context()))
	if !s.startNamed(w, id, then, work{name: name, stop: stop}) {
		stop(nil)
		return nil
	}
	unlife := context.AfterFunc(s.life, func() { stop(context.Cause(s.life)) })
	return &pageStep{s: s, id: id, ctx: ctx, stop: stop, unlife: unlife, request: r.Context()}
}

// end gives the lock back. Call it after the answer, so that a problem is known before the session is free.
func (p *pageStep) end() {
	p.unlife()
	p.stop(nil)
	p.s.endRound(p.id)
}

// write answers with the session that the step stored, or with its error.
func (p *pageStep) write(w http.ResponseWriter, sess *session.Session, err error) {
	if err != nil {
		p.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// fail answers with the error of the step. If the person stopped it, the answer says only that.
func (p *pageStep) fail(w http.ResponseWriter, err error) {
	if errors.Is(context.Cause(p.ctx), errStepStopped) {
		writeStepError(w, errStepStopped)
		return
	}
	out := &sentenceWriter{header: http.Header{}}
	writeAnyStepError(out, err)
	p.note(out.sentence)
	writeError(w, out.status, out.sentence)
}

// note keeps what went wrong for getStep if nobody waits for the answer any more. An empty sentence is no problem.
func (p *pageStep) note(sentence string) {
	if sentence == "" || p.request.Err() == nil {
		return
	}
	p.s.roundsMu.Lock()
	defer p.s.roundsMu.Unlock()
	p.s.problems[p.id] = sentence
}

// stepState is what works for a session now.
type stepState struct {
	Running bool       `json:"running"`
	Name    string     `json:"name"`              // empty if nothing runs, or if it has no name
	Began   *time.Time `json:"began,omitempty"`   // missing without a name
	Problem string     `json:"problem,omitempty"` // of the last step, if nobody received it
}

// getStep says what works for a session. The problem of a step that ended without the page is said once.
func (s *Server) getStep(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.openSession(id); err != nil {
		writeStepError(w, err)
		return
	}
	s.roundsMu.Lock()
	state := s.stateOf(id)
	if !state.Running {
		state.Problem = s.problems[id]
		delete(s.problems, id)
	}
	s.roundsMu.Unlock()
	writeJSON(w, http.StatusOK, state)
}

// stopStep ends the step that the page started and answers as getStep, but leaves a problem for that one to say. Work that
// the page cannot stop here goes on: a run through all steps has a route of its own.
func (s *Server) stopStep(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.openSession(id); err != nil {
		writeStepError(w, err)
		return
	}
	s.roundsMu.Lock()
	if now := s.rounds[id]; now != nil && now.stop != nil {
		now.stop(errStepStopped)
	}
	state := s.stateOf(id)
	s.roundsMu.Unlock()
	writeJSON(w, http.StatusOK, state)
}

// stateOf returns what works for a session. The caller holds roundsMu.
func (s *Server) stateOf(id string) stepState {
	now := s.rounds[id]
	if now == nil {
		return stepState{}
	}
	state := stepState{Running: true, Name: now.name}
	if now.name != "" {
		began := now.began
		state.Began = &began
	}
	return state
}
