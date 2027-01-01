package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	// newRepoWrites is how often GitHub is written to at most: repo, tree, commit and branch.
	newRepoWrites = 4

	maxOwner    = 39  // characters that GitHub accepts
	maxRepoName = 100 // the same for the name of a repo
)

// licenses are the keys that GitHub knows and the page offers. Empty is no licence.
var licenses = []string{"", "apache-2.0", "mit", "bsd-2-clause", "bsd-3-clause", "mpl-2.0", "lgpl-3.0", "gpl-3.0", "agpl-3.0", "unlicense"}

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions/{id}/newrepo", s.proposeOwner)
		s.handle("POST /api/sessions/{id}/newrepo", s.createRepo)
	})
}

// proposeOwner says to whom a new repo would belong if the person names nobody else: the owner of the token. It only
// reads, with the client that cannot write.
func (s *Server) proposeOwner(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if _, err := store.Get(r.PathValue("id")); err != nil {
		writeSessionError(w, err)
		return
	}
	if s.cfg.GitHubURL == "" && strings.TrimSpace(os.Getenv(github.TokenVariable)) == "" { // a stand-in needs no token
		writeError(w, http.StatusServiceUnavailable, noRepoToken())
		return
	}
	reader, err := s.openGitHub()
	if err != nil {
		log.Printf("owner of a new repo: %v", err) // names the variable, never the token
		writeError(w, http.StatusServiceUnavailable, noRepoToken())
		return
	}
	ctx, cancel := s.stepContext(r.Context(), targetTimeout)
	defer cancel()
	viewer, err := reader.Viewer(ctx)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("owner of a new repo: %v", err)
		}
		status, sentence := http.StatusBadGateway, "Write the owner yourself: GitHub did not say to whom the token belongs."
		if errors.Is(err, github.ErrToken) {
			sentence = "Check " + github.TokenVariable + " and start Ideamill again: GitHub does not accept the token."
		}
		writeError(w, status, sentence)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Owner string `json:"owner"`
	}{viewer.Login})
}

// noRepoToken is the sentence when no client can be made for a new repo.
func noRepoToken() string {
	if strings.TrimSpace(os.Getenv(github.TokenVariable)) != "" {
		return "Check " + github.TokenVariable + " and start Ideamill again: it does not hold a usable token."
	}
	return "Set " + github.TokenVariable + " to a token that may create repos and start Ideamill again: the variable is missing."
}

// createRepo creates a repo for the approved plan and makes it the repo of the session. After a break the same call
// goes on. Nothing goes to GitHub before the person confirmed the name and who can read the repo.
func (s *Server) createRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash      string `json:"plan_sha256"`
		Owner     string `json:"owner"`
		Name      string `json:"name"`
		Private   *bool  `json:"private"`
		License   string `json:"license"`
		Confirmed bool   `json:"confirmed"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Hash == "" {
		writeError(w, http.StatusBadRequest, "Send the plan_sha256 of the plan that you looked at.")
		return
	}
	if problem := checkNewRepoName(in.Owner, in.Name); problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	if !slices.Contains(licenses, in.License) {
		writeError(w, http.StatusBadRequest, "Choose one of the licences of the page, or none.")
		return
	}
	if !in.Confirmed {
		writeError(w, http.StatusBadRequest, "Confirm the name and who can read the repo first: nothing is created before that.")
		return
	}
	request := tracker.NewRepoRequest{
		Hash: in.Hash, Repo: in.Owner + "/" + in.Name, License: in.License,
		Private: in.Private == nil || *in.Private, // a forgotten field must not publish anything
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// The same lock as for publishing: one of them writes to GitHub at a time.
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		writeNewRepoError(w, request, tracker.ErrBusy)
		return
	}
	defer s.publishing.Delete(id)

	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if err := tracker.CheckNewRepo(sess, request); err != nil {
		writeNewRepoError(w, request, err)
		return
	}
	files, err := s.exportFiles(sess)
	if errors.Is(err, openspec.ErrNoRequirement) {
		writeError(w, http.StatusUnprocessableEntity, `Word at least one acceptance criterion as "When X, Y", then approve the plan again: the repo gets OpenSpec files, and they need a condition and a result. Nothing was created.`)
		return
	}
	if sentence := specSentence(err, "approve the plan again"); sentence != "" {
		writeError(w, http.StatusUnprocessableEntity, sentence+" Nothing was created.")
		return
	}
	if err != nil {
		log.Printf("session %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the OpenSpec files could not be made.")
		return
	}
	for _, f := range files {
		request.Files = append(request.Files, github.NewFile{Path: f.Name, Text: f.Text})
	}
	client, err := s.openPublisher()
	if err != nil {
		log.Printf("new repo: %v", err) // names the variable, never the token
		writeError(w, http.StatusServiceUnavailable, noRepoToken())
		return
	}

	limit := publishBase + newRepoWrites*publishWrite
	extendDeadlines(w, limit+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	// CreateRepo reads the session and checks it again, so a change since then is refused too.
	result, err := tracker.CreateRepo(ctx, client, tracker.Session{Store: store, ID: id}, request)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writeNewRepoError(w, request, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// checkNewRepoName returns the sentence for a name that GitHub would refuse or change, or "".
func checkNewRepoName(owner, name string) string {
	repo := owner + "/" + name
	if owner == "" || name == "" || strings.Count(repo, "/") != 1 || checkSession(nil, nil, &repo) != "" {
		return "Write the owner and the name of the new repo with letters, digits and hyphens; the name can also have dots and underscores."
	}
	if len(owner) > maxOwner || len(name) > maxRepoName {
		return "Use a shorter name: GitHub allows 39 characters for the owner and 100 for the repo."
	}
	if strings.HasSuffix(strings.ToLower(name), ".git") {
		return "Leave out .git at the end of the name: GitHub does not allow it."
	}
	return ""
}

func writeNewRepoError(w http.ResponseWriter, r tracker.NewRepoRequest, err error) {
	var failed *github.Error
	called := errors.As(err, &failed)
	status, sentence := http.StatusBadGateway, "Try again, or look at the output of Ideamill: it stopped before "+r.Repo+" was ready. No second repo is created."
	switch {
	case errors.Is(err, tracker.ErrNotApproved):
		status, sentence = http.StatusConflict, "Approve the plan first: no repo is created without an approval of exactly this plan."
	case errors.Is(err, tracker.ErrNotShown):
		status, sentence = http.StatusConflict, "Look at the plan again, then create the repo: it was changed meanwhile."
	case errors.Is(err, tracker.ErrHasRepo):
		status, sentence = http.StatusConflict, "Publish to the repo of the session, or empty the field under “Repo” first: the session has a repo already."
	case errors.Is(err, tracker.ErrBusy):
		status, sentence = http.StatusConflict, "Wait until it is finished: Ideamill is writing to GitHub for this session already."
	case errors.Is(err, tracker.ErrStarted):
		status, sentence = http.StatusConflict, "Load the page again and press “Go on”: another new repo of this session is not finished yet."
	case errors.Is(err, tracker.ErrNameTaken):
		status, sentence = http.StatusConflict, "Choose another name: "+r.Repo+" exists already on GitHub. Nothing was created, and that repo was not changed."
	case errors.Is(err, tracker.ErrRepoGone):
		status, sentence = http.StatusConflict, "Look on GitHub, then create the repo again: GitHub does not show "+r.Repo+" any more."
	case errors.Is(err, tracker.ErrPublic):
		status, sentence = http.StatusConflict, "Make "+r.Repo+" private in its settings on GitHub, then press “Go on”: everybody can read it, so no text was written."
	case errors.Is(err, tracker.ErrForeignCommit):
		status, sentence = http.StatusConflict, "Write "+r.Repo+" into the field under “Repo” and read it to publish there: it has a commit that is not from Ideamill, so its files are not touched."
	case errors.Is(err, github.ErrEmptyRepo):
		status, sentence = http.StatusConflict, "Press “Go on” in a few seconds: the repo is there, but GitHub has not finished its first commit."
	case errors.Is(err, context.DeadlineExceeded):
		status, sentence = http.StatusGatewayTimeout, "Try again: GitHub took too long. No second repo is created."
	case errors.Is(err, github.ErrLimit):
		status, sentence = http.StatusServiceUnavailable, "Try again later: GitHub allows no more calls now. No second repo is created."
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrBadID), errors.Is(err, tracker.ErrOtherRepo), errors.Is(err, github.ErrToken):
		writePublishError(w, r.Repo, err) // the same sentences as for publishing
		return
	case called && (failed.Status == http.StatusForbidden || failed.Status == http.StatusNotFound):
		owner, _, _ := strings.Cut(r.Repo, "/")
		sentence = "Check the owner, and give the token in " + github.TokenVariable + " the right to create repos for " + owner + " and to write their contents: GitHub refused it."
	case called && failed.Status == http.StatusUnprocessableEntity:
		sentence = "Check the name, who may read the repo and the rules of its owner on GitHub, then try again: GitHub refused it."
	}
	writeError(w, status, sentence)
}
