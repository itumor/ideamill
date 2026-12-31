package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// specificationWrites is how often GitHub is written to at most: tree, commit, branch and pull request.
const specificationWrites = 4

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/specification", s.bringSpecification)
	})
}

// bringSpecification opens or updates the pull request with the OpenSpec files. Nothing goes to GitHub
// before the session was found to have exactly the published plan and the repo that the page showed.
func (s *Server) bringSpecification(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash string `json:"plan_sha256"`
		Repo string `json:"repo"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Hash == "" {
		writeError(w, http.StatusBadRequest, "Send the plan_sha256 of the plan that you looked at.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// The same lock as for publishing and releasing: one of them writes to GitHub at a time.
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		writeSpecificationError(w, in.Repo, tracker.ErrBusy)
		return
	}
	defer s.publishing.Delete(id)

	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if err := tracker.CheckSpecification(sess, in.Hash, in.Repo); err != nil {
		writeSpecificationError(w, in.Repo, err)
		return
	}
	files, err := openSpecFiles(sess)
	if errors.Is(err, openspec.ErrNoRequirement) {
		writeError(w, http.StatusUnprocessableEntity, `Word at least one acceptance criterion as "When X, Y", then approve and publish the plan again: OpenSpec needs a condition and a result.`)
		return
	}
	if sentence := specSentence(err, "approve and publish the plan again"); sentence != "" {
		writeError(w, http.StatusUnprocessableEntity, sentence)
		return
	}
	if err != nil {
		log.Printf("session %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the OpenSpec files could not be made.")
		return
	}
	request := tracker.SpecificationRequest{Hash: in.Hash, Repo: in.Repo}
	for _, f := range files {
		request.Files = append(request.Files, github.NewFile{Path: f.Name, Text: f.Text})
	}
	client, err := s.openPublisher()
	if err != nil {
		log.Printf("specification: %v", err) // names the variable, never the token
		sentence := "Set " + github.TokenVariable + " to a token that may write to the repo and start Ideamill again: the variable is missing."
		if strings.TrimSpace(os.Getenv(github.TokenVariable)) != "" {
			sentence = "Check " + github.TokenVariable + " and start Ideamill again: it does not hold a usable token."
		}
		writeError(w, http.StatusServiceUnavailable, sentence)
		return
	}

	limit := publishBase + specificationWrites*publishWrite
	extendDeadlines(w, limit+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	// Specify reads the session and checks it again, so a change since then is refused too.
	result, err := tracker.Specify(ctx, client, tracker.Session{Store: store, ID: id}, request)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writeSpecificationError(w, in.Repo, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeSpecificationError(w http.ResponseWriter, repo string, err error) {
	var failed *github.Error
	called := errors.As(err, &failed)
	status, sentence := http.StatusBadGateway, "Press the button again, or look at the output of Ideamill: it stopped before the pull request was ready. No second one is opened."
	switch {
	case errors.Is(err, tracker.ErrNotPublished), errors.Is(err, tracker.ErrNotApproved):
		status, sentence = http.StatusConflict, "Approve and publish the plan first: only the specification of a published plan goes into the repo."
	case errors.Is(err, tracker.ErrNotShown):
		status, sentence = http.StatusConflict, "Look at the plan and the repo again, then press the button: they are not the ones that the page showed."
	case errors.Is(err, tracker.ErrBusy):
		status, sentence = http.StatusConflict, "Wait until it is finished: Ideamill is writing to GitHub for this session already."
	case errors.Is(err, tracker.ErrForeignBranch):
		status, sentence = http.StatusConflict, "Merge or close the pull request and delete its branch on GitHub, then press the button again: the branch has a commit that is not from Ideamill, and it is not overwritten."
	case errors.Is(err, tracker.ErrDefaultBranch):
		status, sentence = http.StatusConflict, "Choose another default branch for "+repo+" on GitHub: Ideamill never writes to the default branch, and this one has the name that it needs."
	case errors.Is(err, tracker.ErrNothingNew):
		status, sentence = http.StatusConflict, "There is nothing to do: the default branch of "+repo+" has exactly these files already."
	case errors.Is(err, github.ErrEmptyRepo):
		status, sentence = http.StatusConflict, "Make a first commit in "+repo+", such as a README, then press the button again: the repo is empty."
	case errors.Is(err, context.DeadlineExceeded):
		status, sentence = http.StatusGatewayTimeout, "Press the button again: GitHub took too long. No second pull request is opened."
	case errors.Is(err, github.ErrLimit):
		status, sentence = http.StatusServiceUnavailable, "Press the button again later: GitHub allows no more calls now. No second pull request is opened."
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrBadID), errors.Is(err, tracker.ErrOtherRepo),
		errors.Is(err, github.ErrNoRepo), errors.Is(err, github.ErrToken):
		writePublishError(w, repo, err) // the same sentences as for publishing
		return
	case called && (failed.Status == http.StatusForbidden || failed.Status == http.StatusNotFound):
		sentence = "Give the token in " + github.TokenVariable + " the right to write contents and pull requests in " + repo + ": GitHub refused it."
	}
	writeError(w, status, sentence)
}
