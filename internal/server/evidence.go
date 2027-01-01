package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/evidence"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// evidenceTimeout is for two questions to the model, each with one more try, and for the calls of GitHub.
const evidenceTimeout = 4*modelTimeout + 2*repoTimeout

var errCodePrivate = errors.New("nobody allowed the model to have the code of the private repo")

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/evidence", s.readCode)
	})
}

// readCode reads the code that the plan touches and answers with the session.
func (s *Server) readCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		// Repo is the one that the page showed. Without it the present one counts.
		Repo string `json:"repo"`
		// Allow is the tick for a private repo. Without it the stored one counts; false takes it back.
		Allow *bool `json:"allow"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	// A round and the plan change what the model gets here, so they never run side by side.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then read the code.")
		return
	}
	defer s.endRound(id)
	extendDeadlines(w, evidenceTimeout+10*time.Second)
	sess, err := s.evidenceStep(r.Context(), id, in.Repo, in.Allow)
	writeStep(w, sess, err)
}

// evidenceStep reads the code that the plan touches and stores what it proves. shown is the repo that the caller means, or
// "" for the present one. The code of a private repo is read only after a person allowed it for this repo: allow is their
// answer, or nil if the stored one counts. An error of GitHub or of the model changes nothing. The caller holds the lock of
// startRound.
func (s *Server) evidenceStep(caller context.Context, id, shown string, allow *bool) (*session.Session, error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	repo := sess.Repo
	switch {
	case shown != "" && shown != repo:
		return nil, evidenceError(caller, repo, errOtherRepo)
	case sess.Plan == nil:
		return nil, errNoPlan
	case issue.IsGitLab(repo):
		return nil, &stepError{status: http.StatusConflict, sentence: "Go on without the code: Ideamill reads it only from a repo on GitHub."}
	case issue.IsJira(repo):
		return nil, &stepError{status: http.StatusConflict, sentence: "Go on without the code: Ideamill reads it only from a repo on GitHub, and this session is in Jira."}
	case len(sess.Repos[repo].Names) == 0:
		return nil, evidenceError(caller, repo, evidence.ErrNoNames)
	}
	if s.provider == nil {
		return nil, errNoProvider
	}
	reader, err := s.openGitHub()
	if err != nil {
		log.Printf("read the code: %v", err) // names the variable, never the token
		return nil, noToken(err)
	}

	ctx, cancel := s.stepContext(caller, evidenceTimeout)
	defer cancel()

	public, err := reader.IsPublic(ctx, repo)
	if err != nil {
		return nil, evidenceError(caller, repo, err)
	}
	allowed := sess.Code[repo].Allowed
	if allow != nil && (!public || !*allow) { // a public repo needs no yes, so none is stored
		allowed = *allow
	}
	if !public && !allowed {
		return nil, refuseCode(caller, store, id, repo)
	}
	code, err := evidence.Collect(ctx, s.provider, reader, sess, allowed)
	if errors.Is(err, github.ErrPrivateCode) { // it became private while the model worked
		return nil, refuseCode(caller, store, id, repo)
	}
	if err != nil {
		return nil, evidenceError(caller, repo, err)
	}
	// The checks of the assumptions rest on files too, and those can have changed.
	hashes, err := evidence.ProofHashes(ctx, reader, sess, allowed)
	if errors.Is(err, github.ErrPrivateCode) {
		return nil, refuseCode(caller, store, id, repo)
	}
	if err != nil {
		return nil, evidenceError(caller, repo, err)
	}
	before := planHash(sess)
	sess, err = storeStep(caller, store, id, func(v *session.Session) error {
		if v.Repo != repo {
			return errOtherRepo
		}
		if planHash(v) != before {
			return errPlanChanged
		}
		v.Code[repo] = code
		v.DropChanged(repo, hashes)
		withdraw(v)
		return nil
	})
	if errors.Is(err, errOtherRepo) {
		return nil, evidenceError(caller, repo, err)
	}
	return sess, err
}

// refuseCode stores that the repo is private and that nobody allowed it, so that the page can ask. What was read
// before stays. It always returns an error.
func refuseCode(caller context.Context, store *session.Store, id, repo string) error {
	_, err := storeStep(caller, store, id, func(v *session.Session) error {
		code, ok := v.Code[repo]
		if !ok {
			code.Files, code.LeftOut, code.Evidence = []session.CodeFile{}, []session.CodeFile{}, []session.Evidence{}
		}
		code.Private, code.Allowed = true, false
		v.Code[repo] = code
		return nil
	})
	if err != nil {
		return err
	}
	return evidenceError(caller, repo, errCodePrivate)
}

// evidenceError says what to do after an error of reading the code or of checking the assumptions.
func evidenceError(caller context.Context, repo string, err error) error {
	var failed *github.Error
	switch {
	case errors.Is(err, errCodePrivate):
		return &stepError{http.StatusForbidden, "Allow the model to have the code of " + repo + " first: the repo is private, so no code was read.", err}
	case errors.Is(err, errOtherRepo):
		return &stepError{http.StatusConflict, "Load the page again: the repo of the session was changed meanwhile.", err}
	case errors.Is(err, evidence.ErrNoNames):
		return &stepError{http.StatusConflict, "Read the repo first: Ideamill knows no names of files of it.", err}
	case errors.As(err, &failed):
		return repoError(caller, repo, err) // the same sentences as for reading the repo
	case errors.Is(err, context.DeadlineExceeded):
		log.Printf("read the code of %s: %v", repo, err)
		return &stepError{http.StatusGatewayTimeout, "Try again, or use a faster model: reading the code took too long.", err}
	}
	if caller.Err() == nil {
		log.Printf("read the code of %s: %v", repo, err)
	}
	return &stepError{http.StatusBadGateway, "Try again, or look at the output of Ideamill: the code could not be read, or the model gave no usable answer.", err}
}
