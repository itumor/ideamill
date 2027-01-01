package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// targetTimeout is for asking who can read the repo, so that a slow tracker does not hold up the chat.
const targetTimeout = 10 * time.Second

// quickAnswer is the state of a run, and with one that is ready where its issues would go and what the person has to decide.
type quickAnswer struct {
	session.Quick
	Target    *quickTarget    `json:"target,omitempty"`
	Decisions *quickDecisions `json:"decisions,omitempty"`
}

// quickTarget is what a person has to know of the repo before they decide about the issues.
type quickTarget struct {
	Repo    string `json:"repo"`              // empty without one
	Public  *bool  `json:"public,omitempty"`  // everybody can read it; missing if nobody knows
	Problem string `json:"problem,omitempty"` // what to do first, such as setting the token: without it no issue can be created
}

// withTarget adds the target and the decisions to a run that is ready.
func (s *Server) withTarget(ctx context.Context, sess *session.Session, run session.Quick) quickAnswer {
	answer := quickAnswer{Quick: run}
	if run.State == session.QuickReady {
		target := s.targetOf(ctx, sess.Repo)
		answer.Target = &target
		answer.Decisions = s.quickDecisionsOf(sess)
	}
	return answer
}

// targetOf asks who can read the repo. It only reads, and on GitHub with a client that cannot write.
func (s *Server) targetOf(ctx context.Context, repo string) quickTarget {
	target := quickTarget{Repo: repo}
	if repo == "" {
		return target
	}
	if target.Problem = s.otherServer(repo); target.Problem != "" {
		return target
	}
	at := placeOf(repo)
	standIn := s.cfg.GitHubURL != "" && !at.gitLab && !at.jira // it needs no token
	if !standIn && strings.TrimSpace(os.Getenv(at.variable)) == "" {
		target.Problem = at.noClient() // who can read a repo on GitHub is known without a token all the same
	}
	reader, err := s.openVisibility(repo)
	if err != nil {
		log.Printf("look who can read the repo: %v", err) // names the variable, never the token
		target.Problem = at.noClient()
		return target
	}

	ctx, cancel := s.stepContext(ctx, targetTimeout)
	defer cancel()
	public, err := reader.IsPublic(ctx, repo)
	if err == nil {
		target.Public = &public
		return target
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		log.Printf("look who can read the repo: %v", err)
	}
	// A limit or a slow answer can be over when the person decides, and the dry run asks again. These stay.
	if target.Problem == "" && (isNoRepo(err) || errors.Is(err, issue.ErrToken)) {
		out := &sentenceWriter{header: http.Header{}}
		writePublishError(out, repo, err)
		target.Problem = out.sentence
	}
	return target
}

// visibility says who can read a repo.
type visibility interface {
	IsPublic(ctx context.Context, repo string) (bool, error)
}

// openVisibility never opens the client that writes to GitHub.
func (s *Server) openVisibility(repo string) (visibility, error) {
	if issue.IsGitLab(repo) || issue.IsJira(repo) {
		return s.openTracker(repo)
	}
	reader, err := s.openGitHub()
	if err != nil {
		return nil, err // not reader, which would be an interface that is not nil
	}
	return reader, nil
}
