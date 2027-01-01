package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

func improveIt(s *Server, id, hash string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/improve", `{"plan_sha256": "`+hash+`"}`)
}

// perfect gives s these answers of a model and returns it with a session with 100 points.
func perfect(t *testing.T, answers ...string) (s *Server, id, hash string) {
	t.Helper()
	s = gatedServer(t, "")
	s.provider = fakeServer(t, answers...).provider
	id, hash = complete(t, s)
	return s, id, hash
}

// flaws is a review with so many findings at R1, which cost 4 points each.
func flaws(t *testing.T, n int) string {
	t.Helper()
	findings := []session.ReviewFinding{}
	for i := range n {
		findings = append(findings, session.ReviewFinding{
			Category: []string{quality.Specification, quality.Acceptance, quality.Design, quality.Intent}[i], Severity: quality.Major, Place: "R1",
			Quote: "No plant dies in a month", Wrong: "Something is missing.", Write: "Write it.",
		})
	}
	return foundAll(t, findings...)
}

const accessQuestion = "Who has access to the list?"

// accessFlaw is a review with one finding that needs a decision about access rights.
func accessFlaw(t *testing.T) string {
	t.Helper()
	return foundAll(t, session.ReviewFinding{
		Category: quality.Specification, Severity: quality.Major, Place: "R1", Quote: "No plant dies in a month",
		Wrong: "Nothing says who has access.", Write: "Only administrators have access.", Asks: accessQuestion,
	})
}

// betterText is an improvement that gives R1 another text.
func betterText(t *testing.T, s *Server, id, text string) string {
	t.Helper()
	r := getSpec(t, s, id).Spec.Requirements[0]
	r.Text = text
	return improvementOf(t, r)
}

func improvementOf(t *testing.T, r plan.Requirement) string {
	t.Helper()
	return text(t, map[string]any{"requirements": []plan.Requirement{r}})
}

// perfectWith is perfect for answers that need the stored session.
func perfectWith(t *testing.T, answers func(s *Server, id string) []string) (s *Server, id, hash string) {
	t.Helper()
	s, id, hash = perfect(t)
	s.provider = fakeServer(t, answers(s, id)...).provider
	return s, id, hash
}

const better = "The system SHALL list the plants for send by name."

func TestImproveAsksAboutAccess(t *testing.T) {
	s, id, hash := perfect(t, accessFlaw(t))
	before := getSpec(t, s, id)
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopQuestions || got.Asked != 1 || got.Changed || got.Rounds != 0 {
		t.Errorf("answer %+v", got)
	}
	v := read(t, s, id)
	if len(v.Questions) != 1 || v.Questions[0].Text != accessQuestion || v.Questions[0].Recommended != "Only administrators have access." || v.Questions[0].ID == "" {
		t.Errorf("questions %+v", v.Questions)
	}
	after := getSpec(t, s, id)
	if after.SpecHash != before.SpecHash || strings.Contains(text(t, after.Spec), "dministrator") || strings.Contains(text(t, v.Plan), "dministrator") || strings.Contains(text(t, v.Brief), "dministrator") {
		t.Error("the specification has an answer that nobody gave")
	}
	if rev := v.Revisions[after.SpecHash]; rev.Stop != session.StopQuestions || rev.Plan != hash || rev.Report.Score == 0 {
		t.Errorf("revision %+v", rev)
	}
}

func TestImproveAutonomousNotesOpenPoint(t *testing.T) {
	s, id, hash := perfect(t, accessFlaw(t), accessFlaw(t))
	change(t, s, id, func(v *session.Session) { v.Mode = modeAutonomous })
	for range 2 { // the second run does not note it again
		got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
		if got.Stop != session.StopQuestions {
			t.Errorf("answer %+v", got)
		}
		change(t, s, id, func(v *session.Session) { v.Reviews = nil })
	}
	v := read(t, s, id)
	if points := v.Brief.OpenPoints(); len(points) != 1 || points[0] != accessQuestion || len(v.Questions) != 0 {
		t.Errorf("open points %q, questions %+v", points, v.Questions)
	}
}

// slow is a model that answers until it has given so many answers, and then waits for the end.
type slow struct {
	llm.Provider
	left    chan struct{} // one entry for each answer
	waiting chan struct{}
}

func (p slow) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	select {
	case <-p.left:
		return p.Provider.Complete(ctx, r)
	default:
	}
	p.waiting <- struct{}{}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestImproveStoppedKeepsBest(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 4), betterText(t, s, id, better), flaws(t, 3)}
	})
	model := slow{s.provider, make(chan struct{}, 3), make(chan struct{}, 1)}
	for range 3 {
		model.left <- struct{}{}
	}
	s.provider = model
	running := make(chan *httptest.ResponseRecorder, 1)
	go func() { running <- improveIt(s, id, hash) }()
	<-model.waiting // in the second improvement

	path := "/api/sessions/" + id + "/improve"
	if now := answer[improveProgress](t, call(s, "GET", path, ""), http.StatusOK); now != (improveProgress{Running: true, Round: 2, Limit: 3, Calls: 4}) {
		t.Errorf("progress %+v", now)
	}
	wantError(t, improveIt(s, id, hash), http.StatusConflict) // one at a time
	answer[improveProgress](t, call(s, "POST", path+"/stop", ""), http.StatusOK)
	got := answer[improvedSpec](t, <-running, http.StatusOK)
	if got.Stop != session.StopPerson || !got.Changed || got.Score != 88 {
		t.Errorf("answer %+v", got)
	}
	now := getSpec(t, s, id)
	if now.Spec.Requirements[0].Text != better || len(read(t, s, id).Revisions) != 1 || len(read(t, s, id).Reviews) != 1 {
		t.Errorf("stored %q", now.Spec.Requirements[0].Text)
	}
	if now := answer[improveProgress](t, call(s, "POST", path+"/stop", ""), http.StatusOK); now.Running {
		t.Error("it still runs")
	}
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/improve", ""), http.StatusNotFound)
}

func TestImproveAfterAnswerRunsOneRound(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		ready := text(t, map[string]any{"say": "Good.", "against": "A list may be enough.", "verdict": "ready", "questions": []any{}, "brief": read(t, s, id).Brief})
		return []string{
			accessFlaw(t),                                          // the first run
			ready,                                                  // the answer of the person
			flaws(t, 4), betterText(t, s, id, better), flaws(t, 3), // one round, though there is more to do
		}
	})
	if got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK); got.Asked != 1 {
		t.Fatalf("answer %+v", got)
	}
	answer[session.Session](t, say(s, id, "Only for your own team."), http.StatusOK)
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopLimit || got.Rounds != 1 || got.Calls != 3 {
		t.Errorf("stopped by %q after %d rounds and %d calls", got.Stop, got.Rounds, got.Calls)
	}
}

// A run that is stopped before it looked at the answer leaves the answer, and its one round, to the next run.
func TestImproveStoppedKeepsAnswer(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		ready := text(t, map[string]any{"say": "Good.", "against": "A list may be enough.", "verdict": "ready", "questions": []any{}, "brief": read(t, s, id).Brief})
		return []string{accessFlaw(t), ready, flaws(t, 4), betterText(t, s, id, better), flaws(t, 3)}
	})
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	answer[session.Session](t, say(s, id, "Only for your own team."), http.StatusOK)

	model := s.provider
	for range 2 { // stopping twice does not lose it either
		waiting := slow{model, make(chan struct{}), make(chan struct{}, 1)}
		s.provider = waiting
		running := make(chan *httptest.ResponseRecorder, 1)
		go func() { running <- improveIt(s, id, hash) }()
		<-waiting.waiting // in the first review
		answer[improveProgress](t, call(s, "POST", "/api/sessions/"+id+"/improve/stop", ""), http.StatusOK)
		if got := answer[improvedSpec](t, <-running, http.StatusOK); got.Stop != session.StopPerson || got.Rounds != 0 || got.Changed {
			t.Errorf("answer %+v", got)
		}
	}

	s.provider = model
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopLimit || got.Rounds != 1 || got.Calls != 3 {
		t.Errorf("stopped by %q after %d rounds and %d calls", got.Stop, got.Rounds, got.Calls)
	}
	v := read(t, s, id)
	if latest, _ := v.LatestRevision(); latest.Answered {
		t.Error("the answer still waits")
	}
}

func TestImproveTakesApprovalBack(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 1), flaws(t, 3), betterText(t, s, id, better), flaws(t, 0)}
	})
	answer[session.Session](t, approveBoth(s, id, hash, getSpec(t, s, id).SpecHash), http.StatusOK)
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK) // it is good enough, so nothing changes
	wantStage(t, s, id, session.StageApproved, 1)

	change(t, s, id, func(v *session.Session) { v.Reviews = nil })
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopPassed || !got.Changed {
		t.Errorf("answer %+v", got)
	}
	wantStage(t, s, id, session.StagePlanned, 1)
}

func TestImproveDefaultRounds(t *testing.T) {
	for value, want := range map[string]int{"": 3, "0": 0, "2": 2, "20": 20} {
		if got, err := specRounds(Config{SpecRounds: value}); err != nil || got != want {
			t.Errorf("%q: %d rounds, %v, want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"-1", "21", "x", "1.5"} {
		if _, err := specRounds(Config{SpecRounds: value}); err == nil {
			t.Errorf("%q is taken", value)
		}
	}
}

func TestImproveZeroRoundsIsOff(t *testing.T) {
	s, id, hash := perfect(t)
	s.cfg.SpecRounds = "0"
	s.provider = nobody{t}
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != stopOff || got.Calls != 0 || len(read(t, s, id).Revisions) != 0 {
		t.Errorf("answer %+v", got)
	}
}

func TestImproveRefused(t *testing.T) {
	hushLog(t)
	s, id, hash := perfect(t)
	s.provider = nobody{t}
	wantError(t, improveIt(s, id, ""), http.StatusBadRequest)
	wantError(t, improveIt(s, id, "abc"), http.StatusConflict)
	wantError(t, improveIt(s, unknownID, hash), http.StatusNotFound)
	wantError(t, improveIt(s, scoped(t, s), hash), http.StatusNotFound) // no plan
	s.provider = nil
	wantError(t, improveIt(s, id, hash), http.StatusServiceUnavailable)
	s.provider = fakeServer(t).provider
	wantError(t, improveIt(s, id, hash), http.StatusBadGateway)
	if got := read(t, s, id); len(got.Revisions)+len(got.Reviews) != 0 {
		t.Errorf("stored %+v", got.Revisions)
	}
}

// What a person saves while the model works wins.
func TestImproveChangedMeanwhile(t *testing.T) {
	s, id, hash := perfect(t, accessFlaw(t))
	g := newGate(s)
	running := make(chan *httptest.ResponseRecorder, 1)
	go func() { running <- improveIt(s, id, hash) }()
	<-g.started
	now := getSpec(t, s, id)
	now.Spec.Requirements[0].Text = better
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, now.Spec), http.StatusOK)
	close(g.open)
	wantError(t, <-running, http.StatusConflict)
	if v := read(t, s, id); len(v.Questions)+len(v.Revisions) != 0 || getSpec(t, s, id).Spec.Requirements[0].Text != better {
		t.Errorf("stored %+v", v.Revisions)
	}
}

// What a person wrote into the design stays, and the rest of it does not.
func TestImproveKeepsCorrectedDesign(t *testing.T) {
	hushLog(t)
	part := func(text string) string {
		return `{"design": {"parts": [{"topic": "` + plan.TopicArchitecture + `", "text": "` + text + `", "evidence": ["E1"]}]}}`
	}
	s, id, hash := perfect(t, flaws(t, 4), part("A queue reads the list."), flaws(t, 3), part("A cloud reads the list."), part("A cloud reads the list."))
	s.cfg.SpecRounds = "1"
	if got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK); !got.Changed {
		t.Errorf("words of a model were kept: %+v", got)
	}
	now := getSpec(t, s, id)
	now.Spec.Design.Parts[1].Text = "A person reads the list."
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, now.Spec), http.StatusOK)
	stored := getSpec(t, s, id)
	// The review of the other words counts for these here, to save an answer.
	change(t, s, id, func(v *session.Session) { v.Reviews[stored.SpecHash] = v.Reviews[now.SpecHash] })
	if got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK); got.Changed || got.Stop != session.StopNoGain {
		t.Errorf("answer %+v", got)
	}
	if text := getSpec(t, s, id).Spec.Design.Parts[1].Text; text != "A person reads the list." {
		t.Errorf("the design says %q", text)
	}
}

func TestPutSpecRefusesAsBefore(t *testing.T) {
	s, id, _ := perfect(t)
	before := read(t, s, id)
	now := getSpec(t, s, id)
	now.Spec.Design.Parts[1].Text = "Other"
	wantError(t, putSpec(t, s, id, now.Hash, "abc", now.Spec), http.StatusConflict)
	wantError(t, call(s, "PUT", "/api/sessions/"+id+"/spec", `{"spec": {}`), http.StatusBadRequest)
	wantError(t, call(s, "PUT", "/api/sessions/"+id+"/spec", `{"plan_sha256": "`+strings.Repeat("a", maxBody)+`"}`), http.StatusRequestEntityTooLarge)
	if after := read(t, s, id); len(after.DesignEdits) != 0 || !after.Updated.Equal(before.Updated) {
		t.Errorf("stored %v", after.DesignEdits)
	}
}

func TestImproveSurvivesLostModel(t *testing.T) {
	hushLog(t)
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 4), betterText(t, s, id, better), flaws(t, 3)}
	})
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK) // the file has no more answers
	if got.Stop != session.StopFailed || !got.Changed || getSpec(t, s, id).Spec.Requirements[0].Text != better {
		t.Errorf("answer %+v", got)
	}
}

// A save that is refused takes no protection from the design that stays.
func TestRefusedSaveKeepsCorrectedDesign(t *testing.T) {
	s, id, _ := perfect(t)
	now := getSpec(t, s, id)
	now.Spec.Design.Parts[1].Text = "A person reads the list."
	answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, now.Spec), http.StatusOK)

	now = getSpec(t, s, id)
	mine := now.Spec.Design.Parts[1]
	now.Spec.Design.Parts[1].Text = "A robot reads the list."
	now.Spec.Requirements[0].ID = "R999999999" // too high
	wantError(t, putSpec(t, s, id, now.Hash, now.SpecHash, now.Spec), http.StatusBadRequest)
	if v := read(t, s, id); getSpec(t, s, id).Spec.Design.Parts[1].Text != mine.Text || !v.PartCorrected(mine) {
		t.Errorf("edits %v", v.DesignEdits)
	}
}
