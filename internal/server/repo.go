package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const repoTimeout = 2 * time.Minute // for all calls of one reading together

func init() {
	register(func(s *Server) {
		s.openGitHub = func() (*github.Reader, error) {
			if s.cfg.GitHubURL != "" {
				return github.NewReader(standInToken, standInOptions(s.cfg)...)
			}
			return github.NewReaderFromEnv()
		}
		s.handle("POST /api/sessions/{id}/repo", s.readRepo)
	})
}

// readRepo makes a repo the repo of the session. It does not take the lock of startRound, because a person can choose
// another repo while the model works.
func (s *Server) readRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo string `json:"repo"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Repo = strings.TrimSpace(in.Repo)
	problem := checkSession(nil, nil, &in.Repo)
	if in.Repo == "" {
		problem = howToWriteRepo
	}
	if problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	extendDeadlines(w, repoTimeout+10*time.Second)
	sess, err := s.repoStep(r.Context(), r.PathValue("id"), in.Repo)
	writeStep(w, sess, err)
}

// repoStep reads a repo, makes it the repo of the session and stores what was read. If the repo cannot be read, the
// session stays as it is. A project on GitLab or in Jira is only chosen. The name of the repo is one that checkSession takes.
func (s *Server) repoStep(caller context.Context, id, repo string) (*session.Session, error) {
	store, _, err := s.openSession(id) // before GitHub is asked
	if err != nil {
		return nil, err
	}
	if issue.IsGitLab(repo) || issue.IsJira(repo) {
		return s.chooseProject(caller, store, id, repo)
	}
	reader, err := s.openGitHub()
	if err != nil {
		log.Printf("read a repo: %v", err)
		return nil, noToken(err)
	}

	ctx, cancel := s.stepContext(caller, repoTimeout)
	defer cancel()
	content, err := reader.Read(ctx, repo)
	if err != nil {
		return nil, repoError(caller, repo, err)
	}
	return storeStep(caller, store, id, func(v *session.Session) error {
		if v.Repos == nil { // a file of an older version
			v.Repos = map[string]session.RepoContent{}
		}
		old := v.Repos[repo]
		content.Facts = stillTrue(old.Facts, old, content)
		v.Repo = repo
		v.Repos[repo] = content
		return nil
	})
}

// noToken is the error for a token of GitHub that cannot be used. The cause names the variable, never the token.
func noToken(err error) error {
	return &stepError{http.StatusServiceUnavailable, "Check " + github.TokenVariable + " and start Ideamill again: it does not hold a usable token.", err}
}

func writeRepoError(w http.ResponseWriter, r *http.Request, repo string, err error) {
	writeStepError(w, repoError(r.Context(), repo, err))
}

// repoError says what to do after an error of GitHub, and logs one that nobody caused by leaving.
func repoError(caller context.Context, repo string, err error) error {
	var failed *github.Error
	switch {
	case errors.Is(err, github.ErrNoRepo):
		return &stepError{http.StatusNotFound, "Check the name, or set " + github.TokenVariable +
			" to a token that may read the repo and start Ideamill again: GitHub shows no repo " + repo + ".", err}
	case errors.Is(err, github.ErrToken):
		return &stepError{http.StatusBadGateway, "Check " + github.TokenVariable + " and start Ideamill again: GitHub does not accept the token.", err}
	case errors.Is(err, github.ErrLimit):
		return &stepError{http.StatusServiceUnavailable, "Try again later: GitHub allows no more calls now, and it allows more of them with a token in " + github.TokenVariable + ".", err}
	}
	if caller.Err() == nil {
		log.Printf("read the repo %s: %v", repo, err) // these errors hold no token
	}
	switch {
	case errors.As(err, &failed) && failed.Status == http.StatusForbidden:
		return &stepError{http.StatusBadGateway, "Give the token in " + github.TokenVariable + " the right to read the files and the issues of " + repo + ": GitHub refused it.", err}
	case errors.Is(err, context.DeadlineExceeded):
		return &stepError{http.StatusGatewayTimeout, "Try again: GitHub took too long.", err}
	}
	return &stepError{http.StatusBadGateway, "Try again, or look at the output of Ideamill: the repo could not be read.", err}
}

// storeFacts puts the facts of a round into v, unless the session has another repo by
// now. before is the session that the round worked with.
func storeFacts(v, before *session.Session, facts []session.Fact) {
	content, ok := v.Repos[v.Repo]
	if !ok || v.Repo != before.Repo {
		return
	}
	content.Facts = stillTrue(facts, before.Repos[before.Repo], content)
	v.Repos[v.Repo] = content
}

// stillTrue returns the facts whose file is the same in both contents, because a repo can
// be read again after a fact was found.
func stillTrue(facts []session.Fact, from, to session.RepoContent) []session.Fact {
	texts := map[string]string{}
	for _, f := range from.Files {
		texts[f.Path] = f.Text
	}
	same := map[string]bool{}
	for _, f := range to.Files {
		text, ok := texts[f.Path]
		same[f.Path] = ok && text == f.Text
	}
	kept := []session.Fact{}
	for _, fact := range facts {
		if same[fact.File] {
			kept = append(kept, fact)
		}
	}
	return kept
}
