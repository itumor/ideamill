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

// readCode reads the code that the plan touches and stores what it proves. The code of a private repo is
// read only after a person allowed it for this repo. An error of GitHub or of the model changes nothing.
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
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// A round and the plan change what the model gets here, so they never run side by side.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then read the code.")
		return
	}
	defer s.endRound(id)
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	repo := sess.Repo
	switch {
	case in.Repo != "" && in.Repo != repo:
		writeEvidenceError(w, r, repo, errOtherRepo)
		return
	case sess.Plan == nil:
		writeEvidenceError(w, r, repo, errNoPlan)
		return
	case issue.IsGitLab(repo):
		writeError(w, http.StatusConflict, "Go on without the code: Ideamill reads it only from a repo on GitHub.")
		return
	case issue.IsJira(repo):
		writeError(w, http.StatusConflict, "Go on without the code: Ideamill reads it only from a repo on GitHub, and this session is in Jira.")
		return
	case len(sess.Repos[repo].Names) == 0:
		writeEvidenceError(w, r, repo, evidence.ErrNoNames)
		return
	}
	if s.provider == nil {
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model.")
		return
	}
	reader, err := s.openGitHub()
	if err != nil {
		log.Printf("read the code: %v", err) // names the variable, never the token
		writeError(w, http.StatusServiceUnavailable, "Check "+github.TokenVariable+" and start Ideamill again: it does not hold a usable token.")
		return
	}

	extendDeadlines(w, evidenceTimeout+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), evidenceTimeout)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()

	public, err := reader.IsPublic(ctx, repo)
	if err != nil {
		writeEvidenceError(w, r, repo, err)
		return
	}
	allowed := sess.Code[repo].Allowed
	if in.Allow != nil && (!public || !*in.Allow) { // a public repo needs no yes, so none is stored
		allowed = *in.Allow
	}
	if !public && !allowed {
		s.refuseCode(w, r, store, id, repo)
		return
	}
	code, err := evidence.Collect(ctx, s.provider, reader, sess, allowed)
	if errors.Is(err, github.ErrPrivateCode) { // it became private while the model worked
		s.refuseCode(w, r, store, id, repo)
		return
	}
	if err != nil {
		writeEvidenceError(w, r, repo, err)
		return
	}
	// The checks of the assumptions rest on files too, and those can have changed.
	hashes, err := evidence.ProofHashes(ctx, reader, sess, allowed)
	if errors.Is(err, github.ErrPrivateCode) {
		s.refuseCode(w, r, store, id, repo)
		return
	}
	if err != nil {
		writeEvidenceError(w, r, repo, err)
		return
	}
	before := planHash(sess)
	sess, err = store.Update(id, func(v *session.Session) error {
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
		writeEvidenceError(w, r, repo, err)
		return
	}
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// refuseCode stores that the repo is private and that nobody allowed it, so that the page can ask. What was read
// before stays.
func (s *Server) refuseCode(w http.ResponseWriter, r *http.Request, store *session.Store, id, repo string) {
	_, err := store.Update(id, func(v *session.Session) error {
		code, ok := v.Code[repo]
		if !ok {
			code.Files, code.LeftOut, code.Evidence = []session.CodeFile{}, []session.CodeFile{}, []session.Evidence{}
		}
		code.Private, code.Allowed = true, false
		v.Code[repo] = code
		return nil
	})
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeEvidenceError(w, r, repo, errCodePrivate)
}

func writeEvidenceError(w http.ResponseWriter, r *http.Request, repo string, err error) {
	var failed *github.Error
	switch {
	case errors.Is(err, errCodePrivate):
		writeError(w, http.StatusForbidden, "Allow the model to have the code of "+repo+" first: the repo is private, so no code was read.")
	case errors.Is(err, errOtherRepo):
		writeError(w, http.StatusConflict, "Load the page again: the repo of the session was changed meanwhile.")
	case errors.Is(err, evidence.ErrNoNames):
		writeError(w, http.StatusConflict, "Read the repo first: Ideamill knows no names of files of it.")
	case errors.Is(err, errNoPlan):
		writePlanError(w, err)
	case errors.As(err, &failed):
		writeRepoError(w, r, repo, err) // the same sentences as for reading the repo
	case errors.Is(err, context.DeadlineExceeded):
		log.Printf("read the code of %s: %v", repo, err)
		writeError(w, http.StatusGatewayTimeout, "Try again, or use a faster model: reading the code took too long.")
	default:
		if r.Context().Err() == nil {
			log.Printf("read the code of %s: %v", repo, err)
		}
		writeError(w, http.StatusBadGateway, "Try again, or look at the output of Ideamill: the code could not be read, or the model gave no usable answer.")
	}
}
