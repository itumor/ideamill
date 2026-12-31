package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func chooseDouble(s *Server, id, hash, repo, key string, number int, choice string) *httptest.ResponseRecorder {
	return call(s, "PUT", "/api/sessions/"+id+"/doubles",
		fmt.Sprintf(`{"plan_sha256": %q, "repo": %q, "key": %q, "number": %d, "choice": %q}`, hash, repo, key, number, choice))
}

func withOldIssue(h *hub) {
	h.issues = append(h.issues, map[string]any{
		"id": 1001, "number": 1, "title": "The store", "body": "Somewhere to keep them", "state": "open",
		"user": map[string]any{"id": 6}, "html_url": "https://github.com/octo/shop/issues/1",
	})
}

func TestDoublesChoiceIsStored(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	withOldIssue(h)
	id, hash := ready(t, s)

	// Without a click the ticket is created, and looking stores nothing.
	got := answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK)
	if len(got.Created) != 3 || len(got.Doubles) != 1 || got.Doubles[0].Key != "store" || got.Doubles[0].Number != 1 || got.Doubles[0].Choice != session.ChoiceCreate {
		t.Fatalf("report %+v", got)
	}
	if v := read(t, s, id); len(v.Doubles) != 0 {
		t.Errorf("stored without a click: %+v", v.Doubles)
	}

	for _, choice := range []string{session.ChoiceLink, session.ChoiceCreate, session.ChoiceLeave} {
		sess := answer[session.Session](t, chooseDouble(s, id, hash, "octo/shop", "store", 1, choice), http.StatusOK)
		want := map[string]session.Double{"store": {Repo: "octo/shop", Number: 1, Ticket: session.TicketHash(goodPlan().Tickets[1]), Choice: choice}}
		if !reflect.DeepEqual(sess.Doubles, want) || !reflect.DeepEqual(read(t, s, id).Doubles, want) {
			t.Errorf("stored %+v, want %+v", sess.Doubles, want)
		}
		if sess.Stage != session.StageApproved {
			t.Errorf("the choice changed the stage to %s", sess.Stage)
		}
		got = answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK)
		if len(got.Doubles) != 1 || got.Doubles[0].Choice != choice {
			t.Errorf("report %+v, want the choice %s", got.Doubles, choice)
		}
	}
	if len(got.Created) != 2 {
		t.Errorf("created %+v", got.Created)
	}
	if len(h.writes) != 0 {
		t.Errorf("written to GitHub: %v", h.writes)
	}
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	if len(h.issues) != 3 {
		t.Errorf("%d issues, want the old one, the epic and one ticket", len(h.issues))
	}
}

func TestDoublesRefused(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := ready(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Issues = map[string]session.Issue{"send": {Repo: "octo/shop", Number: 3}}
	})
	empty := create(t, s, `{"title": "No plan", "repo": "octo/shop"}`).ID
	for _, tt := range []struct {
		id, hash, repo, key string
		number              int
		choice              string
		want                int
	}{
		{id, hash, "octo/shop", "store", 1, "", http.StatusBadRequest},
		{id, hash, "octo/shop", "store", 1, "delete", http.StatusBadRequest},
		{id, hash, "octo/shop", "store", 0, "leave", http.StatusBadRequest},
		{id, "", "octo/shop", "store", 1, "leave", http.StatusBadRequest},
		{id, hash, "", "store", 1, "leave", http.StatusBadRequest},
		{id, hash, "octo/shop", "", 1, "leave", http.StatusBadRequest},
		{id, "other", "octo/shop", "store", 1, "leave", http.StatusConflict},
		{id, hash, "octo/other", "store", 1, "leave", http.StatusConflict},
		{id, hash, "octo/shop", "send", 1, "leave", http.StatusConflict},   // has an issue
		{id, hash, "octo/shop", "remind", 1, "leave", http.StatusNotFound}, // an epic
		{empty, hash, "octo/shop", "store", 1, "leave", http.StatusNotFound},
		{unknownID, hash, "octo/shop", "store", 1, "leave", http.StatusNotFound},
	} {
		wantError(t, chooseDouble(s, tt.id, tt.hash, tt.repo, tt.key, tt.number, tt.choice), tt.want)
	}
	s.publishing.Store(id, true)
	wantError(t, chooseDouble(s, id, hash, "octo/shop", "store", 1, "leave"), http.StatusConflict)
	s.publishing.Delete(id)
	if v := read(t, s, id); len(v.Doubles) != 0 || len(h.calls) != 0 {
		t.Errorf("stored %+v, called %v", v.Doubles, h.calls)
	}
}

func TestDoublesModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/doubles.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
}
