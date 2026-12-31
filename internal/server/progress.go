package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const progressEach = 3 * time.Second // for the calls about one issue, on top of repoTimeout

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/progress", s.lookAtProgress)
	})
}

// progressReport is what Ideamill knows of the issues, by the key of the epic or the ticket.
type progressReport struct {
	Progress map[string]session.Progress `json:"progress"`
}

// lookAtProgress reads what became of the published issues and stores it. The client is the one that
// cannot write. If GitHub does not answer, the session keeps what was known.
func (s *Server) lookAtProgress(w http.ResponseWriter, r *http.Request) {
	if !readJSON(w, r, &struct{}{}) {
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	issues := tracker.Published(sess)
	if len(issues) == 0 { // GitHub is not needed, and no token either
		writeJSON(w, http.StatusOK, progressReport{sess.Progress})
		return
	}
	if issue.IsGitLab(sess.Repo) || issue.IsJira(sess.Repo) { // no token for GitHub is needed to say so
		writeProgressError(w, r, sess.Repo, tracker.ErrNotOnGitHub)
		return
	}
	reader, err := s.openGitHub()
	if err != nil {
		log.Printf("look at the issues: %v", err) // names the variable, never the token
		writeError(w, http.StatusServiceUnavailable, "Check "+github.TokenVariable+" and start Ideamill again: it does not hold a usable token.")
		return
	}

	limit := repoTimeout + time.Duration(len(issues))*progressEach
	extendDeadlines(w, limit+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	repo := sess.Repo
	sess, err = tracker.Look(ctx, reader, tracker.Session{Store: store, ID: id})
	if err != nil {
		writeProgressError(w, r, repo, err)
		return
	}
	writeJSON(w, http.StatusOK, progressReport{sess.Progress})
}

func writeProgressError(w http.ResponseWriter, r *http.Request, repo string, err error) {
	var failed *github.Error
	switch {
	case errors.Is(err, tracker.ErrNotOnGitHub):
		writeError(w, http.StatusConflict, "Look at the issues on "+placeOf(repo).name+": Ideamill shows the progress only for a repo on GitHub.")
	case errors.Is(err, tracker.ErrOtherRepo):
		writeError(w, http.StatusConflict, "Pick the repo again that this session was published to: its issues are in another one.")
	case errors.Is(err, tracker.ErrMoved):
		writeError(w, http.StatusConflict, "Load the page again: the repo or the issues of the session were changed meanwhile.")
	case errors.As(err, &failed) && failed.Status == http.StatusGone:
		writeError(w, http.StatusBadGateway, "Turn on the issues of "+repo+" in its settings on GitHub: they are turned off.")
	case errors.As(err, &failed):
		writeRepoError(w, r, repo, err) // the same sentences as for reading the repo
	default:
		writeSessionError(w, err)
	}
}
