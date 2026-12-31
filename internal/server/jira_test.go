package server

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/jira"
	"github.com/itumor/ideamill/internal/tracker/jira/jiratest"
)

// withJira puts a Jira in memory behind the server. Every call to another tracker fails the test.
func withJira(t *testing.T, s *Server, cloud bool) *jiratest.Server {
	t.Helper()
	j := jiratest.New(t, cloud)
	t.Setenv(jira.TokenVariable, j.Token)
	s.cfg.JiraURL = j.URL
	s.openJira = func() (*jira.Client, error) {
		return jira.NewFromEnv(jira.WithBaseURL(s.cfg.JiraURL), jira.WithWritePause(0))
	}
	s.openPublisher = func() (*github.Client, error) {
		t.Error("the client of GitHub was opened")
		return github.New("fake")
	}
	s.openGitHub = func() (*github.Reader, error) {
		t.Error("the reader of GitHub was opened")
		return github.NewReaderFromEnv()
	}
	s.openGitLab = func() (*gitlab.Client, error) {
		t.Error("the client of GitLab was opened")
		return gitlab.New("fake")
	}
	return j
}

func chooseRepo(s *Server, id, repo string) int {
	return call(s, "POST", "/api/sessions/"+id+"/repo", `{"repo": "`+repo+`"}`).Code
}

// readyJira returns a session whose plan is approved for the project of j.
func readyJira(t *testing.T, s *Server, j *jiratest.Server) (id, hash string) {
	t.Helper()
	id = scoped(t, s)
	if status := chooseRepo(s, id, j.Repo()); status != http.StatusOK {
		t.Fatalf("the project cannot be chosen: status %d", status)
	}
	save(t, s, id, goodPlan())
	hash = report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	return id, hash
}

func TestPublishJira(t *testing.T) {
	for _, cloud := range []bool{true, false} {
		name := "data-center"
		if cloud {
			name = "cloud"
		}
		t.Run(name, func(t *testing.T) {
			hushLog(t)
			s := sessionServer(t)
			j := withJira(t, s, cloud)
			id, hash := readyJira(t, s, j)
			if j.Calls != 0 {
				t.Errorf("%d calls for choosing the project", j.Calls)
			}
			for _, public := range []bool{false, true} {
				j.Public = public
				got := answer[publishReport](t, publish(s, id, hash, j.Repo(), true), http.StatusOK)
				if got.Public != public || got.Repo != j.Repo() || len(got.Created) != 3 {
					t.Errorf("public %v: %+v", public, got)
				}
			}

			// The page names the field, and nothing is created.
			j.Required = []jiratest.Field{{Type: "Task", ID: "customfield_1", Name: "Cost centre"}}
			for _, dryRun := range []bool{true, false} {
				w := publish(s, id, hash, j.Repo(), dryRun)
				wantError(t, w, http.StatusUnprocessableEntity)
				if !strings.Contains(w.Body.String(), "Cost centre") {
					t.Errorf("got %s", w.Body)
				}
			}
			if len(j.Writes) != 0 {
				t.Errorf("wrote %v", j.Writes)
			}
			j.Required = nil

			// The first issue is there, and nobody heard of it.
			create := j.Calls
			answer[publishReport](t, publish(s, id, hash, j.Repo(), true), http.StatusOK)
			j.BreakAt, j.Lost = j.Calls+(j.Calls-create)+1, true
			w := publish(s, id, hash, j.Repo(), false)
			wantError(t, w, http.StatusBadGateway)
			if len(j.Issues) != 1 || !strings.Contains(w.Body.String(), "Jira") || strings.Contains(w.Body.String(), "Git") {
				t.Errorf("%d issues, %s", len(j.Issues), w.Body)
			}
			answer[publishReport](t, publish(s, id, hash, j.Repo(), false), http.StatusOK)
			stored := read(t, s, id)
			if len(j.Issues) != 3 || stored.Stage != session.StagePublished || stored.Issues["store"].Repo != j.Repo() || stored.Issues["store"].Number == 0 {
				t.Errorf("%d issues, session %+v", len(j.Issues), stored)
			}

			// What only works with GitHub says so, without a call.
			calls := j.Calls
			for path, body := range map[string]string{
				"release":  `{"plan_sha256": "` + hash + `", "repo": "` + j.Repo() + `", "keys": ["store"]}`,
				"progress": `{}`, "evidence": `{}`,
			} {
				w := call(s, "POST", "/api/sessions/"+id+"/"+path, body)
				wantError(t, w, http.StatusConflict)
				if !strings.Contains(w.Body.String(), "Jira") || strings.Contains(w.Body.String(), "GitLab") {
					t.Errorf("%s: %s", path, w.Body)
				}
			}
			if j.Calls != calls {
				t.Errorf("%d more calls", j.Calls-calls)
			}
		})
	}
}

func TestJiraProjectOfAnotherServer(t *testing.T) {
	s := sessionServer(t)
	j := withJira(t, s, true)
	id := scoped(t, s)
	for _, repo := range []string{"jira:example.atlassian.net/SHOP", "jira:example.atlassian.net", j.Repo() + "-1", strings.ToLower(j.Repo())} {
		if status := chooseRepo(s, id, repo); status != http.StatusBadRequest {
			t.Errorf("%s: status %d", repo, status)
		}
	}
	// The setting changed after the project was chosen.
	id, hash := readyJira(t, s, j)
	for url, want := range map[string]string{"": "--jira-url", "https://example.atlassian.net": "jira:example.atlassian.net/KEY"} {
		s.cfg.JiraURL = url
		w := publish(s, id, hash, j.Repo(), true)
		wantError(t, w, http.StatusConflict)
		if !strings.Contains(w.Body.String(), want) || j.Calls != 0 {
			t.Errorf("%d calls, %s", j.Calls, w.Body)
		}
	}
}

func TestPublishJiraToken(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	j := withJira(t, s, true)
	id, hash := readyJira(t, s, j)
	for _, tt := range []struct {
		token, want string
		status      int
	}{
		{"", "is missing", http.StatusServiceUnavailable},
		{"fake:", "cannot be used", http.StatusServiceUnavailable},
		{"fake", "does not accept the token", http.StatusBadGateway},
	} {
		t.Setenv(jira.TokenVariable, tt.token)
		w := publish(s, id, hash, j.Repo(), true)
		wantError(t, w, tt.status)
		body := w.Body.String()
		if !strings.Contains(body, "IDEAMILL_JIRA_TOKEN") || !strings.Contains(body, tt.want) || strings.Contains(body, "fake") || strings.Contains(body, "Git") {
			t.Errorf("token %q: %s", tt.token, body)
		}
	}
}

func TestRunRefusesBadJira(t *testing.T) {
	for _, cfg := range []Config{
		{JiraURL: "http://jira.example.org"},
		{JiraURL: "https://fake@jira.example.org"},
		{JiraCA: filepath.Join(t.TempDir(), "none.pem")},
	} {
		cfg.Listen, cfg.Data, cfg.LLM = "127.0.0.1:0", t.TempDir(), "claude"
		err := Run(t.Context(), cfg, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "--jira-") || strings.Contains(err.Error(), "fake") {
			t.Errorf("%+v: got %v", cfg, err)
		}
	}
}
