package server

import (
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/gitlab/gitlabtest"
)

// withLab puts a GitLab in memory behind the server. Every call to GitHub fails the test.
func withLab(t *testing.T, s *Server) *gitlabtest.Server {
	t.Helper()
	t.Setenv(gitlab.TokenVariable, gitlabtest.Token)
	g := gitlabtest.New(t)
	s.cfg.GitLabURL = g.URL
	s.openGitLab = func() (*gitlab.Client, error) {
		return gitlab.NewFromEnv(gitlab.WithBaseURL(s.cfg.GitLabURL), gitlab.WithWritePause(0))
	}
	s.openPublisher = func() (*github.Client, error) {
		t.Error("the client of GitHub was opened")
		return github.New("fake")
	}
	s.openGitHub = func() (*github.Reader, error) {
		t.Error("the reader of GitHub was opened")
		return github.NewReaderFromEnv()
	}
	return g
}

func chooseLab(s *Server, id, repo string) int {
	return call(s, "POST", "/api/sessions/"+id+"/repo", `{"repo": "`+repo+`"}`).Code
}

// readyLab returns a session whose plan is approved for the project on g.
func readyLab(t *testing.T, s *Server, g *gitlabtest.Server) (id, hash string) {
	t.Helper()
	id = scoped(t, s)
	if status := chooseLab(s, id, g.Repo()); status != http.StatusOK {
		t.Fatalf("the project cannot be chosen: status %d", status)
	}
	save(t, s, id, goodPlan())
	hash = report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	return id, hash
}

func TestPublishGitLabGroupsInsideGroups(t *testing.T) {
	s := sessionServer(t)
	g := withLab(t, s)
	id, hash := readyLab(t, s, g)
	if g.Calls != 0 || !strings.HasSuffix(g.Repo(), "/group/subgroup/project") {
		t.Errorf("%d calls for choosing %s", g.Calls, g.Repo())
	}
	for _, visibility := range []string{"private", "internal", "public"} {
		g.Visibility = visibility
		got := answer[publishReport](t, publish(s, id, hash, g.Repo(), true), http.StatusOK)
		if got.Public != (visibility == "public") || got.Repo != g.Repo() || len(got.Created) != 3 || !slices.Contains(got.Labels, "epic") {
			t.Errorf("%s: %+v", visibility, got)
		}
	}
	if len(g.Writes) != 0 {
		t.Errorf("the dry run wrote %v", g.Writes)
	}
	got := answer[publishReport](t, publish(s, id, hash, g.Repo(), false), http.StatusOK)
	if len(got.Created) != 3 || len(g.Issues) != 3 || len(g.Links) != 3 {
		t.Errorf("%+v, %d issues, links %v", got, len(g.Issues), g.Links)
	}
	stored := read(t, s, id)
	if stored.Stage != session.StagePublished || stored.Issues["store"].Repo != g.Repo() || stored.Issues["store"].Number == 0 {
		t.Errorf("session %+v", stored)
	}
	if again := answer[publishReport](t, publish(s, id, hash, g.Repo(), false), http.StatusOK); len(again.Created) != 0 || len(g.Issues) != 3 {
		t.Errorf("created again: %+v", again.Created)
	}
}

func TestPublishGitLabGoesOnAfterBreak(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	g := withLab(t, s)
	id, hash := readyLab(t, s, g)
	g.BreakAt, g.Lost = 6, true // the first issue is there, and nobody heard of it
	w := publish(s, id, hash, g.Repo(), false)
	wantError(t, w, http.StatusBadGateway)
	if len(g.Issues) != 1 || !strings.Contains(w.Body.String(), "GitLab") || strings.Contains(w.Body.String(), "GitHub") {
		t.Errorf("%d issues, %s", len(g.Issues), w.Body)
	}
	answer[publishReport](t, publish(s, id, hash, g.Repo(), false), http.StatusOK)
	if len(g.Issues) != 3 {
		t.Errorf("%d issues", len(g.Issues))
	}
}

func TestReleaseRefusedForGitLab(t *testing.T) {
	s := sessionServer(t)
	g := withLab(t, s)
	id, hash := readyLab(t, s, g)
	answer[publishReport](t, publish(s, id, hash, g.Repo(), false), http.StatusOK)
	calls := g.Calls
	w := call(s, "POST", "/api/sessions/"+id+"/release", `{"plan_sha256": "`+hash+`", "repo": "`+g.Repo()+`", "keys": ["store"]}`)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "only with GitHub") || g.Calls != calls {
		t.Errorf("%d more calls, %s", g.Calls-calls, w.Body)
	}
	for _, issue := range g.Issues {
		if slices.Contains(issue.Labels, "factory") {
			t.Errorf("issue %d has the labels %v", issue.Number, issue.Labels)
		}
	}
}

func TestGitLabProjectOfAnotherServer(t *testing.T) {
	s := sessionServer(t)
	g := withLab(t, s)
	id := scoped(t, s)
	for _, repo := range []string{"gitlab.com/group/project", "github.com/octo/shop", "octo/shop/issues", g.Repo() + "/..", g.Repo() + "/-/issues"} {
		if status := chooseLab(s, id, repo); status != http.StatusBadRequest {
			t.Errorf("%s: status %d", repo, status)
		}
	}
	// The setting changed after the project was chosen.
	id, hash := readyLab(t, s, g)
	repo := g.Repo()
	s.cfg.GitLabURL = ""
	w := publish(s, id, hash, repo, true)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "gitlab.com/group/project") || g.Calls != 0 {
		t.Errorf("%d calls, %s", g.Calls, w.Body)
	}
}

func TestPublishGitLabToken(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	g := withLab(t, s)
	id, hash := readyLab(t, s, g)
	for _, tt := range []struct {
		token, want string
		status      int
	}{
		{"", "is missing", http.StatusServiceUnavailable},
		{"canary words", "cannot be used", http.StatusServiceUnavailable},
		{"canary", "does not accept the token", http.StatusBadGateway},
	} {
		t.Setenv(gitlab.TokenVariable, tt.token)
		w := publish(s, id, hash, g.Repo(), true)
		wantError(t, w, tt.status)
		body := w.Body.String()
		if !strings.Contains(body, "IDEAMILL_GITLAB_TOKEN") || !strings.Contains(body, tt.want) || strings.Contains(body, "canary") || strings.Contains(body, "GitHub") {
			t.Errorf("token %q: %s", tt.token, body)
		}
	}
}

func TestRunRefusesBadGitLab(t *testing.T) {
	for _, cfg := range []Config{
		{GitLabURL: "http://gitlab.example.org"},
		{GitLabURL: "https://me:canary@gitlab.example.org"},
		{GitLabCA: filepath.Join(t.TempDir(), "none.pem")},
	} {
		cfg.Listen, cfg.Data, cfg.LLM = "127.0.0.1:0", t.TempDir(), "claude"
		err := Run(t.Context(), cfg, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "--gitlab-") || strings.Contains(err.Error(), "canary") {
			t.Errorf("%+v: got %v", cfg, err)
		}
	}
}
