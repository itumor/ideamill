package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/session"
)

const (
	clearFeedback   = `{"understood": "The mail comes too late.", "question": ""}`
	unclearFeedback = `{"understood": "Something is wrong with the mail.", "question": "What is wrong with it?"}`
)

// tried returns a published session with the tickets send and store. The model gives these answers.
func tried(t *testing.T, answers ...string) (*Server, string) {
	t.Helper()
	s := fakeServer(t, answers...)
	id, _ := ready(t, s)
	change(t, s, id, func(v *session.Session) { v.Stage = session.StagePublished })
	return s, id
}

func opine(t *testing.T, s *Server, id string, body map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "POST", "/api/sessions/"+id+"/feedback", text(t, body))
}

func TestFeedbackIsKeptWordForWord(t *testing.T) {
	s, id := tried(t, unclearFeedback, clearFeedback)
	said := "  Hm, the mail…\n\tis <b>\"bad\"</b> & odd \\ "
	answered := " too late!\n"

	first := answer[session.Session](t, opine(t, s, id, map[string]string{"text": said}), http.StatusOK).Feedback["F1"]
	if first.Said != said || first.Understood != "Something is wrong with the mail." || first.Question != "What is wrong with it?" || first.Answer != "" {
		t.Errorf("after the first round: %+v", first)
	}
	answer[session.Session](t, opine(t, s, id, map[string]string{"text": answered, "answers": "F1"}), http.StatusOK)

	stored := read(t, s, id)
	got := stored.Feedback["F1"]
	if len(stored.Feedback) != 1 || got.Said != said || got.Answer != answered {
		t.Errorf("the words changed: %+v", stored.Feedback)
	}
	if got.Understood != "The mail comes too late." || got.Question != first.Question || !got.At.Equal(first.At) {
		t.Errorf("beside the words: %+v", got)
	}
	if got.Answered == nil || got.Answered.Before(got.At) {
		t.Errorf("the answer has the time %v", got.Answered)
	}
	if stored.Stage != session.StagePublished || len(stored.Messages) != 0 {
		t.Error("the feedback changed the stage or the interview")
	}
	wantError(t, opine(t, s, id, map[string]string{"text": "More", "answers": "F1"}), http.StatusConflict)
}

func TestFeedbackForOneTicketAndTheWhole(t *testing.T) {
	s, id := tried(t, clearFeedback, clearFeedback)
	start := time.Now().Add(-time.Second)
	answer[session.Session](t, opine(t, s, id, map[string]string{"text": "Late", "ticket": "send"}), http.StatusOK)
	answer[session.Session](t, opine(t, s, id, map[string]string{"text": "Nice", "ticket": ""}), http.StatusOK)
	got := read(t, s, id).Feedback
	for number, want := range map[string]session.Feedback{"F1": {Ticket: "send", Said: "Late"}, "F2": {Said: "Nice"}} {
		f := got[number]
		if f.Ticket != want.Ticket || f.Said != want.Said {
			t.Errorf("%s: got %+v", number, f)
		}
		if f.At.Before(start) || f.At.After(time.Now()) {
			t.Errorf("%s: it has the time %v", number, f.At)
		}
	}
}

func TestFeedbackNeedsAPublishedSession(t *testing.T) {
	s := fakeServer(t, clearFeedback)
	id, _ := ready(t, s)
	for _, stage := range []string{session.StageInterview, session.StagePlanned, session.StageApproved} {
		change(t, s, id, func(v *session.Session) { v.Stage = stage })
		w := opine(t, s, id, map[string]string{"text": "Nice"})
		wantError(t, w, http.StatusConflict)
		if !strings.Contains(w.Body.String(), "Publish the plan first") {
			t.Errorf("%s: %s", stage, w.Body)
		}
	}
	if n := len(read(t, s, id).Feedback); n != 0 {
		t.Errorf("%d were stored", n)
	}
	change(t, s, id, func(v *session.Session) { v.Stage = session.StagePublished })
	answer[session.Session](t, opine(t, s, id, map[string]string{"text": "Nice"}), http.StatusOK) // the model was not asked before
}

func TestFeedbackRefused(t *testing.T) {
	hushLog(t)
	s, id := tried(t, clearFeedback) // one answer: the refused calls must not use it
	for _, tc := range []struct {
		body   map[string]string
		status int
	}{
		{map[string]string{"text": " \n"}, http.StatusBadRequest},
		{map[string]string{"text": "Late", "ticket": "send", "answers": "F1"}, http.StatusBadRequest},
		{map[string]string{"text": "Late", "ticket": "remind"}, http.StatusNotFound}, // an epic
		{map[string]string{"text": "Late", "answers": "F1"}, http.StatusNotFound},
	} {
		wantError(t, opine(t, s, id, tc.body), tc.status)
	}
	wantError(t, opine(t, s, "0123456789abcdef", map[string]string{"text": "Late"}), http.StatusNotFound)
	answer[session.Session](t, opine(t, s, id, map[string]string{"text": "Late"}), http.StatusOK)
	wantError(t, opine(t, s, id, map[string]string{"text": "Later", "answers": "F1"}), http.StatusConflict) // it was clear

	wantError(t, opine(t, s, id, map[string]string{"text": "Again"}), http.StatusBadGateway) // the model fails
	if n := len(read(t, s, id).Feedback); n != 1 {
		t.Errorf("%d are stored", n)
	}
}

func TestFeedbackWhileThePlanChanges(t *testing.T) {
	s, id := tried(t, clearFeedback)
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	body := text(t, map[string]string{"text": "Late", "ticket": "send"})
	go func() { done <- call(s, "POST", "/api/sessions/"+id+"/feedback", body) }()
	<-g.started
	wantError(t, opine(t, s, id, map[string]string{"text": "Second"}), http.StatusConflict)
	change(t, s, id, func(v *session.Session) { v.Plan.Tickets = v.Plan.Tickets[1:] })
	close(g.open)
	wantError(t, <-done, http.StatusNotFound)
	if n := len(read(t, s, id).Feedback); n != 0 {
		t.Errorf("%d were stored", n)
	}
}
