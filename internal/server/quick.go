package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/settle"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// maxQuickRuns is how many runs work at the same time in all sessions together.
const maxQuickRuns = 2

const quickCutOff = "Let the run go on, or go on with the single steps: Ideamill was closed meanwhile. What was stored stays."

// errQuickStopped is the cause with which a person ends a run.
var errQuickStopped = &stepError{sentence: "Let the run go on, or go on with the single steps: you stopped the run. What was stored stays."}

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

// startQuick takes one message, starts the run that makes a finished specification of it, and answers at once. In a session
// with a plan the message changes that plan, see quickPlan. The run does not end with the request. Without a text the newest run goes on, see resumeQuick.
func (s *Server) startQuick(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
		Repo string `json:"repo"` // without it the one of the session counts
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Repo = strings.TrimSpace(in.Repo)
	if problem := checkSession(nil, nil, &in.Repo); problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	id := r.PathValue("id")
	_, sess, err := s.openSession(id)
	if err != nil {
		writeStepError(w, err)
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		// Before the run gets a place, so that the answer names what is wrong with the run and not that others work.
		if _, _, err := s.resumeQuick(sess, in.Repo); err != nil {
			writeStepError(w, err)
			return
		}
		s.launchQuick(w, id, func(v *session.Session) (session.Quick, quickstart.Steps, error) { return s.resumeQuick(v, in.Repo) })
		return
	}
	s.launchQuick(w, id, func(v *session.Session) (session.Quick, quickstart.Steps, error) {
		goOnInChat(v, in.Text) // first, because it keeps what the lines below replace
		repo := in.Repo
		if repo == "" {
			repo = v.Repo
		}
		v.Repo = repo // also if it cannot be read: then no step takes the repo from before for it
		// Now, because the messages get the text only after the interview.
		v.SetQuickText(in.Text)
		v.DropAccepted() // what a run before did not write is open again, and the message counts
		v.SetQuickInput(session.QuickInput{Text: in.Text, Repo: repo, Messages: len(v.Messages), Plan: planHash(v)})
		steps := s.quickSteps(id, in.Text, repo)
		return quickstart.New(steps), steps, nil
	})
}

// launchQuick starts the run that prepare returns and answers with its state. prepare can change the session, which is
// stored together with the run, and its error changes nothing.
func (s *Server) launchQuick(w http.ResponseWriter, id string, prepare func(*session.Session) (session.Quick, quickstart.Steps, error)) {
	store, err := s.sessions()
	if err != nil {
		writeStepError(w, err)
		return
	}
	if s.provider == nil {
		writeStepError(w, errNoProvider)
		return
	}
	if !s.startNamed(w, id, "start the run", work{name: workQuick}) {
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

	var run session.Quick
	var steps quickstart.Steps
	_, err = store.Update(id, func(v *session.Session) (err error) {
		if run, steps, err = prepare(v); err != nil {
			return err
		}
		v.Mode = modeAutonomous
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

// resumeQuick returns the newest run of v as it goes on at its first step without a result, and notes in v what belongs
// to it. If the plan is not the one that the run knows, a person made or changed it, so all steps after the plan run again
// for it. repo is the one that the request names, if any.
func (s *Server) resumeQuick(v *session.Session, repo string) (session.Quick, quickstart.Steps, error) {
	refuse := func(status int, sentence string) (session.Quick, quickstart.Steps, error) {
		return session.Quick{}, quickstart.Steps{}, &stepError{status: status, sentence: sentence}
	}
	run, ok := v.LatestQuick()
	switch {
	case !ok:
		return refuse(http.StatusBadRequest, "Write a message first: this one is empty.")
	case run.State == session.QuickReady:
		return refuse(http.StatusConflict, "Send a text to start a new run: this one is ready, so nothing is left to do.")
	case run.State == session.QuickDropped:
		return refuse(http.StatusConflict, "Send a text to start a new run: this one ended because Ideamill advised against the idea.")
	}
	in, known := v.LatestQuickInput()
	if !known && len(run.Steps) > 0 && run.Steps[0].Name == quickstart.StepRepo { // a run of an older version
		in.Repo = v.Repo
	}
	if repo != "" && !strings.EqualFold(repo, in.Repo) {
		return refuse(http.StatusBadRequest, "Send a text too, or leave out the repo: a run goes on with the repo that it began with.")
	}

	first, hash := quickstart.First(run), planHash(v)
	if first == quickstart.StepInterview && answeredAlready(v, in) {
		run = quickstart.Done(run, first, "The answer that was stored counts, so nothing was asked again.")
		first = quickstart.StepPlan
	}
	beforePlan := first == quickstart.StepRepo || first == quickstart.StepInterview
	if beforePlan && in.Text == "" {
		return refuse(http.StatusConflict, "Send the text again: this run is of an older version of Ideamill, which did not keep it.")
	}
	// What the person wrote has to reach the plan also if they edited it meanwhile, so quickPlan looks itself how far it is.
	changing := first == quickstart.StepPlan && changesPlan(v)
	if known && !beforePlan && !changing && hash != "" && hash != in.Plan {
		if first == quickstart.StepPlan {
			run = quickstart.Done(run, first, "The plan that is stored counts, so none was made again.")
		}
		first = quickstart.StepCode
	}
	in.Plan = hash
	v.SetQuickInput(in)
	steps := s.quickSteps(v.ID, in.Text, in.Repo)
	return quickstart.Resume(run, steps, first), steps, nil
}

// answeredAlready reports whether the session has an answer to the text of the run. The run does not know it if the program
// was cut off just after the answer was stored, or if the person sent the same text by themselves.
func answeredAlready(v *session.Session, in session.QuickInput) bool {
	text := strings.TrimSpace(in.Text) // as the interview stores it
	return text != "" && in.Messages <= len(v.Messages) && slices.ContainsFunc(v.Messages[in.Messages:], func(m session.Message) bool {
		return m.Role == "person" && m.Text == text
	})
}

// stopCutOffRuns stores each run as stopped that was working when the program ended. Nothing goes on by itself, because
// that would use the model without anybody asking. A problem is logged and does not keep the program from starting.
func (s *Server) stopCutOffRuns() {
	store, err := s.sessions()
	if err != nil {
		log.Printf("look for runs that were cut off: %v", err)
		return
	}
	list, err := store.List()
	if err != nil {
		log.Printf("look for runs that were cut off: %v", err) // the good sessions are in the list all the same
	}
	for _, sess := range list {
		if run, ok := sess.LatestQuick(); !ok || run.State != session.QuickRunning {
			continue
		}
		_, err := store.Update(sess.ID, func(v *session.Session) error {
			run, _ := v.LatestQuick()
			v.SetQuick(quickstart.CutOff(run, quickCutOff))
			return nil
		})
		if err != nil {
			log.Printf("session %s: store that the run was cut off: %v", sess.ID, err)
		}
	}
}

// noteQuickPlan remembers the plan that the run made, so that a change by a person is noticed when the run goes on.
// Without the note the steps after the plan would only run again.
func (s *Server) noteQuickPlan(id string, made *session.Session) {
	store, err := s.sessions()
	if err == nil {
		_, err = store.Update(id, func(v *session.Session) error {
			in, _ := v.LatestQuickInput()
			in.Plan = planHash(made)
			v.SetQuickInput(in)
			v.NoteChangedTickets()
			return nil
		})
	}
	if err != nil {
		log.Printf("session %s: note the plan of the run: %v", id, err)
	}
}

// noAnswer marks the error of a step that asked the model and got nothing usable, or nothing in time, so that the run
// tries it once more.
func noAnswer(err error) error {
	var known *stepError
	if errors.As(err, &known) && (known.status == http.StatusBadGateway || known.status == http.StatusGatewayTimeout) {
		return &quickstart.NoAnswer{Err: err}
	}
	return err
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

// getQuick says how far the newest run of a session is, and where its issues would go once it is ready. Without a run
// the state is empty.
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
	if s.wasCutOff(id, run, before != nil) {
		run.State, run.Reason = session.QuickStopped, quickCutOff
	}
	writeJSON(w, http.StatusOK, s.withTarget(r.Context(), sess, run))
}

// wasCutOff reports whether the program ended before it could store the end of run. worked says whether the run worked
// just before the session was read.
func (s *Server) wasCutOff(id string, run session.Quick, worked bool) bool {
	return run.State == session.QuickRunning && !worked && s.quickOf(id) == nil
}

// quicksNow returns the ids of the sessions in which a run works.
func (s *Server) quicksNow() map[string]bool {
	s.quickMu.Lock()
	defer s.quickMu.Unlock()
	ids := make(map[string]bool, len(s.quicks))
	for id := range s.quicks {
		ids[id] = true
	}
	return ids
}

// quickState returns the state of the newest run of v as getQuick says it, or "" without one.
func (s *Server) quickState(v *session.Session, worked bool) string {
	run, ok := v.LatestQuick()
	if ok && s.wasCutOff(v.ID, run, worked) {
		return session.QuickStopped
	}
	return run.State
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
	left := map[string]bool{} // questions that the plan left to the person, so that improving does not ask the model again
	steps := quickstart.Steps{
		Interview: func(ctx context.Context) (string, error) {
			sess, result, err := s.interviewRound(ctx, id, text)
			if err != nil {
				return "", noAnswer(err)
			}
			if result.Verdict == interview.VerdictDrop {
				return "", &quickstart.Drop{Reason: dropReason(result)}
			}
			return fmt.Sprintf("The brief is ready, with %s in scope and %s.",
				count(len(scopeOf(sess)), "item"), count(len(sess.Brief.OpenPoints()), "open point")), nil
		},
		Plan: func(ctx context.Context) (string, error) {
			sess, err := s.quickPlanOrAccepted(ctx, id)
			if err != nil {
				return "", noAnswer(err)
			}
			// Before the note: a run that is cut off while it settles finds the plan then and does not make it again.
			sess, settled, err := s.quickSettle(ctx, sess, left)
			if err != nil {
				return "", err
			}
			s.noteQuickPlan(id, sess)
			done := ""
			if accepted, ok := sess.LatestAccepted(); ok {
				if n := len(accepted.Answers) + len(accepted.Assumptions); n > 0 {
					done = fmt.Sprintf("You settled %s. ", count(n, "decision"))
				}
			}
			return done + fmt.Sprintf("The plan has %s in %s.", count(len(sess.Plan.Tickets), "ticket"), count(len(sess.Plan.Epics), "epic")) + settled.says(), nil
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
			if failure != nil {
				// Plain requirements are stored, so the run can go on. The next try words only those.
				return "", &quickstart.NoAnswer{Err: failure, Stored: writeSpecFailure(failure)}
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
			s.noteQuickPlan(id, sess) // improving can change the plan too
			if out.Stop == session.StopPerson {
				return "", context.Canceled // the best revision is stored, and improving goes on from it
			}
			improved := planHash(sess)
			sess, settled, err := s.quickSettle(ctx, sess, left)
			if err != nil {
				return "", err
			}
			says := settled.says()
			if planHash(sess) != improved {
				s.noteQuickPlan(id, sess)
				var failure error
				if sess, failure, err = s.updateSpec(ctx, id, planHash(sess)); err != nil {
					return "", err
				}
				if failure != nil {
					says += " " + writeSpecFailure(failure)
				}
			}
			report, err := s.qualityOf(sess)
			if err != nil {
				return "", err
			}
			why := whyImprovingEnded(out.Stop)
			if out.Stop == session.StopQuestions && settled.Settled > 0 && len(settled.Questions) == 0 {
				why = "only open questions were left"
			}
			ended := ": " + why + "."
			switch {
			case out.Refused != "" && out.Stop == session.StopNoGain:
				ended = ". " + out.Refused // and not that it was no better
			case out.Refused != "":
				ended += " " + out.Refused
			}
			return fmt.Sprintf("The specification has %d of 100 points after %s", report.Score, count(out.Rounds, "improvement")) + ended + says, nil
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

// quickPlanOrAccepted is quickPlan, or in a run that the person started on the card the plan with what they accepted there. What
// was stored before the run was cut off is not written again.
func (s *Server) quickPlanOrAccepted(ctx context.Context, id string) (*session.Session, error) {
	_, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	accepted, ok := sess.LatestAccepted()
	switch {
	case !ok:
		return s.quickPlan(ctx, id)
	case accepted.Applied:
		return sess, nil
	}
	return s.acceptStep(ctx, id)
}

// quickSettle settles the open questions of sess as a part of another step. Its problem is no error of that step: the
// questions stay open then, and the report says why. Only the end of ctx is an error. It notes in leave what is for the person.
func (s *Server) quickSettle(ctx context.Context, sess *session.Session, leave map[string]bool) (*session.Session, settledReport, error) {
	next, report, err := s.settleOpen(ctx, sess.ID, nil, leave, false, settle.CollectAll)
	if ctx.Err() != nil {
		return nil, settledReport{}, ctx.Err()
	}
	if err != nil {
		return sess, settledReport{Failed: quickSentence(err)}, nil
	}
	for _, one := range report.Questions {
		if one.For == forPerson {
			leave[one.ID] = true
		}
	}
	return next, report, nil
}

// says returns what a step of a run adds to its sentence, or "" if nothing was open.
func (r settledReport) says() string {
	says := ""
	if r.Settled > 0 {
		says += fmt.Sprintf(" Ideamill settled %s with its recommendation.", count(r.Settled, "small question"))
	}
	if n := len(r.Questions); n > 0 {
		says += fmt.Sprintf(" You have to answer %s.", count(n, "question"))
	}
	if r.Failed != "" {
		says += " " + r.Failed
	}
	return says
}

// updateSpec words what is new in the plan with that hash after its specification was moved to it, and reviews the result.
// failure is that of specStep.
func (s *Server) updateSpec(ctx context.Context, id, hash string) (sess *session.Session, failure, err error) {
	if _, failure, err = s.specStep(ctx, id, hash); err != nil {
		return nil, nil, err
	}
	sess, err = s.reviewStep(ctx, id, hash)
	return sess, failure, err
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
	writeAnyStepError(out, err)
	return out.sentence
}

// sentenceWriter takes the status and the sentence out of an answer of writeError, so that a run and the routes say the same.
type sentenceWriter struct {
	header   http.Header
	status   int
	sentence string
}

func (w *sentenceWriter) Header() http.Header    { return w.header }
func (w *sentenceWriter) WriteHeader(status int) { w.status = status }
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
