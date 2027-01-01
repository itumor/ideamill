package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/watch"
)

// filledByIdeamill stands among the assumptions of a brief that no person has seen.
const filledByIdeamill = "Ideamill filled this brief from a proposal by itself. Nobody has confirmed it."

func init() {
	register(func(s *Server) {
		s.handle("GET /api/watch", s.getWatch)
		s.handle("PUT /api/watch", s.saveWatch)
		s.handle("POST /api/watch/stop", s.stopWatch)
	})
}

// watcher returns the only Watch of this server and opens it at the first use, as sessions does with the Store.
func (s *Server) watcher() (*watch.Watch, error) {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.looks == nil {
		w, err := watch.Open(s.cfg.Data, watch.Parts{
			Sessions: s.readableSessions,
			Backlog:  s.backlog,
			Provider: func() llm.Provider { return s.provider },
			Lock: func() (func(), bool) {
				return func() { s.endRound(lookRound) }, s.startRound(lookRound)
			},
			Publish: s.publishRepair,
			Now:     time.Now,
		})
		if err != nil {
			return nil, err
		}
		s.looks = w
	}
	return s.looks, nil
}

// startWatch lets the looks run until ctx ends or the returned function is called, which waits for the last one.
func (s *Server) startWatch(ctx context.Context) (stop func()) {
	w, err := s.watcher()
	if err != nil {
		// The rest of the program works without it, and the page tells it too.
		log.Printf("no looks by itself: %v", err)
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(shutdownTimeout):
		}
	}
}

// readableSessions returns the sessions that can be read. One broken file must not stop the looks at the others.
func (s *Server) readableSessions() ([]*session.Session, error) {
	store, err := s.sessions()
	if err != nil {
		return nil, err
	}
	sessions, err := store.List()
	if sessions == nil && err != nil {
		return nil, err
	}
	if err != nil {
		log.Printf("looks by itself: %v", err)
	}
	return sessions, nil
}

// watchedRepos returns the repos that have something to look at.
func (s *Server) watchedRepos() ([]string, error) {
	sessions, err := s.readableSessions()
	if err != nil {
		return nil, err
	}
	repos := []string{}
	for _, sess := range sessions {
		if sess.Repo != "" && sess.Stage == session.StagePublished && !sess.Archived {
			repos = append(repos, sess.Repo)
		}
	}
	return repos, nil
}

// watchState returns the Watch and what the page shows of it. If it returns false, the error is answered.
func (s *Server) watchState(w http.ResponseWriter) (*watch.Watch, watch.State, bool) {
	looks, err := s.watcher()
	if err != nil {
		writeWatchError(w, err)
		return nil, watch.State{}, false
	}
	repos, err := s.watchedRepos()
	if err != nil {
		writeWatchError(w, err)
		return nil, watch.State{}, false
	}
	return looks, looks.State(repos), true
}

func (s *Server) getWatch(w http.ResponseWriter, r *http.Request) {
	if _, state, ok := s.watchState(w); ok {
		writeJSON(w, http.StatusOK, state)
	}
}

// saveWatch stores the settings of one repo that the page shows. A switch that is left out is off.
func (s *Server) saveWatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo string `json:"repo"`
		watch.Settings
	}
	if !readJSON(w, r, &in) {
		return
	}
	looks, state, ok := s.watchState(w)
	if !ok {
		return
	}
	if !slices.ContainsFunc(state.Repos, func(r watch.RepoState) bool { return r.Repo.Repo == in.Repo }) {
		writeError(w, http.StatusNotFound, "Publish a plan in this repo first: only a repo with published tickets can be looked at.")
		return
	}
	if err := looks.Save(in.Repo, in.Settings); err != nil {
		writeWatchError(w, err)
		return
	}
	s.getWatch(w, r)
}

// stopWatch ends what runs and turns everything off.
func (s *Server) stopWatch(w http.ResponseWriter, r *http.Request) {
	if !readJSON(w, r, &struct{}{}) {
		return
	}
	looks, err := s.watcher()
	if err != nil {
		writeWatchError(w, err)
		return
	}
	if err := looks.Stop(); err != nil {
		log.Printf("looks by itself: %v", err)
		writeError(w, http.StatusInternalServerError, "Press the button again before you end Ideamill: everything is stopped now, but that could not be stored.")
		return
	}
	s.getWatch(w, r)
}

func writeWatchError(w http.ResponseWriter, err error) {
	if errors.Is(err, watch.ErrSettings) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Choose day or week, 1 to %d calls and 1 to %d open proposals.", watch.MaxCalls, watch.MaxOpen))
		return
	}
	log.Printf("looks by itself: %v", err)
	writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the settings of the looks or a session could not be used.")
}

var errTouched = errors.New("a person works with the session already")

// publishRepair makes a plan for a repair and publishes it, if every ticket is ready and of low risk. The switch of the
// repo is the approval, so everything else stays a proposal that nobody decided: the plan is made before a session is
// opened. It never releases a ticket. allowed is asked again right before anything is written to the tracker.
func (s *Server) publishRepair(ctx context.Context, provider llm.Provider, p improve.Proposal, allowed func() error) (string, error) {
	if p.Kind != improve.KindRepair {
		return "", &watch.NotFit{Why: "It is no repair."}
	}
	store, err := s.sessions()
	if err != nil {
		return "", err
	}
	backlog, err := s.backlog()
	if err != nil {
		return "", err
	}
	old, err := store.Get(p.Session)
	if err != nil {
		return "", err
	}
	repo := old.Repo
	if problem := s.otherServer(repo); problem != "" {
		return "", &watch.NotFit{Why: problem}
	}
	client, err := s.openTracker(repo)
	if err != nil {
		log.Printf("publish by itself: %v", err) // names the variable, never the token
		return "", &watch.NotFit{Why: placeOf(repo).noClient()}
	}

	lessons, ids, err := s.activeLessons()
	if err != nil {
		return "", err
	}

	planning, cancel := context.WithTimeout(ctx, planTimeout)
	defer cancel()
	draft := &session.Session{Repo: repo, Brief: briefOf(old, p), Repos: map[string]session.RepoContent{}}
	if content, ok := old.Repos[repo]; ok {
		draft.Repos[repo] = content
	}
	result, err := makeplan.PlanWith(planning, provider, draft, lessons)
	if err != nil {
		return "", err
	}
	setPlan(draft, result.Plan)
	if len(result.Problems) > 0 {
		return "", &watch.NotFit{Why: "Its plan has errors."}
	}
	if why := unfit(draft); why != "" {
		return "", &watch.NotFit{Why: why}
	}
	if err := allowed(); err != nil {
		return "", err
	}

	// Only what nobody decided meanwhile. From here on the proposal has a session, also if something fails.
	accepted, err := backlog.Accept(p.ID, func(now improve.Proposal) (string, error) {
		if now.State != improve.StateProposed {
			return "", &watch.NotFit{Why: "A person decided about it meanwhile."}
		}
		return openProposal(store, now)
	})
	if err != nil {
		return "", err
	}
	id, hash := accepted.Started, planHash(draft)
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		return id, errTouched
	}
	defer s.publishing.Delete(id)
	_, err = store.Update(id, func(v *session.Session) error {
		if v.Stage != session.StageInterview || v.Plan != nil || len(v.Messages) > 0 || v.Repo != repo {
			return errTouched
		}
		v.Brief, v.Repos, v.Lessons = draft.Brief, draft.Repos, ids
		setPlan(v, *draft.Plan)
		if err := allowed(); err != nil {
			return err
		}
		v.Approvals = map[string]time.Time{hash: time.Now().UTC().Round(0)}
		v.Stage = session.StageApproved
		return nil
	})
	if err != nil {
		return id, err
	}

	writing, cancel := context.WithTimeout(ctx, publishLimit(*draft.Plan))
	defer cancel()
	if _, err := publishExactly(writing, client, store, id, hash, repo, false, allowed); err != nil {
		return id, errors.Join(err, takeApprovalBack(store, id, hash))
	}
	return id, nil
}

// takeApprovalBack undoes the approval by the switch if no issue was begun, so that a person decides about the plan. With an
// issue it stays, because "Go on" needs it.
func takeApprovalBack(store *session.Store, id, hash string) error {
	_, err := store.Update(id, func(v *session.Session) error {
		if v.Stage == session.StageApproved && planHash(v) == hash && len(v.Issues) == 0 {
			delete(v.Approvals, hash)
			v.Stage = session.StagePlanned
		}
		return nil
	})
	return err
}

// briefOf fills the brief of a repair. There are no messages and no quotes: nothing of it are words of the person.
func briefOf(old *session.Session, p improve.Proposal) session.Brief {
	problem := []string{p.Reason}
	for _, source := range improve.Texts(old, p.Sources) {
		problem = append(problem, strings.TrimSpace(source.ID+": "+source.Text))
	}
	return session.Brief{
		Problem: strings.Join(problem, "\n"), Users: old.Brief.Users, Outcome: p.Use,
		InScope: []string{p.Title}, OutOfScope: []string{}, Constraints: append([]string{}, old.Brief.Constraints...),
		Decisions: []session.Decision{}, Assumptions: []string{filledByIdeamill}, Risks: []string{}, Terms: []session.Term{},
	}
}

// unfit says why a person has to look at the plan, or returns "".
func unfit(v *session.Session) string {
	if len(v.Plan.Tickets) == 0 || len(problemsOf(v)) > 0 {
		return "Its plan has errors."
	}
	ready := readyTickets(v)
	switch {
	case slices.ContainsFunc(v.Plan.Tickets, func(t plan.Ticket) bool { return t.Risk != "low" }):
		return "Its plan has a ticket whose risk is not low."
	case slices.ContainsFunc(v.Plan.Tickets, func(t plan.Ticket) bool { return !ready[t.Key] }):
		return "Its plan has a ticket that is not " + readiness.Ready + "."
	}
	return ""
}
