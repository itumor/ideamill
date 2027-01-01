package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	quickReady = `{
		"say": "I decided the rest.", "against": "A shared list may be enough.", "verdict": "ready", "reason": "", "exists": "",
		"questions": [], "contradictions": [], "facts": [], "reasons": [], "open_points": [], "settled": [],
		"brief": {"problem": "Plants die.", "users": "One team", "outcome": "No plant dies in a month.",
			"in_scope": ["One reminder each Monday"], "out_of_scope": [], "constraints": [], "decisions": [], "assumptions": [], "risks": [], "terms": []}
	}`
	quickDrop = `{
		"say": "Better not.", "against": "A shared list may be enough.", "verdict": "drop", "reason": "The calendar does it already.", "exists": "The calendar.",
		"questions": [], "contradictions": [], "facts": [], "reasons": [], "open_points": [], "settled": [],
		"brief": {"problem": "Plants die.", "users": "One team", "outcome": "No plant dies in a month.",
			"in_scope": ["One reminder each Monday"], "out_of_scope": [], "constraints": [], "decisions": [], "assumptions": [], "risks": [], "terms": []}
	}`
	quickText = "Remind my team to water the plants"
)

// quickHub is a codeHub that can also be read with repoStep. It notes each call that is not a GET.
type quickHub struct {
	codeHub
	writesMu sync.Mutex
	writes   []string
}

func (h *quickHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.writesMu.Lock()
		h.writes = append(h.writes, r.Method+" "+r.URL.Path)
		h.writesMu.Unlock()
	}
	switch strings.TrimPrefix(r.URL.Path, "/repos/octo/shop") {
	case "/languages":
		io.WriteString(w, `{"Go": 1}`)
	case "/issues":
		io.WriteString(w, `[]`)
	case "/git/trees/main":
		r.URL.Path = "/repos/octo/shop/git/trees/" + shopTree
		fallthrough
	default:
		h.codeHub.ServeHTTP(w, r)
	}
}

func withQuickHub(t *testing.T, s *Server) *quickHub {
	t.Helper()
	t.Setenv(github.TokenVariable, "fake")
	h := &quickHub{}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
	s.openPublisher = func() (*github.Client, error) {
		return github.NewFromEnv(github.WithBaseURL(server.URL), github.WithWritePause(0))
	}
	return h
}

// designWithoutCode is smallDesign for a run that has no evidence.
func designWithoutCode(t *testing.T) string {
	t.Helper()
	return strings.ReplaceAll(smallDesign(t, "A timer sends mails."), `"E1"`, "")
}

// afterPlan are the answers for the requirements, the design, the review and improving.
func afterPlan(t *testing.T, design string) []string {
	t.Helper()
	return []string{wording(t, criteriaOf(goodPlan())...), design, flaws(t, 0)}
}

// startIt starts a run and returns what the answer says.
func startIt(t *testing.T, s *Server, id, repo string) session.Quick {
	t.Helper()
	return answer[session.Quick](t, call(s, "POST", "/api/sessions/"+id+"/quick", text(t, map[string]string{"text": quickText, "repo": repo})), http.StatusAccepted)
}

func quickNow(t *testing.T, s *Server, id string) session.Quick {
	t.Helper()
	return answer[session.Quick](t, call(s, "GET", "/api/sessions/"+id+"/quick", ""), http.StatusOK)
}

// ended waits for the end of the run and returns its final state.
func ended(t *testing.T, s *Server, id string) session.Quick {
	t.Helper()
	if run := s.quickOf(id); run != nil {
		select {
		case <-run.done:
		case <-time.After(20 * time.Second):
			t.Fatal("the run does not end")
		}
	}
	return quickNow(t, s, id)
}

func stepOf(t *testing.T, run session.Quick, name string) session.QuickStep {
	t.Helper()
	i := slices.IndexFunc(run.Steps, func(s session.QuickStep) bool { return s.Name == name })
	if i < 0 {
		t.Fatalf("no step %q in %+v", name, run)
	}
	return run.Steps[i]
}

func wantReady(t *testing.T, run session.Quick) {
	t.Helper()
	if run.State != session.QuickReady || run.Ended == nil {
		t.Fatalf("the run ended as %+v", run)
	}
	for _, step := range run.Steps {
		if step.Says == "" || step.Began == nil || step.Ended == nil {
			t.Errorf("step %+v", step)
		}
	}
}

// improver answers as the Provider, but the first improvement is made from the specification that is stored then.
type improver struct {
	llm.Provider
	s  *Server
	id string

	mu    *sync.Mutex
	calls *int
	at    int // number of the call that asks for the improvement
}

func (p improver) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	p.mu.Lock()
	*p.calls++
	now := *p.calls
	p.mu.Unlock()
	if now == p.at {
		_, sess, err := p.s.openSession(p.id)
		if err != nil {
			return nil, err
		}
		next := sess.Specs[planHash(sess)].Requirements[0]
		next.Text = better
		return json.Marshal(map[string]any{"requirements": []any{next}})
	}
	return p.Provider.Complete(ctx, r)
}

func TestQuickEndsReady(t *testing.T) {
	hushLog(t)
	flaw := found("The page SHALL do it.", "")
	flaw.Asks = ""
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers = append(answers, naming(t, "part00.go"), proofOfPart00)
	answers = append(answers, wording(t, criteriaOf(goodPlan())...), smallDesign(t, "A timer sends mails."), foundAll(t, flaw), flaws(t, 0))
	s := fakeServer(t, answers...)
	withQuickHub(t, s)
	id := create(t, s, `{"title": "Plants"}`).ID
	s.provider = improver{s.provider, s, id, new(sync.Mutex), new(int), 10}

	if began := startIt(t, s, id, "octo/shop"); began.State != session.QuickRunning || len(began.Steps) != 9 {
		t.Errorf("the answer is %+v", began)
	}
	run := ended(t, s, id)
	wantReady(t, run)
	v := read(t, s, id)
	if v.Mode != modeAutonomous || v.Repo != "octo/shop" || v.Plan == nil || v.Messages[0].Text != quickText {
		t.Errorf("the session is %+v", v)
	}
	spec := v.Specs[planHash(&v)]
	if len(spec.Requirements) != 4 || spec.Design == nil || len(v.Code["octo/shop"].Evidence) != 1 || len(v.Revisions) != 1 {
		t.Errorf("specification %+v, code %+v, %d revisions", spec, v.Code, len(v.Revisions))
	}
	if spec.Requirements[0].Text != better {
		t.Errorf("the specification was not improved: %q, and the step says %q", spec.Requirements[0].Text, stepOf(t, run, quickstart.StepImprove).Says)
	}
	if !s.startRound(id) {
		t.Error("the session is not free after the run")
	}
}

func TestQuickOutlivesRequest(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, append(append([]string{quickReady}, planAnswers(t)...), afterPlan(t, designWithoutCode(t))...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	ctx, cancel := context.WithCancel(t.Context())
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, newRequest("POST", "/api/sessions/"+id+"/quick", strings.NewReader(`{"text": "Water the plants"}`)).WithContext(ctx))
	if w.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	<-g.started // the model works, and the answer is there
	cancel()
	close(g.open)
	wantReady(t, ended(t, s, id))
}

func TestQuickDropMakesNoPlan(t *testing.T) {
	s := fakeServer(t, quickDrop)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	run := ended(t, s, id)
	if run.State != session.QuickDropped || run.Reason != "The calendar does it already." {
		t.Errorf("the run ended as %+v", run)
	}
	if stepOf(t, run, quickstart.StepPlan).Began != nil || read(t, s, id).Plan != nil {
		t.Error("a plan was made")
	}
}

func TestQuickGoesOnWithoutCode(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, append(append([]string{quickReady}, planAnswers(t)...), afterPlan(t, designWithoutCode(t))...)...)
	h := withQuickHub(t, s)
	h.set(func() { h.broken = "/git/ref" })
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "octo/shop")
	run := ended(t, s, id)
	wantReady(t, run)
	if says := stepOf(t, run, quickstart.StepCode).Says; !strings.Contains(says, "could not be read") {
		t.Errorf("the step says %q", says)
	}
	if v := read(t, s, id); len(v.Code) != 0 || len(v.Specs) != 1 {
		t.Errorf("code %+v, specifications %+v", v.Code, v.Specs)
	}
}

func TestQuickFailsWithoutPlan(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, quickReady) // no answer is left for the plan
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	run := ended(t, s, id)
	if run.State != session.QuickFailed || !strings.Contains(run.Reason, `"plan"`) || !strings.Contains(run.Reason, "Try again") {
		t.Errorf("the run ended as %+v", run)
	}
	if stepOf(t, run, quickstart.StepPlan).Says == "" || stepOf(t, run, quickstart.StepRequirements).Began != nil {
		t.Errorf("steps %+v", run.Steps)
	}
	if v := read(t, s, id); v.Plan != nil || v.Brief.Problem == "" {
		t.Error("the brief has to stay, without a plan")
	}
}

func TestQuickStopKeepsWhatIsStored(t *testing.T) {
	hushLog(t)
	s := fakeServer(t, append([]string{quickReady}, planAnswers(t)...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	model := slow{s.provider, make(chan struct{}, 4), make(chan struct{}, 1)}
	for range 4 { // the interview and the plan
		model.left <- struct{}{}
	}
	s.provider = model
	startIt(t, s, id, "")
	<-model.waiting // in the requirements
	before := read(t, s, id)
	answer[session.Quick](t, call(s, "POST", "/api/sessions/"+id+"/quick/stop", ""), http.StatusOK)
	run := ended(t, s, id)
	if run.State != session.QuickStopped || !strings.Contains(run.Reason, "you stopped the run") {
		t.Errorf("the run ended as %+v", run)
	}
	if stepOf(t, run, quickstart.StepRequirements).Says == "" || stepOf(t, run, quickstart.StepDesign).Began != nil {
		t.Errorf("steps %+v", run.Steps)
	}
	v := read(t, s, id)
	if v.Plan == nil || text(t, v.Plan) != text(t, before.Plan) || text(t, v.Brief) != text(t, before.Brief) || len(v.Specs) != 0 {
		t.Errorf("stored %+v", v)
	}
	// Without a run, stopping changes nothing.
	if again := answer[session.Quick](t, call(s, "POST", "/api/sessions/"+id+"/quick/stop", ""), http.StatusOK); text(t, again) != text(t, run) {
		t.Errorf("stopped again: %+v", again)
	}
}

func TestQuickApprovesAndPublishesNothing(t *testing.T) {
	hushLog(t)
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers = append(answers, naming(t, "part00.go"), proofOfPart00)
	s := fakeServer(t, append(answers, afterPlan(t, smallDesign(t, "A timer sends mails."))...)...)
	h := withQuickHub(t, s)
	publisher := s.openPublisher
	opened := make(chan struct{}, 100)
	s.openPublisher = func() (*github.Client, error) { opened <- struct{}{}; return publisher() }
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "octo/shop")
	wantReady(t, ended(t, s, id))
	wantStage(t, s, id, session.StagePlanned, 0)
	if v := read(t, s, id); len(v.Issues) != 0 || len(v.Specifications) != 0 {
		t.Errorf("issues %+v, specifications %+v", v.Issues, v.Specifications)
	}
	h.writesMu.Lock()
	defer h.writesMu.Unlock()
	if len(opened) != 0 || len(h.writes) != 0 {
		t.Errorf("the client that writes was opened %d times and wrote %q", len(opened), h.writes)
	}
}

func TestQuickAllowsTwoRuns(t *testing.T) {
	s := fakeServer(t, quickDrop)
	g := newGate(s)
	var ids []string
	for range 3 {
		ids = append(ids, create(t, s, `{"title": "Plants"}`).ID)
	}
	startIt(t, s, ids[0], "")
	startIt(t, s, ids[1], "")
	w := call(s, "POST", "/api/sessions/"+ids[2]+"/quick", `{"text": "Plants"}`)
	wantSays(t, "the third run", w, http.StatusTooManyRequests, "Wait until another run has finished, then start this one: at most 2 runs work at the same time.")
	if v := read(t, s, ids[2]); v.Mode != defaultMode || len(v.Quick) != 0 {
		t.Errorf("the refused run changed the session: %+v", v)
	}
	// The end of one run makes room, and the refused session is free.
	<-g.started
	<-g.started
	call(s, "POST", "/api/sessions/"+ids[0]+"/quick/stop", "")
	ended(t, s, ids[0])
	startIt(t, s, ids[2], "")
	<-g.started
	for _, id := range ids[1:] {
		call(s, "POST", "/api/sessions/"+id+"/quick/stop", "")
		ended(t, s, id)
	}
}

func TestQuickHoldsTheSession(t *testing.T) {
	s := fakeServer(t, quickDrop)
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	startIt(t, s, id, "")
	<-g.started
	wantError(t, say(s, id, "And the balcony"), http.StatusConflict)
	wantError(t, makeIt(s, id), http.StatusConflict)
	wantError(t, call(s, "POST", "/api/sessions/"+id+"/quick", `{"text": "Again"}`), http.StatusConflict)
	if now := quickNow(t, s, id); now.State != session.QuickRunning || stepOf(t, now, quickstart.StepInterview).Began == nil {
		t.Errorf("the run is %+v", now)
	}
	close(g.open)
	ended(t, s, id)
	if !s.startRound(id) {
		t.Error("the session is not free after the run")
	}
}

func TestQuickNeverAllowsPrivateCode(t *testing.T) {
	hushLog(t)
	for _, allowed := range []bool{false, true} { // whether the person allowed it before
		answers := append([]string{quickReady}, planAnswers(t)...)
		design := designWithoutCode(t)
		if allowed {
			answers = append(answers, naming(t, "part00.go"), proofOfPart00)
			design = smallDesign(t, "A timer sends mails.")
		}
		s := fakeServer(t, append(answers, afterPlan(t, design)...)...)
		h := withQuickHub(t, s)
		h.set(func() { h.private = true })
		id := create(t, s, `{"title": "Plants"}`).ID
		change(t, s, id, func(v *session.Session) {
			v.Code["octo/shop"] = session.Code{Private: true, Allowed: allowed, Files: []session.CodeFile{}, LeftOut: []session.CodeFile{}, Evidence: []session.Evidence{}}
		})
		startIt(t, s, id, "octo/shop")
		run := ended(t, s, id)
		wantReady(t, run)
		code := read(t, s, id).Code["octo/shop"]
		if code.Allowed != allowed || (len(code.Files) > 0) != allowed || slices.Contains(h.files(), "part00.go") != allowed {
			t.Errorf("allowed %t: code %+v, asked for %q", allowed, code, h.files())
		}
		if says := stepOf(t, run, quickstart.StepCode).Says; strings.Contains(says, "the repo is private") == allowed {
			t.Errorf("allowed %t: the step says %q", allowed, says)
		}
	}
}

func TestQuickRefusals(t *testing.T) {
	s := fakeServer(t, quickDrop)
	id := create(t, s, `{"title": "Plants"}`).ID
	path := "/api/sessions/" + id + "/quick"
	wantError(t, call(s, "POST", path, `{"text": " "}`), http.StatusBadRequest)
	wantError(t, call(s, "POST", path, `{"text": "Plants", "repo": "../x"}`), http.StatusBadRequest)
	wantError(t, call(s, "POST", "/api/sessions/"+unknownID+"/quick", `{"text": "Plants"}`), http.StatusNotFound)
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/quick", ""), http.StatusNotFound)
	s.provider = nil
	wantError(t, call(s, "POST", path, `{"text": "Plants"}`), http.StatusServiceUnavailable)
	if now := quickNow(t, s, id); now.State != "" || read(t, s, id).Mode != defaultMode {
		t.Errorf("a refused run left %+v", now)
	}
	if !s.startRound(id) {
		t.Error("the session is not free after the refusals")
	}
}

// A run that the end of the program cut off is not shown as running, and nothing goes on with it.
func TestQuickAfterRestart(t *testing.T) {
	s := fakeServer(t)
	id := create(t, s, `{"title": "Plants"}`).ID
	change(t, s, id, func(v *session.Session) { v.SetQuick(quickstart.New(quickstart.Steps{})) })
	if now := quickNow(t, s, id); now.State != session.QuickStopped || now.Reason == "" {
		t.Errorf("the run is %+v", now)
	}
}

func TestQuickEndsWithTheProgram(t *testing.T) {
	s := fakeServer(t, quickDrop)
	life, end := context.WithCancel(t.Context())
	s.life = life
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	startIt(t, s, id, "")
	<-g.started
	end()
	s.waitForQuickRuns(20 * time.Second)
	v := read(t, s, id)
	if run, _ := v.LatestQuick(); run.State != session.QuickStopped || run.Reason != quickCutOff {
		t.Errorf("stored %+v", run)
	}
}

// breaking is a model that panics.
type breaking struct{}

func (breaking) Complete(context.Context, llm.Request) (json.RawMessage, error) {
	panic(errors.New("broken"))
}

func TestQuickSurvivesPanic(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	s.provider = breaking{}
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	if run := ended(t, s, id); run.State != session.QuickFailed || !strings.Contains(run.Reason, "interview") {
		t.Errorf("the run ended as %+v", run)
	}
}
