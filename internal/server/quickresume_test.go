package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

const noUse = `[]` // not even the right form

// script is a model that gives its answers in order, counts the calls, and panics when none is left. A panic ends a
// needed step without a second try. With gone it returns that error instead.
type script struct {
	gone error

	mu      sync.Mutex
	answers []string
	calls   int
}

func (p *script) Complete(context.Context, llm.Request) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if len(p.answers) == 0 && p.gone != nil {
		return nil, p.gone
	}
	if len(p.answers) == 0 {
		panic("no answer left")
	}
	next := p.answers[0]
	p.answers = p.answers[1:]
	return json.RawMessage(next), nil
}

// used returns how many calls there were and how many answers are left.
func (p *script) used() (calls, left int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, len(p.answers)
}

func scripted(s *Server, answers ...string) *script {
	p := &script{answers: answers}
	s.provider = p
	return p
}

// goOn lets the newest run go on and returns its final state.
func goOn(t *testing.T, s *Server, id string) session.Quick {
	t.Helper()
	if began := answer[session.Quick](t, call(s, "POST", "/api/sessions/"+id+"/quick", `{}`), http.StatusAccepted); began.State != session.QuickRunning || began.Reason != "" || began.Ended != nil {
		t.Errorf("the answer is %+v", began)
	}
	return ended(t, s, id)
}

// failedInRequirements returns a session with a run that failed there.
func failedInRequirements(t *testing.T, s *Server) string {
	t.Helper()
	scripted(s, append([]string{quickReady}, planAnswers(t)...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	run := ended(t, s, id)
	if run.State != session.QuickFailed || quickstart.First(run) != quickstart.StepRequirements {
		t.Fatalf("the run ended as %+v", run)
	}
	return id
}

func wantOneRound(t *testing.T, v session.Session) {
	t.Helper()
	if len(v.Messages) != 2 || v.Messages[0].Text != quickText {
		t.Errorf("messages %+v", v.Messages)
	}
}

func TestQuickResumeAfterFailedRequirements(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	s.cfg.SpecRounds = "0"
	id := failedInRequirements(t, s)
	before := read(t, s, id)
	old := quickNow(t, s, id)

	// An answer for the interview or the plan is not there, so each question too many breaks the run.
	model := scripted(s, afterPlan(t, designWithoutCode(t))...)
	run := goOn(t, s, id)
	wantReady(t, run)
	if calls, left := model.used(); calls != 3 || left != 0 {
		t.Errorf("%d calls, %d answers left", calls, left)
	}
	for _, name := range []string{quickstart.StepInterview, quickstart.StepPlan} {
		if was, is := stepOf(t, old, name), stepOf(t, run, name); !is.Began.Equal(*was.Began) || is.Says != was.Says {
			t.Errorf("the step was %+v and is %+v", was, is)
		}
	}
	v := read(t, s, id)
	wantOneRound(t, v)
	if planHash(&v) != planHash(&before) || len(v.Specs[planHash(&v)].Requirements) != 4 {
		t.Errorf("plan %+v, specifications %+v", v.Plan, v.Specs)
	}
}

// serveOnce lets Run work on the data of s until use returns.
func serveOnce(t *testing.T, s *Server, use func(url string)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := Run(ctx, Config{Listen: "127.0.0.1:0", Data: s.cfg.Data, LLM: "fake", Model: s.cfg.Model}, in)
		in.Close()
		done <- err
	}()
	line := make([]byte, 200)
	n, err := out.Read(line)
	if err != nil {
		t.Fatalf("no address: %v, Run: %v", err, <-done)
	}
	_, url, _ := strings.Cut(strings.TrimSpace(string(line[:n])), ": ")
	use(strings.TrimSuffix(url, "/"))
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Run: %v", err)
	}
}

func TestQuickResumeAfterRestart(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	s.cfg.SpecRounds = "0"
	id := failedInRequirements(t, s)
	other := create(t, s, `{"title": "Without a run"}`).ID
	change(t, s, id, func(v *session.Session) { // as the file is while the requirements are written
		run, _ := v.LatestQuick()
		i := slices.IndexFunc(run.Steps, func(one session.QuickStep) bool { return one.Name == quickstart.StepRequirements })
		run.State, run.Reason, run.Ended = session.QuickRunning, "", nil
		run.Steps[i].Ended, run.Steps[i].Says = nil, ""
		v.SetQuick(run)
	})
	untouched := read(t, s, other).Updated
	// A broken file does not keep the program from starting.
	if err := os.WriteFile(filepath.Join(s.cfg.Data, "sessions", "0123456789abcdef.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	serveOnce(t, s, func(url string) {
		res, err := http.Get(url + "/api/sessions/" + id + "/quick")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var now session.Quick
		if err := json.NewDecoder(res.Body).Decode(&now); err != nil || now.State != session.QuickStopped || !strings.Contains(now.Reason, "Ideamill was closed meanwhile") {
			t.Errorf("after the start: %+v, %v", now, err)
		}
	})
	v := read(t, s, id)
	if run, _ := v.LatestQuick(); run.State != session.QuickStopped || run.Reason != quickCutOff || run.Ended == nil {
		t.Errorf("stored %+v", run)
	}
	if now := read(t, s, other).Updated; !now.Equal(untouched) {
		t.Error("a session without a run was written")
	}

	model := scripted(s, afterPlan(t, designWithoutCode(t))...)
	wantReady(t, goOn(t, s, id))
	if calls, _ := model.used(); calls != 3 {
		t.Errorf("%d calls", calls)
	}
	wantOneRound(t, read(t, s, id))
}

func TestQuickRetriesUnusablePlan(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	// One try asks for the same a second time by itself, so two bad answers make one unusable plan.
	answers := append([]string{quickReady, noUse, noUse}, planAnswers(t)...)
	model := scripted(s, append(answers, afterPlan(t, designWithoutCode(t))...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	wantReady(t, ended(t, s, id))
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left", left)
	}
	wantOneRound(t, read(t, s, id))
}

func TestQuickFailsAfterSecondTry(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	model := scripted(s, quickReady, noUse, noUse, noUse, noUse, noUse)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	if run := ended(t, s, id); run.State != session.QuickFailed || quickstart.First(run) != quickstart.StepPlan {
		t.Errorf("the run ended as %+v", run)
	}
	if calls, _ := model.used(); calls != 5 {
		t.Errorf("%d calls, want the interview and two tries with two questions", calls)
	}
}

func TestQuickRetriesRequirements(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	answers := append([]string{quickReady}, planAnswers(t)...)
	model := scripted(s, append(append(answers, noUse, noUse), afterPlan(t, designWithoutCode(t))...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	wantReady(t, ended(t, s, id))
	v := read(t, s, id)
	if _, left := model.used(); left != 0 || plainScenarios(v.Specs[planHash(&v)]) != 0 {
		t.Errorf("%d answers left, specifications %+v", left, v.Specs)
	}
}

func TestQuickResumeWithEditedPlan(t *testing.T) {
	hushLog(t)
	for _, late := range []bool{false, true} { // whether the requirements of the plan before were written already
		s := fakeServer(t)
		id := failedInRequirements(t, s)
		if late {
			scripted(s, wording(t, criteriaOf(goodPlan())...))
			s.cfg.SpecRounds = "0"
			wantReady(t, goOn(t, s, id))
			change(t, s, id, func(v *session.Session) { // as if improving had not begun
				run, _ := v.LatestQuick()
				run.State = session.QuickStopped
				run.Steps[len(run.Steps)-1] = session.QuickStep{Name: quickstart.StepImprove}
				v.SetQuick(run)
			})
			s.cfg.SpecRounds = ""
		}
		edited := goodPlan()
		edited.Tickets[0].Acceptance[0] = "The list shows 7 plants"
		answer[session.Session](t, call(s, "PUT", "/api/sessions/"+id+"/plan", text(t, edited)), http.StatusOK)

		criteria := criteriaOf(edited)
		if late { // the others keep their requirements
			criteria = criteria[:1]
		}
		scripted(s, wording(t, criteria...), designWithoutCode(t), flaws(t, 0))
		old := quickNow(t, s, id)
		run := goOn(t, s, id)
		wantReady(t, run)
		if was, is := stepOf(t, old, quickstart.StepCode), stepOf(t, run, quickstart.StepCode); !is.Began.After(*was.Began) {
			t.Errorf("late %t: the code was not looked at again for the edited plan", late)
		}
		v := read(t, s, id)
		if planHash(&v) != plan.Hash(edited) {
			t.Fatalf("late %t: the edited plan is gone: %+v", late, v.Plan)
		}
		got := map[string]bool{}
		for _, r := range v.Specs[planHash(&v)].Requirements {
			for _, scenario := range r.Scenarios {
				for _, c := range scenario.Of {
					got[c.Ticket+c.Text] = !scenario.Plain
				}
			}
		}
		for _, c := range criteriaOf(edited) {
			if !got[c.Ticket+c.Text] {
				t.Errorf("late %t: no requirement for %+v", late, c)
			}
		}
		if len(got) != len(criteriaOf(edited)) {
			t.Errorf("late %t: requirements for %v", late, got)
		}
		wantOneRound(t, v)
	}
}

func TestQuickResumeWhenReady(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	id := failedInRequirements(t, s)
	scripted(s, afterPlan(t, designWithoutCode(t))...)
	wantReady(t, goOn(t, s, id))

	before := text(t, read(t, s, id))
	model := scripted(s)
	w := call(s, "POST", "/api/sessions/"+id+"/quick", `{}`)
	wantSays(t, "going on", w, http.StatusConflict, "Send a text to start a new run: this one is ready, so nothing is left to do.")
	if calls, _ := model.used(); calls != 0 || text(t, read(t, s, id)) != before {
		t.Errorf("%d calls, or the session changed", calls)
	}
	if !s.startRound(id) {
		t.Error("the session is not free")
	}
}

func TestQuickResumeRefusals(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, quickDrop)
	id := create(t, s, `{"title": "Plants"}`).ID
	path := "/api/sessions/" + id + "/quick"
	wantError(t, call(s, "POST", path, `{}`), http.StatusBadRequest) // there is no run
	wantError(t, call(s, "POST", "/api/sessions/"+unknownID+"/quick", `{}`), http.StatusNotFound)
	startIt(t, s, id, "")
	ended(t, s, id)
	wantError(t, call(s, "POST", path, `{}`), http.StatusConflict) // it was dropped

	failed := failedInRequirements(t, s)
	wantError(t, call(s, "POST", "/api/sessions/"+failed+"/quick", `{"repo": "octo/other"}`), http.StatusBadRequest)
	s.provider = nil
	wantError(t, call(s, "POST", "/api/sessions/"+failed+"/quick", `{}`), http.StatusServiceUnavailable)
	if run := quickNow(t, s, failed); run.State != session.QuickFailed {
		t.Errorf("a refusal changed the run: %+v", run)
	}
}

// The program can end after the result of a step was stored and before the run noted it.
func TestQuickResumeKnowsStoredResults(t *testing.T) {
	hushLog(t)
	for _, name := range []string{quickstart.StepInterview, quickstart.StepPlan} {
		s := fakeServer(t)
		id := failedInRequirements(t, s)
		change(t, s, id, func(v *session.Session) {
			run, _ := v.LatestQuick()
			run.State, run.Reason, run.Ended = session.QuickRunning, "", nil
			i := slices.IndexFunc(run.Steps, func(one session.QuickStep) bool { return one.Name == name })
			run.Steps[i].Ended, run.Steps[i].Says = nil, ""
			for j := i + 1; j < len(run.Steps); j++ {
				run.Steps[j] = session.QuickStep{Name: run.Steps[j].Name}
			}
			v.SetQuick(run)
			in, _ := v.LatestQuickInput()
			in.Plan = ""
			v.SetQuickInput(in)
			if name == quickstart.StepInterview {
				v.Plan = nil
			}
		})
		answers := afterPlan(t, designWithoutCode(t))
		if name == quickstart.StepInterview {
			answers = append(planAnswers(t), answers...)
		}
		model := scripted(s, answers...)
		wantReady(t, goOn(t, s, id))
		if _, left := model.used(); left != 0 {
			t.Errorf("%s: %d answers left", name, left)
		}
		wantOneRound(t, read(t, s, id))
	}
}

// A run that failed in the interview has nothing of it, so the text is sent again by itself.
func TestQuickResumeInInterview(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	scripted(s)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	if run := ended(t, s, id); quickstart.First(run) != quickstart.StepInterview {
		t.Fatalf("the run ended as %+v", run)
	}
	scripted(s, append(append([]string{quickReady}, planAnswers(t)...), afterPlan(t, designWithoutCode(t))...)...)
	wantReady(t, goOn(t, s, id))
	wantOneRound(t, read(t, s, id))
}

// Improving stores its best revision when it is stopped, and goes on from there.
func TestQuickResumeInImprove(t *testing.T) {
	hushLog(t)
	flaw := found("The page SHALL do it.", "")
	flaw.Asks = ""
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers = append(answers, wording(t, criteriaOf(goodPlan())...), designWithoutCode(t), foundAll(t, flaw))
	s := fakeServer(t, answers...)
	model := slow{s.provider, make(chan struct{}, len(answers)), make(chan struct{}, 1)}
	for range answers {
		model.left <- struct{}{}
	}
	s.provider = model
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	<-model.waiting // in the first improvement
	call(s, "POST", "/api/sessions/"+id+"/quick/stop", "")
	run := ended(t, s, id)
	if run.State != session.QuickStopped || quickstart.First(run) != quickstart.StepImprove {
		t.Fatalf("the run ended as %+v", run)
	}

	// The review that is stored counts, so the first question is the one for the improvement.
	next := scripted(s, flaws(t, 0))
	next.gone = errors.New("no answer left")
	s.provider = improver{next, s, id, new(sync.Mutex), new(int), 1}
	wantReady(t, goOn(t, s, id))
	v := read(t, s, id)
	if got := v.Specs[planHash(&v)].Requirements[0].Text; got != better {
		t.Errorf("the requirement is %q", got)
	}
}
