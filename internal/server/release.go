package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/release", s.releaseTickets)
	})
}

// releaseTickets gives the chosen tickets to Proofmill. It is the second approval: publishing sets no label
// that starts a factory. Nothing goes to GitHub before the session was found to have exactly the
// published plan and the repo that the page showed, before its specification was found to be ready, and before every
// chosen ticket was.
func (s *Server) releaseTickets(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash string   `json:"plan_sha256"`
		Repo string   `json:"repo"`
		Keys []string `json:"keys"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Hash == "" {
		writeError(w, http.StatusBadRequest, "Send the plan_sha256 of the plan that you looked at.")
		return
	}
	if len(in.Keys) == 0 {
		writeError(w, http.StatusBadRequest, "Choose at least one ticket: keys is empty.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// The same lock as for publishing: a text must not change after its ticket was released.
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		writeReleaseError(w, in.Repo, tracker.ErrBusy)
		return
	}
	defer s.publishing.Delete(id)

	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	request := tracker.ReleaseRequest{Hash: in.Hash, Repo: in.Repo, Keys: in.Keys, Ready: readyTickets(sess), Check: s.checkReady}
	if err := tracker.CheckRelease(sess, request); err != nil {
		writeReleaseError(w, sess.Repo, err)
		return
	}
	client, err := s.openPublisher()
	if err != nil {
		log.Printf("release: %v", err) // names the variable, never the token
		writeError(w, http.StatusServiceUnavailable, placeOf(in.Repo).noClient())
		return
	}

	limit := releaseLimit(*sess.Plan)
	extendDeadlines(w, limit+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	// Release reads the session and checks the request again, so a change since then is refused too.
	result, err := tracker.Release(ctx, client, tracker.Session{Store: store, ID: id}, request)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writeReleaseError(w, in.Repo, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// readyTickets returns the keys of the tickets whose readiness has the result ready.
func readyTickets(v *session.Session) map[string]bool {
	found := map[string]bool{}
	if v.Plan == nil {
		return found
	}
	for _, t := range v.Plan.Tickets {
		found[t.Key] = scoreOf(v, t).Result == readiness.Ready
	}
	return found
}

// releaseLimit leaves time for every call that the tickets of the plan can need: a look at the
// issue, its two writes, and a label for each ticket that others wait for.
func releaseLimit(p plan.Plan) time.Duration {
	calls := 1
	for _, t := range p.Tickets {
		calls += 3 + len(t.After)
	}
	return publishBase + time.Duration(calls)*publishWrite
}

func writeReleaseError(w http.ResponseWriter, repo string, err error) {
	var refused *tracker.NotReleasable
	var notReady *notReadyError
	var failed *github.Error
	called := errors.As(err, &failed)
	status, sentence := http.StatusBadGateway, "Try again, or look at the output of Ideamill: it stopped before all tickets were released. No ticket is started twice."
	switch {
	case errors.As(err, &notReady):
		// The body of a refusal has only its sentence. The chat makes a shorter one of the numbers.
		w.Header().Set(lackingHeader, notReady.lacking.String())
		status, sentence = http.StatusConflict, "Correct the specification first, and approve and publish the plan again if it changes: no ticket was released, because the specification is not ready. "+textOf(notReady.reasons)
	case errors.As(err, &refused):
		status, sentence = http.StatusUnprocessableEntity, fmt.Sprintf("Choose only tickets that are ready: %q cannot be released, because %s.", refused.Key, refused.Reason)
	case errors.Is(err, tracker.ErrNotPublished), errors.Is(err, tracker.ErrNotApproved):
		status, sentence = http.StatusConflict, "Approve and publish the plan first: only tickets of a published plan can be built."
	case errors.Is(err, tracker.ErrNoProofmill):
		status, sentence = http.StatusConflict, "Hand over the tickets in another way: Proofmill works only with GitHub, and this session is on "+placeOf(repo).name+"."
	case errors.Is(err, tracker.ErrNotShown):
		status, sentence = http.StatusConflict, "Look at the plan and the repo again, then choose the tickets: they are not the ones that the page showed."
	case errors.Is(err, tracker.ErrBusy):
		status, sentence = http.StatusConflict, "Wait until it is finished: Ideamill is writing to GitHub for this session already."
	case errors.Is(err, context.DeadlineExceeded):
		status, sentence = http.StatusGatewayTimeout, "Press the button again: GitHub took too long. No ticket is started twice."
	case errors.Is(err, github.ErrLimit):
		status, sentence = http.StatusServiceUnavailable, "Press the button again later: GitHub allows no more calls now. No ticket is started twice."
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrBadID), errors.Is(err, tracker.ErrOtherRepo), errors.Is(err, github.ErrToken),
		called && (failed.Status == http.StatusForbidden || failed.Status == http.StatusNotFound || failed.Status == http.StatusGone):
		writePublishError(w, repo, err) // the same sentences as for publishing
		return
	}
	writeError(w, status, sentence)
}
