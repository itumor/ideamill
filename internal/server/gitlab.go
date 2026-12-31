package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/issue"
	"github.com/itumor/ideamill/internal/tracker/jira"
)

func init() {
	register(func(s *Server) {
		s.openGitLab = func() (*gitlab.Client, error) {
			return gitlab.NewFromEnv(gitlab.WithBaseURL(s.cfg.GitLabURL), gitlab.WithCertificate(s.cfg.GitLabCA))
		}
	})
}

// place names the tracker that has a repo, for the sentences to the person.
type place struct {
	name     string // GitHub, GitLab or Jira
	variable string // that holds its token
	gitLab   bool
	jira     bool
}

func placeOf(repo string) place {
	if issue.IsJira(repo) {
		return placeJira
	}
	if issue.IsGitLab(repo) {
		return place{name: "GitLab", variable: gitlab.TokenVariable, gitLab: true}
	}
	return place{name: "GitHub", variable: github.TokenVariable}
}

// openTracker returns the client for a repo that a person approved. The token of a tracker goes only to that
// tracker, and those of GitLab and Jira only to the servers of the settings. The errors name the variable, never the token.
func (s *Server) openTracker(repo string) (publishClient, error) {
	if issue.IsJira(repo) {
		client, err := s.openJira()
		if err != nil {
			return nil, err
		}
		return client, nil
	}
	if !issue.IsGitLab(repo) {
		client, err := s.openPublisher()
		if err != nil {
			return nil, err // not client, which would be an interface that is not nil
		}
		return client, nil
	}
	client, err := s.openGitLab()
	if err != nil {
		return nil, err
	}
	return client, nil
}

// noClient is the sentence for a client that could not be opened.
func (p place) noClient() string {
	switch {
	case strings.TrimSpace(os.Getenv(p.variable)) == "":
		return "Set " + p.variable + " to a token that may write issues and start Ideamill again: the variable is missing."
	case p.jira:
		return "Check " + p.variable + ", --jira-url and --jira-ca and start Ideamill again: one of them cannot be used."
	case p.gitLab:
		return "Check " + p.variable + ", --gitlab-url and --gitlab-ca and start Ideamill again: one of them cannot be used."
	}
	return "Check " + p.variable + " and start Ideamill again: it does not hold a usable token."
}

// refused is the sentence for a token that may not do what publishing needs.
func (p place) refused(repo string) string {
	if p.jira {
		return "Give the account of the token in " + p.variable + " the right to see " + repo +
			" and to create, edit and link issues there: Jira refused it."
	}
	if p.gitLab {
		return "Give the token in " + p.variable + " the scope api and a role that may write issues and labels in " + repo +
			", and check that its issues are turned on: GitLab refused it."
	}
	return "Give the token in " + p.variable + " the right to write issues in " + repo + ": GitHub refused it."
}

// otherGitLab returns the sentence for a project that is not on the GitLab server of the settings, or "".
func (s *Server) otherGitLab(repo string) string {
	name, err := gitlab.ServerName(s.cfg.GitLabURL)
	if err != nil {
		log.Printf("gitlab: %v", err) // Run refuses such an address
		return "Check --gitlab-url and start Ideamill again: it is not an address that can be used."
	}
	if rest := len(name) + 1; len(repo) > rest && strings.EqualFold(repo[:rest], name+"/") && strings.Contains(repo[rest:], "/") {
		return ""
	}
	return fmt.Sprintf("Write the project as %s/group/project, or start Ideamill with another --gitlab-url: this project is on another server.", name)
}

// otherServer returns the sentence for a project that is not on the server of the settings, or "".
func (s *Server) otherServer(repo string) string {
	switch {
	case issue.IsJira(repo):
		return s.otherJira(repo)
	case issue.IsGitLab(repo):
		return s.otherGitLab(repo)
	}
	return ""
}

// chooseProject makes a project on GitLab or in Jira the repo of the session. Nothing is read there, and no
// tracker is called.
func (s *Server) chooseProject(w http.ResponseWriter, store *session.Store, id, repo string) {
	if problem := s.otherServer(repo); problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	sess, err := store.Update(id, func(v *session.Session) error { v.Repo = repo; return nil })
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// isNoRepo reports whether the tracker shows no such repo.
func isNoRepo(err error) bool {
	return errors.Is(err, github.ErrNoRepo) || errors.Is(err, gitlab.ErrNoRepo) || errors.Is(err, jira.ErrNoRepo)
}
