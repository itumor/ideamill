package server

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const autonomousRound = `{
	"say": "I decided the rest.", "against": "", "verdict": "ready", "reason": "", "exists": "", "questions": [], "contradictions": [], "facts": [],
	"reasons": [{"assumption": "The reminder comes at 9.", "why": "Everybody is at work then", "topic": "none"}],
	"open_points": ["Who pays for the chat?"], "settled": [],
	"brief": {"problem": "Plants die.", "users": "One team", "outcome": "No plant dies in a month.",
		"in_scope": ["One reminder each Monday"], "out_of_scope": [], "constraints": [], "decisions": [],
		"assumptions": ["The team has a chat.", "The reminder comes at 9."], "risks": [], "terms": []}
}`

func TestModeChangeMidSession(t *testing.T) {
	// The third answer asks again. It is refused in autonomous, so the fourth one counts.
	s := fakeServer(t, askRound, askRound, askRound, autonomousRound)
	id := create(t, s, `{"title": "Plants"}`).ID
	setMode := func(mode string) {
		t.Helper()
		got := answer[session.Session](t, call(s, "PATCH", "/api/sessions/"+id, `{"mode": "`+mode+`"}`), http.StatusOK)
		if got.Mode != mode {
			t.Fatalf("mode %q, want %q", got.Mode, mode)
		}
	}

	first := answer[session.Session](t, say(s, id, "Something with reminders"), http.StatusOK)
	if first.Mode != "guided" || len(first.Questions) != 2 {
		t.Fatalf("guided: %+v", first)
	}
	setMode("assisted")
	if got := read(t, s, id); len(got.Messages) != 2 || !reflect.DeepEqual(got.Questions, first.Questions) {
		t.Errorf("the new mode changed more than the mode: %+v", got)
	}
	if got := answer[session.Session](t, say(s, id, "For my team"), http.StatusOK); len(got.Questions) != 2 {
		t.Fatalf("assisted: %+v", got)
	}

	setMode("autonomous")
	got := answer[session.Session](t, say(s, id, "Decide the rest"), http.StatusOK)
	if len(got.Questions) != 0 || len(got.Messages) != 6 || got.Mode != "autonomous" {
		t.Errorf("autonomous: %+v", got)
	}
	if points := got.Brief.OpenPoints(); !slices.Equal(points, []string{"Who pays for the chat?"}) {
		t.Errorf("open points %q", points)
	}
	if !strings.Contains(strings.Join(got.Brief.Assumptions, "\n"), "Everybody is at work then") {
		t.Errorf("assumptions without the reason: %q", got.Brief.Assumptions)
	}
	if stored := read(t, s, id); !reflect.DeepEqual(stored, got) {
		t.Errorf("stored %+v, answered %+v", stored, got)
	}
}
