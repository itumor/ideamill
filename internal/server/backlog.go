package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/session"
)

const (
	acceptedMode = "assisted" // of a session that begins with a proposal

	// lookRound takes the place of a session id in startRound. No id looks like it.
	lookRound = "backlog"
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/backlog", s.listBacklog)
		s.handle("POST /api/backlog", s.lookForProposals)
		s.handle("POST /api/backlog/{id}/accept", s.acceptProposal)
		s.handle("POST /api/backlog/{id}/reject", s.rejectProposal)
		s.handle("POST /api/backlog/{id}/later", s.decideProposal((*improve.Backlog).PutOff))
		s.handle("POST /api/backlog/{id}/back", s.decideProposal((*improve.Backlog).TakeBack))
	})
}

// backlogAnswer is the whole backlog, the oldest proposal first and those of one look in the order of the model.
type backlogAnswer struct {
	Proposals []backlogEntry `json:"proposals"`
}

// backlogEntry is a proposal with what the page needs of its session.
type backlogEntry struct {
	improve.Proposal
	Sources      []session.StartSource `json:"sources"` // with their texts, in place of those of the proposal
	Repo         string                `json:"repo"`    // of the session now
	SessionTitle string                `json:"session_title"`
}

func newBacklogEntry(p improve.Proposal, sess *session.Session) backlogEntry {
	entry := backlogEntry{Proposal: p, Sources: improve.Texts(sess, p.Sources)}
	if sess != nil {
		entry.Repo, entry.SessionTitle = sess.Repo, sess.Title
	}
	return entry
}

// backlog returns the only Backlog of this server and opens it at the first use, as sessions does with the Store.
func (s *Server) backlog() (*improve.Backlog, error) {
	s.proposalsMu.Lock()
	defer s.proposalsMu.Unlock()
	if s.proposals == nil {
		b, err := improve.Open(s.cfg.Data)
		if err != nil {
			return nil, err
		}
		s.proposals = b
	}
	return s.proposals, nil
}

// backlogParts returns the Store and the Backlog. If it returns false, the error is answered.
func (s *Server) backlogParts(w http.ResponseWriter) (*session.Store, *improve.Backlog, bool) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return nil, nil, false
	}
	b, err := s.backlog()
	if err != nil {
		writeBacklogError(w, err)
		return nil, nil, false
	}
	return store, b, true
}

func (s *Server) listBacklog(w http.ResponseWriter, r *http.Request) {
	store, b, ok := s.backlogParts(w)
	if !ok {
		return
	}
	if sessions, ok := allSessions(w, store); ok {
		writeBacklog(w, b, sessions)
	}
}

// allSessions returns the sessions that can be read. If it returns false, the error is answered.
func allSessions(w http.ResponseWriter, store *session.Store) ([]*session.Session, bool) {
	sessions, err := store.List()
	if sessions == nil && err != nil {
		writeSessionError(w, err)
		return nil, false
	}
	if err != nil {
		// One broken file must not hide the good sessions.
		log.Printf("backlog: %v", err)
	}
	return sessions, true
}

func writeBacklog(w http.ResponseWriter, b *improve.Backlog, sessions []*session.Session) {
	proposals, err := b.List()
	if err != nil {
		writeBacklogError(w, err)
		return
	}
	byID := make(map[string]*session.Session, len(sessions))
	for _, sess := range sessions {
		byID[sess.ID] = sess
	}
	out := backlogAnswer{Proposals: make([]backlogEntry, 0, len(proposals))}
	for _, p := range proposals {
		out.Proposals = append(out.Proposals, newBacklogEntry(p, byID[p.Session]))
	}
	writeJSON(w, http.StatusOK, out)
}

// lookForProposals asks the model for the next steps of the published sessions and answers with the whole backlog.
// Without news since the last look no model is asked.
func (s *Server) lookForProposals(w http.ResponseWriter, r *http.Request) {
	if !readJSON(w, r, &struct{}{}) {
		return
	}
	store, b, ok := s.backlogParts(w)
	if !ok {
		return
	}
	if !s.startRound(lookRound) {
		writeError(w, http.StatusConflict, "Wait until Ideamill has finished looking for proposals, then load the page again.")
		return
	}
	defer s.endRound(lookRound)
	if s.provider == nil {
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model.")
		return
	}
	sessions, ok := allSessions(w, store)
	if !ok {
		return
	}
	// A broken file is no fault of the model, so it is not told as one.
	if _, err := b.List(); err != nil {
		writeBacklogError(w, err)
		return
	}

	extendDeadlines(w, roundTimeout)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	if _, err := improve.Propose(ctx, s.provider, b, sessions); err != nil {
		if ctx.Err() == nil {
			log.Printf("backlog: %v", err)
		}
		writeError(w, http.StatusBadGateway, "Try again, or look at the output of Ideamill: no proposals could be made.")
		return
	}
	writeBacklog(w, b, sessions)
}

// acceptProposal opens the session of a proposal. A second call finds the same one, also if the program ended before
// the backlog knew of it. It asks no model and no tracker: the new session has the usual way before it.
func (s *Server) acceptProposal(w http.ResponseWriter, r *http.Request) {
	if !readJSON(w, r, &struct{}{}) {
		return
	}
	store, b, ok := s.backlogParts(w)
	if !ok {
		return
	}
	p, err := b.Accept(r.PathValue("id"), func(p improve.Proposal) (string, error) { return openProposal(store, p) })
	if err != nil {
		writeBacklogError(w, err)
		return
	}
	writeEntry(w, store, p)
}

// openProposal returns the id of the session that began with the proposal and creates it if there is none.
func openProposal(store *session.Store, p improve.Proposal) (string, error) {
	if p.Started != "" {
		switch _, err := store.Get(p.Started); {
		case err == nil:
			return p.Started, nil
		case !errors.Is(err, session.ErrNotFound):
			return "", err
		}
	}
	found, err := store.FindStart(p.ID)
	if found != nil {
		return found.ID, nil
	}
	if !errors.Is(err, session.ErrNotFound) {
		return "", err
	}
	old, err := store.Get(p.Session)
	if err != nil {
		return "", fmt.Errorf("read the session of the proposal: %w", err)
	}
	made, err := store.CreateFrom(p.Title, acceptedMode, old.Repo, p.ID, improve.StartOf(old, p))
	if err != nil {
		return "", err
	}
	return made.ID, nil
}

func (s *Server) rejectProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.decided(w, r, func(b *improve.Backlog, id string) (improve.Proposal, error) { return b.Reject(id, in.Reason) })
}

// decideProposal is the route of a decision that needs nothing but the id.
func (s *Server) decideProposal(decide func(*improve.Backlog, string) (improve.Proposal, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if readJSON(w, r, &struct{}{}) {
			s.decided(w, r, decide)
		}
	}
}

func (s *Server) decided(w http.ResponseWriter, r *http.Request, decide func(*improve.Backlog, string) (improve.Proposal, error)) {
	store, b, ok := s.backlogParts(w)
	if !ok {
		return
	}
	p, err := decide(b, r.PathValue("id"))
	if err != nil {
		writeBacklogError(w, err)
		return
	}
	writeEntry(w, store, p)
}

// writeEntry answers with a proposal that was just decided. The decision is stored, so a session that cannot be read
// is no error any more.
func writeEntry(w http.ResponseWriter, store *session.Store, p improve.Proposal) {
	sess, err := store.Get(p.Session)
	if err != nil {
		log.Printf("backlog: %v", err)
		sess = nil
	}
	writeJSON(w, http.StatusOK, newBacklogEntry(p, sess))
}

func writeBacklogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, improve.ErrNotFound), errors.Is(err, improve.ErrBadID):
		writeError(w, http.StatusNotFound, "Load the page again: the backlog has no such proposal.")
	case errors.Is(err, improve.ErrNoReason):
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Say why you reject the proposal, in at most %d characters.", improve.MaxReason))
	case errors.Is(err, improve.ErrRejected):
		writeError(w, http.StatusConflict, "Take the proposal back first: it is rejected.")
	case errors.Is(err, improve.ErrAccepted):
		writeError(w, http.StatusConflict, "Open the session of the proposal and archive it if you do not want it: the proposal is accepted already.")
	case errors.Is(err, session.ErrNotFound):
		writeError(w, http.StatusConflict, "Reject the proposal: the session that it belongs to does not exist any more.")
	default:
		log.Printf("backlog: %v", err)
		writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the backlog or a session could not be used.")
	}
}
