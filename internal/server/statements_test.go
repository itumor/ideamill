package server

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const (
	chatDecision = "Use the chat"
	firstWords   = "Use the chat, and keep it small."
)

// decisionRound is a ready round with these decisions; the value of each is its quote. replaced
// is the JSON of that list.
func decisionRound(t *testing.T, decisions map[string]string, replaced string) string {
	t.Helper()
	list := []map[string]string{}
	for what, said := range decisions {
		list = append(list, map[string]string{"what": what, "why": "", "said": said, "who": ""})
	}
	return `{"say": "Good.", "against": "A list may be enough.", "verdict": "ready", "reason": "", "exists": "", "questions": [],
		"replaced": ` + replaced + `,
		"brief": {"problem": "Plants die.", "users": "", "outcome": "No plant dies.", "in_scope": ["One reminder"],
			"out_of_scope": [], "constraints": [], "assumptions": [], "risks": [], "terms": [], "decisions": ` + text(t, list) + `}}`
}

// statementOf returns the only statement with that text.
func statementOf(t *testing.T, sess session.Session, kind, text string) session.Statement {
	t.Helper()
	found := []session.Statement{}
	for id, st := range sess.Statements {
		if st.ID != id {
			t.Errorf("%s has the id %s", id, st.ID)
		}
		if st.Kind == kind && st.Text == text {
			found = append(found, st)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d statements %s %q in %+v", len(found), kind, text, sess.Statements)
	}
	return found[0]
}

// decidedSession has the decision for the chat from its first round, before answers.
func decidedSession(t *testing.T, answers ...string) (*Server, session.Session) {
	t.Helper()
	first := decisionRound(t, map[string]string{chatDecision: "Use the chat"}, "[]")
	s := fakeServer(t, append([]string{first}, answers...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	return s, answer[session.Session](t, say(s, id, firstWords), http.StatusOK)
}

func TestForgottenDecisionRefusedAndBriefStays(t *testing.T) {
	out := hushLog(t)
	forgotten := decisionRound(t, nil, "[]")
	s, before := decidedSession(t, forgotten, forgotten)
	wantError(t, say(s, before.ID, "Make it green"), http.StatusBadGateway)
	if !strings.Contains(out.String(), chatDecision) {
		t.Errorf("the log does not name the decision: %s", out)
	}
	if after := read(t, s, before.ID); !reflect.DeepEqual(after, before) {
		t.Errorf("stored %+v, want %+v", after, before)
	}
}

func TestDecisionTakenBackIsGoneAndKeepsNumber(t *testing.T) {
	s, before := decidedSession(t,
		decisionRound(t, nil, `[{"old": "Use the chat", "new": "", "quote": "not the chat after all"}]`),
		decisionRound(t, map[string]string{"Use a poster": "Take a poster"}, "[]"))
	want := statementOf(t, before, session.KindDecision, chatDecision)
	if want.Gone || !want.Confirmed || want.Message != 0 {
		t.Errorf("after the first round: %+v", want)
	}
	answer[session.Session](t, say(s, before.ID, "No, not the chat after all."), http.StatusOK)
	want.Gone = true
	got := read(t, s, before.ID)
	if st := statementOf(t, got, session.KindDecision, chatDecision); st != want {
		t.Errorf("taken back: %+v, want %+v", st, want)
	}
	if len(got.Brief.Decisions) != 0 {
		t.Errorf("decisions %+v", got.Brief.Decisions)
	}

	got = answer[session.Session](t, say(s, before.ID, "Take a poster"), http.StatusOK)
	poster := statementOf(t, got, session.KindDecision, "Use a poster")
	if _, used := before.Statements[poster.ID]; used || poster.Message != 4 || got.Messages[4].Text != "Take a poster" {
		t.Errorf("the new decision: %+v", poster)
	}
}

func TestRewordedStatementKeepsNumber(t *testing.T) {
	const mail = "Use mail"
	s, before := decidedSession(t, decisionRound(t, map[string]string{mail: "Mail is better"},
		`[{"old": "Use the chat", "new": "Use mail", "quote": "Mail is better"}]`))
	want := statementOf(t, before, session.KindDecision, chatDecision)
	want.Text = mail
	answer[session.Session](t, say(s, before.ID, "Mail is better than the chat."), http.StatusOK)
	got := read(t, s, before.ID)
	if st := statementOf(t, got, session.KindDecision, mail); st != want {
		t.Errorf("reworded: %+v, want %+v", st, want)
	}
	if len(got.Statements) != len(before.Statements) {
		t.Errorf("statements %+v", got.Statements)
	}
}

func TestDroppedScopeMarksStatement(t *testing.T) {
	s := sessionServer(t)
	id := withExport(t, s)
	want := statementOf(t, read(t, s, id), session.KindInScope, export)
	if want.Gone {
		t.Fatalf("gone too early: %+v", want)
	}
	got := answer[session.Session](t, take(t, s, id, report(t, s, id).Hash, withoutExport()), http.StatusOK)
	want.Gone = true
	if st := statementOf(t, got, session.KindInScope, export); st != want {
		t.Errorf("dropped: %+v, want %+v", st, want)
	}
	out := statementOf(t, got, session.KindOutOfScope, export)
	if out.Gone || out.ID == want.ID || out.Message != session.NoMessage || !slices.Contains(got.Brief.OutOfScope, export) {
		t.Errorf("out of scope: %+v", out)
	}
	if stored := read(t, s, id); !reflect.DeepEqual(stored, got) {
		t.Errorf("stored %+v, answered %+v", stored, got)
	}
}
