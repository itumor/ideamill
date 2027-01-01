package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// buildHub returns a tracker for the client that writes and for the one that only reads, and a session whose Quick start is
// ready and has its issues. send waits for store, and list is not ready.
func buildHub(t *testing.T, s *Server) (h *labelHub, id, hash string) {
	t.Helper()
	h = withLabelHub(t, s)
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
	p := goodPlan()
	list := p.Tickets[1]
	list.Key, list.Title, list.Open = "list", "Ticket list", []string{"Who pays?"}
	p.Tickets = append(p.Tickets, list)
	id, hash = published(t, s, h, p)
	runIs(t, s, id, session.QuickReady)
	return h, id, hash
}

// hasFactory tells for each ticket whether its issue has the label of the factory.
func hasFactory(t *testing.T, s *Server, h *labelHub, id string) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	sess := read(t, s, id)
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ticket := range sess.Plan.Tickets {
		labels, _ := h.issues[sess.Issues[ticket.Key].Number-1]["labels"].([]map[string]any)
		found[ticket.Key] = slices.ContainsFunc(labels, func(l map[string]any) bool { return l["name"] == "factory" })
	}
	return found
}

// readyKeys are the keys that the chat sends: those with the result ready.
func readyKeys(t *testing.T, s *Server, id string) []string {
	t.Helper()
	var got struct {
		Scores []struct{ Key, Result string }
	}
	if err := json.Unmarshal(call(s, "GET", "/api/sessions/"+id+"/readiness", "").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, score := range got.Scores {
		if score.Result == "ready" {
			keys = append(keys, score.Key)
		}
	}
	return keys
}

func TestQuickBuildLabelsOnlyReadyTickets(t *testing.T) {
	s := sessionServer(t)
	h, id, hash := buildHub(t, s)
	got := answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", readyKeys(t, s, id)...), http.StatusOK)
	if len(got.Released) != 2 {
		t.Errorf("released %+v", got.Released)
	}
	labels := hasFactory(t, s, h, id)
	for key, want := range map[string]bool{"send": true, "store": true, "list": false} {
		if labels[key] != want {
			t.Errorf("%s has the label: %v, want %v", key, labels[key], want)
		}
	}
}

func TestQuickBuildWithoutPressSetsNoLabel(t *testing.T) {
	s := sessionServer(t)
	h, id, _ := buildHub(t, s)
	// All that the chat calls for a published plan without a press.
	for range 2 {
		answer[quickAnswer](t, call(s, "GET", "/api/sessions/"+id+"/quick", ""), http.StatusOK)
		read(t, s, id)
		report(t, s, id)
		answer[progressReport](t, lookAt(s, id), http.StatusOK)
	}
	if len(h.writes) != 0 {
		t.Errorf("written without a press: %q", h.writes)
	}
	for key, has := range hasFactory(t, s, h, id) {
		if has {
			t.Errorf("%s has the label", key)
		}
	}
}

func TestQuickBuildSeesMergedTicket(t *testing.T) {
	s := sessionServer(t)
	h, id, hash := buildHub(t, s)
	answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", readyKeys(t, s, id)...), http.StatusOK)
	if got := answer[progressReport](t, lookAt(s, id), http.StatusOK).Progress; got["store"].State != session.ProgressBuilding || got["send"].State != session.ProgressWaiting {
		t.Errorf("after the press: %+v", got)
	}

	number := read(t, s, id).Issues["store"].Number
	h.mu.Lock()
	h.issues[number-1]["state"] = "closed"
	h.issues[number-1]["labels"] = []map[string]any{{"name": "proofmill-done"}}
	h.mu.Unlock()
	if got := answer[progressReport](t, lookAt(s, id), http.StatusOK).Progress["store"].State; got != session.ProgressMerged {
		t.Errorf("store is %q", got)
	}
	if got := read(t, s, id).Progress["store"].State; got != session.ProgressMerged { // what a reload shows
		t.Errorf("stored is %q", got)
	}
}

func TestQuickBuildRefusedWhileSpecificationIsNotReady(t *testing.T) {
	s := sessionServer(t)
	h, id, hash := buildHub(t, s)
	keys := readyKeys(t, s, id)
	s.gated = true // the session has no specification
	w := releaseThem(t, s, id, hash, "octo/shop", keys...)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "Correct the specification first") || len(h.writes) != 0 {
		t.Errorf("answer %s, writes %q", w.Body, h.writes)
	}
}
