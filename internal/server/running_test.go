package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

// sent is a call that runs beside the test.
type sent struct {
	leave  context.CancelFunc // ends the request, as a page does that is closed
	answer chan *httptest.ResponseRecorder
}

func sendBeside(t *testing.T, s *Server, path, body string) sent {
	t.Helper()
	ctx, leave := context.WithCancel(t.Context())
	t.Cleanup(leave)
	call := sent{leave, make(chan *httptest.ResponseRecorder, 1)}
	r := newRequest("POST", path, strings.NewReader(body)).WithContext(ctx)
	go func() { call.answer <- do(s, r) }()
	return call
}

// wait returns the answer after the handler has ended.
func (c sent) wait(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	select {
	case w := <-c.answer:
		return w
	case <-time.After(20 * time.Second):
		t.Fatal("the step does not end")
		return nil
	}
}

func waitStarted(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		t.Fatal("the model is not asked")
	}
}

func stepNow(t *testing.T, s *Server, id string) stepState {
	t.Helper()
	return answer[stepState](t, call(s, "GET", "/api/sessions/"+id+"/step", ""), http.StatusOK)
}

func stopNow(t *testing.T, s *Server, id string) stepState {
	t.Helper()
	return answer[stepState](t, call(s, "POST", "/api/sessions/"+id+"/step/stop", ""), http.StatusOK)
}

// pageCase is a step that the page sends, with a way to see whether it stored something.
type pageCase struct {
	name   string
	setup  func(t *testing.T) (s *Server, id string)
	path   string // below the session
	body   func(hash string) string
	stored func(v session.Session) bool
}

func pageCases() []pageCase {
	return []pageCase{
		{
			"interview",
			func(t *testing.T) (*Server, string) {
				s := fakeServer(t, askRound)
				return s, create(t, s, `{"title": "Plants"}`).ID
			},
			"/messages", func(string) string { return `{"text": "Reminders"}` },
			func(v session.Session) bool { return len(v.Messages) > 0 },
		},
		{
			"plan",
			func(t *testing.T) (*Server, string) {
				s := fakeServer(t, planAnswers(t)...)
				return s, scoped(t, s)
			},
			"/plan", func(string) string { return `{}` },
			func(v session.Session) bool { return v.Plan != nil },
		},
		{
			"requirements",
			func(t *testing.T) (*Server, string) {
				s := fakeServer(t, wording(t, criteriaOf(goodPlan())...))
				id, _ := planned(t, s)
				return s, id
			},
			"/spec", func(hash string) string { return `{"plan_sha256": "` + hash + `"}` },
			func(v session.Session) bool { return len(v.Specs) > 0 },
		},
	}
}

func TestRunningInterviewOutlivesRequest(t *testing.T) {
	s := fakeServer(t, askRound)
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	step := sendBeside(t, s, "/api/sessions/"+id+"/messages", `{"text": "Reminders"}`)
	waitStarted(t, g.started)
	step.leave()
	close(g.open)
	step.wait(t)
	got := read(t, s, id).Messages
	if len(got) != 2 || got[0].Text != "Reminders" || got[1].Role != "ideamill" {
		t.Errorf("messages %+v", got)
	}
}

func TestRunningStepOutlivesRequest(t *testing.T) {
	for _, c := range pageCases() {
		t.Run(c.name, func(t *testing.T) {
			s, id := c.setup(t)
			hash := hashOf(t, s, id)
			g := newGate(s)
			step := sendBeside(t, s, "/api/sessions/"+id+c.path, c.body(hash))
			waitStarted(t, g.started)
			step.leave()
			close(g.open)
			step.wait(t)
			v := read(t, s, id)
			if !c.stored(v) {
				t.Fatal("nothing is stored")
			}
			for _, r := range v.Specs[hash].Requirements { // plain ones would say that the model was not heard
				if r.Text != "The page SHALL do it." {
					t.Errorf("the requirement says %q", r.Text)
				}
			}
			if now := stepNow(t, s, id); now.Running || now.Problem != "" {
				t.Errorf("afterwards %+v", now)
			}
		})
	}
}

func TestRunningStepEndsWithProgram(t *testing.T) {
	hushLog(t)
	for _, c := range pageCases() {
		t.Run(c.name, func(t *testing.T) {
			s, id := c.setup(t)
			hash := hashOf(t, s, id)
			life, end := context.WithCancel(t.Context())
			defer end()
			s.life = life
			g := newGate(s)
			step := sendBeside(t, s, "/api/sessions/"+id+c.path, c.body(hash))
			waitStarted(t, g.started)
			end()
			wantError(t, step.wait(t), http.StatusBadGateway)
			if c.stored(read(t, s, id)) {
				t.Error("something is stored")
			}
		})
	}
}

func TestRunningStepIsNamed(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := scoped(t, s)
	if now := stepNow(t, s, id); now.Running || now.Name != "" || now.Began != nil {
		t.Errorf("before the step %+v", now)
	}
	g := newGate(s)
	before := time.Now()
	step := sendBeside(t, s, "/api/sessions/"+id+"/plan", `{}`)
	waitStarted(t, g.started)
	now := stepNow(t, s, id)
	if !now.Running || now.Name != quickstart.StepPlan {
		t.Errorf("during the step %+v", now)
	}
	if now.Began == nil || now.Began.Before(before.Round(0)) || now.Began.After(time.Now().Round(0)) {
		t.Errorf("it began at %v, want after %v", now.Began, before)
	}
	close(g.open)
	if w := step.wait(t); w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if now := stepNow(t, s, id); now.Running || now.Name != "" || now.Began != nil {
		t.Errorf("after the step %+v", now)
	}

	if !s.startRound(id) {
		t.Fatal("the session is not free")
	}
	if now := stepNow(t, s, id); !now.Running || now.Name != "" || now.Began != nil {
		t.Errorf("a lock without a name: %+v", now)
	}
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/step", ""), http.StatusNotFound)
	wantError(t, call(s, "POST", "/api/sessions/"+unknownID+"/step/stop", ""), http.StatusNotFound)
}

func TestRunningPlanStopped(t *testing.T) {
	hushLog(t)
	for _, c := range []struct {
		name string
		left bool // the page is closed before the stop
	}{{"the page waits", false}, {"the page is closed", true}} {
		t.Run(c.name, func(t *testing.T) {
			s := fakeServer(t, planAnswers(t)...)
			id := scoped(t, s)
			old := goodPlan()
			old.Summary = "The plan before"
			save(t, s, id, old)
			g := newGate(s)
			step := sendBeside(t, s, "/api/sessions/"+id+"/plan", `{}`)
			waitStarted(t, g.started)
			if c.left {
				step.leave()
			}
			stopNow(t, s, id)
			w := step.wait(t)
			wantError(t, w, http.StatusConflict)
			if !strings.Contains(w.Body.String(), "you stopped it") {
				t.Errorf("the answer is %s", w.Body)
			}
			if got := read(t, s, id).Plan; got == nil || got.Summary != old.Summary {
				t.Errorf("the plan is %+v", got)
			}
			if now := stepNow(t, s, id); now.Running || now.Problem != "" { // the person knows that they stopped it
				t.Errorf("afterwards %+v", now)
			}
			if !s.startRound(id) {
				t.Error("the session is not free")
			}
		})
	}
}

func TestRunningPlanRefusesMessage(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := scoped(t, s)
	g := newGate(s)
	step := sendBeside(t, s, "/api/sessions/"+id+"/plan", `{}`)
	waitStarted(t, g.started)
	wantSays(t, "a message", say(s, id, "Reminders"), http.StatusConflict, "Wait until the plan is made, then send this again.")
	wantSays(t, "the code", collect(s, id, `{}`), http.StatusConflict, "Wait until the plan is made, then read the code.")
	close(g.open)
	step.wait(t)
	if v := read(t, s, id); v.Plan == nil || len(v.Messages) != 0 {
		t.Errorf("plan %+v, messages %+v", v.Plan, v.Messages)
	}
}

func TestRunningStepAsksModelOnce(t *testing.T) {
	for _, c := range pageCases() {
		t.Run(c.name, func(t *testing.T) {
			s, id := c.setup(t)
			hash := hashOf(t, s, id)
			g := newGate(s)
			path := "/api/sessions/" + id + c.path
			step := sendBeside(t, s, path, c.body(hash))
			waitStarted(t, g.started)
			step.leave() // as a page that is loaded again
			wantError(t, sendBeside(t, s, path, c.body(hash)).wait(t), http.StatusConflict)
			if n := len(g.started); n != 0 {
				t.Errorf("the model got %d more questions", n)
			}
			close(g.open)
			step.wait(t)
			if v := read(t, s, id); !c.stored(v) || len(v.Messages) > 2 {
				t.Errorf("stored %+v", v)
			}
		})
	}
}

func TestRunningProblemSaidOnce(t *testing.T) {
	hushLog(t)
	const noPlan = "Try again, or look at the output of Ideamill: the model gave no usable plan."
	// fail lets the plan fail and returns the session.
	fail := func(t *testing.T, left bool) (*Server, string) {
		s := fakeServer(t)
		id := scoped(t, s)
		g := newGate(s)
		step := sendBeside(t, s, "/api/sessions/"+id+"/plan", `{}`)
		waitStarted(t, g.started)
		if left {
			step.leave()
		}
		close(g.open)
		wantError(t, step.wait(t), http.StatusBadGateway)
		return s, id
	}

	s, id := fail(t, true)
	stopNow(t, s, id) // says nothing of it
	if now := stepNow(t, s, id); now.Running || now.Problem != noPlan {
		t.Errorf("first %+v", now)
	}
	if now := stepNow(t, s, id); now.Problem != "" {
		t.Errorf("a second time %+v", now)
	}

	s, id = fail(t, false)
	if now := stepNow(t, s, id); now.Problem != "" {
		t.Errorf("the page received it, and still %+v", now)
	}

	s, id = fail(t, true)
	s.provider = fakeServer(t, planAnswers(t)...).provider
	answer[session.Session](t, makeIt(s, id), http.StatusOK)
	if now := stepNow(t, s, id); now.Problem != "" {
		t.Errorf("the plan is made, and still %+v", now)
	}
}

// The requirements are stored in a plain form if the model fails, which the page says too.
func TestRunningProblemOfPlainRequirements(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	id, hash := planned(t, s)
	g := newGate(s)
	step := sendBeside(t, s, "/api/sessions/"+id+"/spec", `{"plan_sha256": "`+hash+`"}`)
	waitStarted(t, g.started)
	step.leave()
	close(g.open)
	step.wait(t)
	if now := stepNow(t, s, id); !strings.Contains(now.Problem, "Plain requirements were stored") {
		t.Errorf("afterwards %+v", now)
	}
}

func TestRunningStopLeavesQuickStart(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, append(append([]string{quickReady}, planAnswers(t)...), afterPlan(t, designWithoutCode(t))...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	startIt(t, s, id, "")
	waitStarted(t, g.started)
	if now := stopNow(t, s, id); !now.Running || now.Name != workQuick || now.Began == nil {
		t.Errorf("after the stop %+v", now)
	}
	wantSays(t, "a message", say(s, id, "Reminders"), http.StatusConflict, "Wait until the run through all steps has ended, then send this again.")
	close(g.open)
	wantReady(t, ended(t, s, id))
}

func TestRunningStopKeepsBestRevision(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 4), betterText(t, s, id, better), flaws(t, 3)}
	})
	model := slow{s.provider, make(chan struct{}, 3), make(chan struct{}, 1)}
	for range 3 {
		model.left <- struct{}{}
	}
	s.provider = model
	step := sendBeside(t, s, "/api/sessions/"+id+"/improve", `{"plan_sha256": "`+hash+`"}`)
	waitStarted(t, model.waiting) // in the second improvement
	step.leave()
	if now := stopNow(t, s, id); now.Name != quickstart.StepImprove {
		t.Errorf("at the stop %+v", now)
	}
	if got := answer[improvedSpec](t, step.wait(t), http.StatusOK); got.Stop != session.StopPerson || !got.Changed {
		t.Errorf("it ended with %q, changed %t", got.Stop, got.Changed)
	}
	if got := getSpec(t, s, id).Spec.Requirements[0].Text; got != better {
		t.Errorf("stored %q, want the best revision", got)
	}
}
