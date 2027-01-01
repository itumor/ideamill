package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// roadmapHub is a hub that also answers the client that only reads.
func roadmapHub(t *testing.T, s *Server) *hub {
	t.Helper()
	h := withHub(t, s)
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
	return h
}

// roadmap returns a session whose run is ready, with a plan that nobody approved.
func roadmap(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id, hash = planned(t, s)
	runIs(t, s, id, session.QuickReady)
	return id, hash
}

func runIs(t *testing.T, s *Server, id, state string) {
	t.Helper()
	change(t, s, id, func(v *session.Session) {
		run := quickstart.New(quickstart.Steps{})
		run.State = state
		v.SetQuick(run)
	})
}

func targetNow(t *testing.T, s *Server, id string) *quickTarget {
	t.Helper()
	return answer[quickAnswer](t, call(s, "GET", "/api/sessions/"+id+"/quick", ""), http.StatusOK).Target
}

func TestRoadmapSaysWhoCanRead(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := roadmapHub(t, s)
	id, _ := roadmap(t, s)
	yes, no := true, false
	for _, tt := range []struct {
		private string
		want    *bool
	}{{"false", &yes}, {"true", &no}, {"null", nil}} {
		h.private = tt.private
		got := targetNow(t, s, id)
		if got == nil || got.Repo != "octo/shop" || got.Problem != "" || (got.Public == nil) != (tt.want == nil) || got.Public != nil && *got.Public != *tt.want {
			t.Errorf("private %s: %+v", tt.private, got)
		}
	}

	change(t, s, id, func(v *session.Session) { v.Repo = "octo/gone" })
	if got := targetNow(t, s, id); got == nil || got.Public != nil || !strings.Contains(got.Problem, "octo/gone") {
		t.Errorf("a repo that is not there: %+v", got)
	}
	before := len(h.calls)
	change(t, s, id, func(v *session.Session) { v.Repo = "" })
	if got := targetNow(t, s, id); got == nil || got.Repo != "" || got.Public != nil || got.Problem != "" {
		t.Errorf("without a repo: %+v", got)
	}
	// A run that is not ready has nothing to publish, so nobody is asked.
	change(t, s, id, func(v *session.Session) { v.Repo = "octo/shop" })
	runIs(t, s, id, session.QuickFailed)
	raw := answer[map[string]json.RawMessage](t, call(s, "GET", "/api/sessions/"+id+"/quick", ""), http.StatusOK)
	if _, ok := raw["target"]; ok || len(h.calls) != before {
		t.Errorf("a run that failed has the target %s after %d calls", raw["target"], len(h.calls)-before)
	}
}

func TestRoadmapNamesMissingToken(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	roadmapHub(t, s)
	id, _ := roadmap(t, s)
	for _, tt := range []struct {
		token, want string
		asked       bool // who can read a public repo is known without a token
	}{{"", "is missing", true}, {"two words", "usable token", false}} {
		t.Setenv(github.TokenVariable, tt.token)
		got := targetNow(t, s, id)
		if got == nil || !strings.Contains(got.Problem, github.TokenVariable) || !strings.Contains(got.Problem, tt.want) || strings.Contains(got.Problem, "two words") {
			t.Fatalf("token %q: %+v", tt.token, got)
		}
		if (got.Public != nil) != tt.asked {
			t.Errorf("token %q: public is %v", tt.token, got.Public)
		}
	}
	// The plan can be taken along all the same.
	if w := call(s, "GET", "/api/sessions/"+id+"/openspec.zip", ""); w.Code == http.StatusServiceUnavailable {
		t.Errorf("the files need a token: %s", w.Body)
	}
}

func TestRoadmapWithoutYesWritesNothing(t *testing.T) {
	s := sessionServer(t)
	h := roadmapHub(t, s)
	opened := 0
	open := s.openPublisher
	s.openPublisher = func() (*github.Client, error) { opened++; return open() }
	id, hash := roadmap(t, s)
	// All that the chat calls while it draws the card.
	for range 3 {
		targetNow(t, s, id)
		read(t, s, id)
		report(t, s, id)
	}
	wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
	if opened != 0 || len(h.writes) != 0 {
		t.Errorf("the client that writes was opened %d times and wrote %q", opened, h.writes)
	}
	wantStage(t, s, id, session.StagePlanned, 0)
}

// The calls of the button, which is pressed again after the tracker broke.
func TestRoadmapBreakAfterThreeIssues(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := roadmapHub(t, s)
	id, _ := roadmap(t, s)
	p := goodPlan()
	for _, key := range []string{"list", "mail"} {
		more := p.Tickets[1]
		more.Key, more.Title, more.Goal = key, "Ticket "+key, "The team can use "+key
		p.Tickets = append(p.Tickets, more)
	}
	save(t, s, id, p)
	press := func(status int) {
		t.Helper()
		hash := report(t, s, id).Hash
		answer[session.Session](t, approve(s, id, hash), http.StatusOK)
		answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK)
		if w := publish(s, id, hash, "octo/shop", false); w.Code != status {
			t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body)
		}
	}

	h.fail = func(call string) int {
		if call == "POST /issues" && len(h.issues) == 3 {
			return http.StatusInternalServerError
		}
		return 0
	}
	press(http.StatusBadGateway)
	if len(h.issues) != 3 || read(t, s, id).Stage != session.StageApproved {
		t.Fatalf("%d issues after the break", len(h.issues))
	}
	h.fail = nil
	press(http.StatusOK)

	got := read(t, s, id)
	titles := map[any]int{}
	for _, issue := range h.issues {
		titles[issue["title"]]++
	}
	if len(h.issues) != 5 || len(titles) != 5 || got.Stage != session.StagePublished {
		t.Errorf("%d issues with %d titles, stage %q", len(h.issues), len(titles), got.Stage)
	}
	for _, key := range []string{"remind", "send", "store", "list", "mail"} {
		if got.Issues[key].Number == 0 {
			t.Errorf("%s has no issue", key)
		}
	}
}
