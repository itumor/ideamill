package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// maxQuickRuns is how many runs work at the same time in all sessions together.
const maxQuickRuns = 2

const quickCutOff = "Start the run again, or go on with the single steps: Ideamill was ended during the run. What was stored stays."

// errQuickStopped is the cause with which a person ends a run.
var errQuickStopped = &stepError{sentence: "Start the run again, or go on with the single steps: you stopped the run. What was stored stays."}

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/quick", s.startQuick)
		s.handle("GET /api/sessions/{id}/quick", s.getQuick)
		s.handle("POST /api/sessions/{id}/quick/stop", s.stopQuick)
	})
}

// quickRun is a run that works now.
type quickRun struct {
	stop context.CancelCauseFunc
	done chan struct{} // closed after the final state was stored and the session is free
}

// startQuick takes one message, starts the run that makes a finished specification of it, and answers at once. The run
// does not end with the request.
func (s *Server) startQuick(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
		Repo string `json:"repo"` // without it the one of the session counts
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeError(w, http.StatusBadRequest, "Write a message first: this one is empty.")
		return
	}
	in.Repo = strings.TrimSpace(in.Repo)
	if problem := checkSession(nil, nil, &in.Repo); problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	id := r.PathValue("id")
	store, sess, err := s.openSession(id)
	if err != nil {
		writeStepError(w, err)
		return
	}
	if s.provider == nil {
		writeStepError(w, errNoProvider)
		return
	}
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then start the run.")
		return
	}
	ctx, cancel := context.WithCancelCause(s.life)
	live := &quickRun{stop: cancel, done: make(chan struct{})}
	if !s.addQuick(id, live) {
		cancel(nil)
		s.endRound(id)
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Wait until another run has finished, then start this one: at most %d runs work at the same time.", maxQuickRuns))
		return
	}

	repo := in.Repo
	if repo == "" {
		repo = sess.Repo
	}
	steps := s.quickSteps(id, in.Text, repo)
	run := quickstart.New(steps)
	_, err = store.Update(id, func(v *session.Session) error {
		v.Mode = modeAutonomous
		if in.Repo != "" {
			v.Repo = in.Repo // also if it cannot be read: then no step takes the repo from before for it
		}
		v.SetQuick(run)
		return nil
	})
	if err != nil {
		s.endQuick(id, live)
		writeStepError(w, err)
		return
	}
	go func() {
		defer s.endQuick(id, live)
		quickstart.Run(ctx, run, steps, quickSentence, func(now session.Quick) {
			// Without ctx, because the state is stored also after a stop.
			if _, err := store.Update(id, func(v *session.Session) error { v.SetQuick(now); return nil }); err != nil {
				log.Printf("session %s: store how far the run is: %v", id, err)
			}
		})
	}()
	writeJSON(w, http.StatusAccepted, run)
}

// addQuick reports whether there was room for the run. Then endQuick must follow.
func (s *Server) addQuick(id string, run *quickRun) bool {
	s.quickMu.Lock()
	defer s.quickMu.Unlock()
	if len(s.quicks) >= maxQuickRuns {
		return false
	}
	s.quicks[id] = run
	return true
}

// endQuick gives back the place of the run and the lock of startRound.
func (s *Server) endQuick(id string, run *quickRun) {
	run.stop(nil)
	s.quickMu.Lock()
	delete(s.quicks, id)
	s.quickMu.Unlock()
	s.endRound(id)
	close(run.done)
}

// quickOf returns the run that works for a session, or nil.
func (s *Server) quickOf(id string) *quickRun {
	s.quickMu.Lock()
	defer s.quickMu.Unlock()
	return s.quicks[id]
}

// waitForQuickRuns gives the runs time to store their final state after the end of the program.
func (s *Server) waitForQuickRuns(limit time.Duration) {
	s.quickMu.Lock()
	var left []*quickRun
	for _, run := range s.quicks {
		left = append(left, run)
	}
	s.quickMu.Unlock()
	late := time.After(limit)
	for _, run := range left {
		select {
		case <-run.done:
		case <-late:
			return
		}
	}
}

// getQuick says how far the newest run of a session is. Without one the state is empty.
func (s *Server) getQuick(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	before := s.quickOf(id) // before the file is read, because the final state is stored before the run is gone
	_, sess, err := s.openSession(id)
	if err != nil {
		writeStepError(w, err)
		return
	}
	run, ok := sess.LatestQuick()
	if !ok {
		run.Steps = []session.QuickStep{}
		writeJSON(w, http.StatusOK, struct { // without the time of a run that never was
			State string              `json:"state"`
			Steps []session.QuickStep `json:"steps"`
		}{"", run.Steps})
		return
	}
	if run.State == session.QuickRunning && before == nil && s.quickOf(id) == nil {
		run.State, run.Reason = session.QuickStopped, quickCutOff // the program ended before it could store that
	}
	writeJSON(w, http.StatusOK, run)
}

// stopQuick ends the run of a session and answers as getQuick. The step that works now stores nothing any more, except
// for improving, which stores its best revision.
func (s *Server) stopQuick(w http.ResponseWriter, r *http.Request) {
	if run := s.quickOf(r.PathValue("id")); run != nil {
		run.stop(errQuickStopped)
	}
	s.getQuick(w, r)
}

// quickSteps connects the steps of a run with those of the server. None of them approves or publishes anything, and none
// allows the model to have the code of a private repo.
func (s *Server) quickSteps(id, text, repo string) quickstart.Steps {
	steps := quickstart.Steps{
		Interview: func(ctx context.Context) (string, error) {
			sess, result, err := s.interviewRound(ctx, id, text)
			if err != nil {
				return "", err
			}
			if result.Verdict == interview.VerdictDrop {
				return "", &quickstart.Drop{Reason: dropReason(result)}
			}
			return fmt.Sprintf("The brief is ready, with %s in scope and %s.",
				count(len(scopeOf(sess)), "item"), count(len(sess.Brief.OpenPoints()), "open point")), nil
		},
		Plan: func(ctx context.Context) (string, error) {
			sess, err := s.planStep(ctx, id)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("The plan has %s in %s.", count(len(sess.Plan.Tickets), "ticket"), count(len(sess.Plan.Epics), "epic")), nil
		},
		Code: func(ctx context.Context) (string, error) {
			_, sess, err := s.openSession(id)
			if err != nil {
				return "", err
			}
			if sess.Repo == "" {
				return "No code was read, because the session has no repo.", nil
			}
			// nil: only what the person allowed before counts.
			if sess, err = s.evidenceStep(ctx, id, "", nil); err != nil {
				return "", err
			}
			code := sess.Code[sess.Repo]
			return fmt.Sprintf("Read %s and kept %s as evidence.", count(len(code.Files), "file"), count(len(code.Evidence), "quote")), nil
		},
		Assumptions: func(ctx context.Context) (string, error) {
			sess, err := s.assumptionsStep(ctx, id, "")
			if err != nil {
				return "", err
			}
			states := map[string]int{}
			for _, check := range sess.Checks {
				states[check.State]++
			}
			return fmt.Sprintf("Of the technical assumptions the code confirms %d and refutes %d, and %d stay unknown.",
				states[session.CheckConfirmed], states[session.CheckRefuted], states[session.CheckUnknown]), nil
		},
		Requirements: s.quickOnPlan(id, func(ctx context.Context, hash string) (string, error) {
			sess, failure, err := s.specStep(ctx, id, hash)
			if err != nil {
				return "", err
			}
			if failure != nil { // plain requirements are stored, so the run can go on
				return writeSpecFailure(failure), nil
			}
			return fmt.Sprintf("The specification has %s.", count(len(sess.Specs[hash].Requirements), "requirement")), nil
		}),
		Design: s.quickOnPlan(id, func(ctx context.Context, hash string) (string, error) {
			sess, failure, err := s.designStep(ctx, id, hash)
			if err != nil {
				return "", err
			}
			if failure != nil {
				return writeDesignFailure(failure, sess.Specs[hash].Design != nil), nil
			}
			return "The technical design is written.", nil
		}),
		Review: s.quickOnPlan(id, func(ctx context.Context, hash string) (string, error) {
			sess, err := s.reviewStep(ctx, id, hash)
			if err != nil {
				return "", err
			}
			present, _ := sess.PresentReview()
			return fmt.Sprintf("The review has %s.", count(len(present.Findings), "finding")), nil
		}),
		Improve: s.quickOnPlan(id, func(ctx context.Context, hash string) (string, error) {
			sess, out, err := s.improveStep(ctx, id, hash, nil)
			if err != nil {
				return "", err
			}
			report, err := s.qualityOf(sess)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("The specification has %d of 100 points after %s: %s.", report.Score, count(out.Rounds, "improvement"), whyImprovingEnded(out.Stop)), nil
		}),
	}
	if repo != "" {
		steps.Repo = func(ctx context.Context) (string, error) {
			sess, err := s.repoStep(ctx, id, repo)
			if err != nil {
				return "", err
			}
			if issue.IsGitLab(repo) || issue.IsJira(repo) {
				return "The project " + repo + " is chosen, and Ideamill reads no files from it.", nil
			}
			content := sess.Repos[repo]
			return fmt.Sprintf("Read %s of %s and %s.", count(len(content.Files), "file"), repo, count(len(content.Issues), "open issue")), nil
		}
	}
	for _, step := range []*quickstart.Step{
		&steps.Repo, &steps.Interview, &steps.Plan, &steps.Code, &steps.Assumptions, &steps.Requirements, &steps.Design, &steps.Review, &steps.Improve,
	} {
		if *step != nil {
			*step = withoutPanic(id, *step)
		}
	}
	return steps
}

// quickOnPlan gives a step the hash of the plan that is stored when it begins.
func (s *Server) quickOnPlan(id string, do func(ctx context.Context, hash string) (string, error)) quickstart.Step {
	return func(ctx context.Context) (string, error) {
		_, sess, err := s.openSession(id)
		if err != nil {
			return "", err
		}
		return do(ctx, planHash(sess))
	}
}

// withoutPanic turns a panic into an error, as net/http does for a route: no request stands around a run, so a panic
// would end the whole program.
func withoutPanic(id string, step quickstart.Step) quickstart.Step {
	return func(ctx context.Context) (says string, err error) {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("session %s: a step of the run broke: %v\n%s", id, p, debug.Stack())
				err = &stepError{http.StatusInternalServerError, "Look at the output of Ideamill: this step broke.", fmt.Errorf("panic: %v", p)}
			}
		}()
		return step(ctx)
	}
}

// dropReason returns why the model advised against the idea in this round. The round leaves it as the newest such risk.
func dropReason(result *interview.Result) string {
	const mark = "Advised against: " // as interview writes it
	for i := len(result.Brief.Risks) - 1; i >= 0; i-- {
		if reason, ok := strings.CutPrefix(result.Brief.Risks[i], mark); ok {
			return reason
		}
	}
	return result.Messages[len(result.Messages)-1].Text // the answer, which has the reason too
}

// whyImprovingEnded words the reason of an improvedSpec.
func whyImprovingEnded(stop string) string {
	switch stop {
	case session.StopPassed:
		return "it is good enough"
	case session.StopLimit:
		return "all rounds were used"
	case session.StopNoGain:
		return "the last round brought nothing better"
	case session.StopQuestions:
		return "only you can decide what is open"
	case session.StopPerson:
		return "the run was stopped"
	case session.StopFailed:
		return "the model gave no usable answer, so look at the output of Ideamill"
	case stopOff:
		return "--spec-rounds turns improving off"
	}
	return stop
}

// quickSentence returns what the route of a step would answer because of err.
func quickSentence(err error) string {
	if errors.Is(err, context.Canceled) { // the program ended
		return quickCutOff
	}
	out := &sentenceWriter{header: http.Header{}}
	if errors.Is(err, errRules) {
		writeLessonsError(out, err)
	} else {
		writeStepError(out, err)
	}
	return out.sentence
}

// sentenceWriter takes the sentence out of an answer of writeError, so that a run and the routes say the same.
type sentenceWriter struct {
	header   http.Header
	sentence string
}

func (w *sentenceWriter) Header() http.Header { return w.header }
func (w *sentenceWriter) WriteHeader(int)     {}
func (w *sentenceWriter) Write(b []byte) (int, error) {
	var answer struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(b, &answer); err != nil {
		return 0, err
	}
	w.sentence = answer.Error
	return len(b), nil
}

// count returns the number with its word.
func count(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return fmt.Sprintf("%d %s", n, word)
}
