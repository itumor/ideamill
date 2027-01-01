package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func confirmThem(s *Server, id string, statements ...string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string][]string{"statements": statements}) // cannot fail
	return call(s, "POST", "/api/sessions/"+id+"/assumptions/confirm", string(body))
}

func isDecision(v session.Session, text string) bool {
	return slices.ContainsFunc(v.Brief.Decisions, func(d session.Decision) bool { return d.What == text })
}

func TestConfirmAllAsksNoModel(t *testing.T) {
	s := fakeServer(t) // each call of the model fails
	id := create(t, s, `{"title": "Plants"}`).ID
	texts := []string{"needs: The list has pages", "Mails are sent at night. Why: Nobody reads them then"}
	change(t, s, id, func(v *session.Session) { v.Brief.Assumptions = append(slices.Clone(texts), "It stays") })

	got := answer[session.Session](t, confirmThem(s, id, "S1", "S2"), http.StatusOK)
	if !slices.Equal(got.Brief.Assumptions, []string{"It stays"}) || len(got.Brief.Decisions) != 2 {
		t.Errorf("assumptions %q, decisions %+v", got.Brief.Assumptions, got.Brief.Decisions)
	}
	if len(got.Messages) != 1 || got.Messages[0].Role != "person" || got.Messages[0].At.IsZero() {
		t.Fatalf("messages %+v", got.Messages)
	}
	for i, text := range texts {
		if !isDecision(got, text) || got.Quotes[text].Said != text || !strings.Contains(got.Messages[0].Text, text) {
			t.Errorf("%q is no decision with the words of the person: %+v, message %q", text, got.Quotes, got.Messages[0].Text)
		}
		old := "S" + strconv.Itoa(i+1)
		if st := got.Statements[got.Followed[old]]; st.Text != text || st.Kind != session.KindDecision || st.Message != 0 {
			t.Errorf("%s leads to %+v", old, st)
		}
	}
	if state := stepNow(t, s, id); state.Running {
		t.Errorf("the session is not free again: %+v", state)
	}
}

func TestConfirmedAssumptionKeepsTheSpecification(t *testing.T) {
	const text = "The list has pages"
	s := fakeServer(t)
	id, hash := complete(t, s)
	change(t, s, id, func(v *session.Session) { v.Brief.Assumptions = []string{text} })
	before := read(t, s, id)
	old := statementOf(t, before, session.KindAssumption, text).ID
	n, err := strconv.Atoi(old[1:])
	if err != nil {
		t.Fatal(err)
	}
	change(t, s, id, func(v *session.Session) {
		first := &v.Specs[hash].Requirements[0]
		first.From = append(slices.Clone(first.From), n)
	})
	before = read(t, s, id)

	after := answer[session.Session](t, confirmThem(s, id, old), http.StatusOK)
	next := after.Followed[old]
	if got := answer[traceReport](t, call(s, "GET", "/api/sessions/"+id+"/trace", ""), http.StatusOK); len(got.Gaps) != 0 || got.Covered != got.Needed {
		t.Errorf("%d of %d covered, gaps %+v", got.Covered, got.Needed, got.Gaps)
	}
	wantPoints(t, s, id, 100)
	if !reflect.DeepEqual(after.Specs, before.Specs) {
		t.Error("the stored requirements changed")
	}
	files, err := openSpecFiles(&after)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f.Name, "traceability.md") && (!strings.Contains(f.Text, next+": ") || strings.Contains(f.Text, "no longer in the brief")) {
			t.Errorf("the table does not lead to %s:\n%s", next, f.Text)
		}
	}
}

func TestConfirmIsRefusedWhileAStepRuns(t *testing.T) {
	s := fakeServer(t, askRound)
	id := create(t, s, `{"title": "Plants"}`).ID
	change(t, s, id, func(v *session.Session) { v.Brief.Assumptions = []string{"The list has pages"} })
	before := read(t, s, id)
	g := newGate(s)
	running := sendBeside(t, s, "/api/sessions/"+id+"/messages", `{"text": "A list"}`)
	waitStarted(t, g.started)
	w := confirmThem(s, id, "S1")
	wantError(t, w, http.StatusConflict)
	if body := w.Body.String(); !strings.Contains(body, "Wait until the last message is answered, then ") {
		t.Errorf("the answer says %s", body)
	}
	if after := read(t, s, id); !reflect.DeepEqual(after, before) {
		t.Errorf("something was stored: %+v", after)
	}
	close(g.open)
	running.wait(t)
}

func TestConfirmTakesBackQuestionAboutRefuted(t *testing.T) {
	s, _, id, ids := withAssumptions(t, []string{"part00.go is everything", "There is a part"}, func(ids []string) []string {
		return []string{assumedAll(assumed(ids[0], "refuted", "part00.go", ""), assumed(ids[1], "refuted", "part00.go", ""))}
	})
	if got := answer[session.Session](t, checkThem(s, id), http.StatusOK); len(got.Questions) != 2 {
		t.Fatalf("questions %+v", got.Questions)
	}
	got := answer[session.Session](t, confirmThem(s, id, ids[0]), http.StatusOK)
	if len(got.Questions) != 1 || got.Questions[0].ID != "check-"+ids[1] {
		t.Errorf("questions %+v", got.Questions)
	}
}

func TestConfirmRefusesAllOrNothing(t *testing.T) {
	s := fakeServer(t)
	id := create(t, s, `{"title": "Plants"}`).ID
	change(t, s, id, func(v *session.Session) {
		v.Brief.InScope, v.Brief.Assumptions = []string{"A list"}, []string{"The list has pages"}
	})
	before := read(t, s, id)
	wantError(t, confirmThem(s, id), http.StatusBadRequest)
	wantError(t, confirmThem(s, id, "S2", "S1"), http.StatusNotFound) // S1 is the scope
	wantError(t, confirmThem(s, id, "S2", "S9"), http.StatusNotFound)
	wantError(t, confirmThem(s, "0000000000000000", "S2"), http.StatusNotFound)
	if after := read(t, s, id); !reflect.DeepEqual(after, before) {
		t.Errorf("something was stored: %+v", after)
	}
}
