package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const (
	accessTitle  = "Who can open the list"
	accessAnswer = "Only I can open the list."
)

// notedAccess improves in the mode autonomous, which asks about access.
func notedAccess(t *testing.T) (s *Server, id string) {
	t.Helper()
	s, id, hash := perfect(t, plainFlaw(t, accessTitle, accessAnswer))
	change(t, s, id, func(v *session.Session) { v.Mode, v.HandEdited = modeAutonomous, nil })
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	return s, id
}

func TestImprovingKeepsPointNotes(t *testing.T) {
	s, id := notedAccess(t)
	// The page gets the session from this route.
	v := answer[session.Session](t, call(s, "GET", "/api/sessions/"+id, ""), http.StatusOK)
	if points := v.Brief.OpenPoints(); len(points) != 1 || points[0] != accessQuestion {
		t.Errorf("open points %q", points)
	}
	note := v.PointNotes[session.QuestionID(accessQuestion)]
	if note.Text != accessQuestion || note.Title != accessTitle || note.Recommended != accessAnswer {
		t.Errorf("notes %+v", v.PointNotes)
	}
}

func TestAnsweredPointLosesNote(t *testing.T) {
	s, id := notedAccess(t)
	p := *read(t, s, id).Plan
	heard := &listening{Provider: fakeServer(t,
		advise(t, advice{1, "person", "Who can open the list?", accessAnswer, "It is your list."}),
		changesAnswer(t, writesInto(p, p.Tickets[0].Key, accessAnswer))).provider}
	s.provider = heard

	list := answer[settleAnswer](t, settleIt(t, s, id), http.StatusOK)
	if len(list.Questions) != 1 || len(heard.prompts) != 1 || !strings.Contains(heard.prompts[0], accessTitle) || !strings.Contains(heard.prompts[0], accessAnswer) {
		t.Fatalf("questions %+v, prompts %q", list.Questions, heard.prompts)
	}
	if v := read(t, s, id); len(v.PointNotes) != 1 {
		t.Errorf("before the answer: %+v", v.PointNotes)
	}
	if got := answer[settleAnswer](t, settleIt(t, s, id, list.Questions...), http.StatusOK); got.Settled != 1 {
		t.Errorf("answer %+v", got.settledReport)
	}
	if v := read(t, s, id); len(v.PointNotes) != 0 || len(v.Brief.OpenPoints()) != 0 {
		t.Errorf("after the answer: %+v, points %q", v.PointNotes, v.Brief.OpenPoints())
	}
}
