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

// readRepo reads a repo, makes it the repo of the session and stores what was read. If
// the repo cannot be read, the session stays as it is. A project on GitLab or in Jira is only chosen.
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
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	if _, err := store.Get(id); err != nil { // before GitHub is asked
		writeSessionError(w, err)
		return
	}
	if issue.IsGitLab(in.Repo) || issue.IsJira(in.Repo) {
		s.chooseProject(w, store, id, in.Repo)
		return
	}
	reader, err := s.openGitHub()
	if err != nil {
		log.Printf("read a repo: %v", err)
		writeError(w, http.StatusServiceUnavailable, "Check "+github.TokenVariable+" and start Ideamill again: it does not hold a usable token.")
		return
	}

	extendDeadlines(w, repoTimeout+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), repoTimeout)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	content, err := reader.Read(ctx, in.Repo)
	if err != nil {
		writeRepoError(w, r, in.Repo, err)
		return
	}
	sess, err := store.Update(id, func(v *session.Session) error {
		if v.Repos == nil { // a file of an older version
			v.Repos = map[string]session.RepoContent{}
		}
		old := v.Repos[in.Repo]
		content.Facts = stillTrue(old.Facts, old, content)
		v.Repo = in.Repo
		v.Repos[in.Repo] = content
		return nil
	})
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func writeRepoError(w http.ResponseWriter, r *http.Request, repo string, err error) {
	var failed *github.Error
	switch {
	case errors.Is(err, github.ErrNoRepo):
		writeError(w, http.StatusNotFound, "Check the name, or set "+github.TokenVariable+
			" to a token that may read the repo and start Ideamill again: GitHub shows no repo "+repo+".")
		return
	case errors.Is(err, github.ErrToken):
		writeError(w, http.StatusBadGateway, "Check "+github.TokenVariable+" and start Ideamill again: GitHub does not accept the token.")
		return
	case errors.Is(err, github.ErrLimit):
		writeError(w, http.StatusServiceUnavailable, "Try again later: GitHub allows no more calls now, and it allows more of them with a token in "+github.TokenVariable+".")
		return
	}
	if r.Context().Err() == nil {
		log.Printf("read the repo %s: %v", repo, err) // these errors hold no token
	}
	switch {
	case errors.As(err, &failed) && failed.Status == http.StatusForbidden:
		writeError(w, http.StatusBadGateway, "Give the token in "+github.TokenVariable+" the right to read the files and the issues of "+repo+": GitHub refused it.")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "Try again: GitHub took too long.")
	default:
		writeError(w, http.StatusBadGateway, "Try again, or look at the output of Ideamill: the repo could not be read.")
	}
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
