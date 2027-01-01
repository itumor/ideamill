package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// homelessRoadmap returns a session whose run is ready, with a plan that nobody approved and no repo.
func homelessRoadmap(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id = scoped(t, s)
	save(t, s, id, specPlan())
	runIs(t, s, id, session.QuickReady)
	return id, report(t, s, id).Hash
}

// quickCreate sends what the button sends for a new repo when the person chose nothing but the name.
func quickCreate(t *testing.T, s *Server, id, hash string) *httptest.ResponseRecorder {
	t.Helper()
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	return createIt(t, s, id, hash, map[string]any{"license": "", "private": true})
}

// publishNew sends the rest of what the button sends.
func publishNew(t *testing.T, s *Server, id, hash string) {
	t.Helper()
	if dry := answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK); dry.Public || len(dry.Doubles) != 0 {
		t.Errorf("the dry run would make the card ask again: %+v", dry)
	}
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
}

// creations counts how often a repo was created.
func (h *creationHub) creations() int {
	n := 0
	for _, call := range h.writes {
		if strings.HasSuffix(call, "/repos") {
			n++
		}
	}
	return n
}

func wantEveryIssue(t *testing.T, s *Server, h *creationHub, id string) {
	t.Helper()
	got := read(t, s, id)
	if got.Repo != "octo/shop" || got.Stage != session.StagePublished || len(got.NewRepos) != 0 {
		t.Errorf("repo %q, stage %q, unfinished %v", got.Repo, got.Stage, got.NewRepos)
	}
	for _, key := range []string{"remind", "send", "store"} {
		if got.Issues[key].Number == 0 || got.Issues[key].Repo != "octo/shop" {
			t.Errorf("%s has the issue %+v", key, got.Issues[key])
		}
	}
	if len(h.issues) != 3 || h.creations() != 1 {
		t.Errorf("%d issues and %d new repos, want 3 and 1", len(h.issues), h.creations())
	}
}

func TestQuickNewRepoThenEveryIssue(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id, hash := homelessRoadmap(t, s)
	answer[tracker.NewRepoResult](t, quickCreate(t, s, id, hash), http.StatusOK)
	publishNew(t, s, id, hash)
	wantEveryIssue(t, s, h, id)
}

func TestQuickNewRepoIsPrivateByDefault(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id, hash := homelessRoadmap(t, s)
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	// Nothing is said about who can read it.
	got := answer[tracker.NewRepoResult](t, createIt(t, s, id, hash, map[string]any{"license": ""}), http.StatusOK)
	if license, _ := h.created["license_template"].(string); !got.Private || h.created["private"] != true || license != "" {
		t.Errorf("got %+v, created with %v", got, h.created)
	}
}

func TestQuickNewRepoTakenNameChangesNothing(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	h.exists = true
	id, hash := homelessRoadmap(t, s)
	w := quickCreate(t, s, id, hash)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "Choose another name") {
		t.Errorf("body %s", w.Body)
	}
	if got := read(t, s, id); len(h.writes) != 0 || got.Repo != "" || len(got.NewRepos) != 0 || len(got.Issues) != 0 {
		t.Errorf("writes %v, repo %q, unfinished %v, issues %v", h.writes, got.Repo, got.NewRepos, got.Issues)
	}
}

func TestQuickNewRepoGoesOnAfterBreak(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id, hash := homelessRoadmap(t, s)
	h.fails = "POST /git/trees"
	wantError(t, quickCreate(t, s, id, hash), http.StatusBadGateway)
	// From this the card knows with which repo it goes on, also after a reload.
	if begun, ok := read(t, s, id).NewRepos["octo/shop"]; !ok || !begun.Private || begun.License != "" {
		t.Fatalf("the session forgot the repo: %+v", begun)
	}
	h.fails = ""
	answer[tracker.NewRepoResult](t, quickCreate(t, s, id, hash), http.StatusOK)
	publishNew(t, s, id, hash)
	wantEveryIssue(t, s, h, id)
}

func TestQuickNewRepoOwnerOnlyReads(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := roadmapHub(t, s)
	s.openPublisher = func() (*github.Client, error) {
		t.Error("the client that writes was opened")
		return nil, os.ErrInvalid
	}
	id, _ := homelessRoadmap(t, s)
	path := "/api/sessions/" + id + "/newrepo"
	targetNow(t, s, id)
	if len(h.calls) != 0 {
		t.Errorf("the state of the run called GitHub: %v", h.calls)
	}
	type owned struct {
		Owner string `json:"owner"`
	}
	if got := answer[owned](t, call(s, "GET", path, ""), http.StatusOK); got.Owner != "octocat" {
		t.Errorf("owner %q", got.Owner)
	}
	if len(h.writes) != 0 {
		t.Errorf("writes %v", h.writes)
	}
	wantStage(t, s, id, session.StagePlanned, 0)
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/newrepo", ""), http.StatusNotFound)

	h.fail = func(string) int { return http.StatusUnauthorized }
	w := call(s, "GET", path, "")
	wantError(t, w, http.StatusBadGateway)
	if !strings.Contains(w.Body.String(), github.TokenVariable) {
		t.Errorf("body %s", w.Body)
	}
	before := slices.Clone(h.calls)
	for _, token := range []string{"", "two words"} {
		t.Setenv(github.TokenVariable, token)
		w := call(s, "GET", path, "")
		wantError(t, w, http.StatusServiceUnavailable)
		if !strings.Contains(w.Body.String(), github.TokenVariable) || strings.Contains(w.Body.String(), "two words") {
			t.Errorf("token %q: body %s", token, w.Body)
		}
	}
	if !slices.Equal(h.calls, before) {
		t.Errorf("GitHub was called without a token: %v", h.calls)
	}
}
