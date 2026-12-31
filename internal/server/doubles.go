package server

import (
	"errors"
	"net/http"
	"slices"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
)

var (
	errNoTicket = errors.New("the plan has no such ticket")
	errHasIssue = errors.New("the ticket has an issue already")
)

func init() {
	register(func(s *Server) {
		s.handle("PUT /api/sessions/{id}/doubles", s.chooseDouble)
	})
}

// chooseDouble stores what the person chose for one ticket that looks like an old issue. The
// plan and the repo are those that the page showed. Nothing goes to GitHub.
func (s *Server) chooseDouble(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash   string `json:"plan_sha256"`
		Repo   string `json:"repo"`
		Key    string `json:"key"`
		Number int    `json:"number"`
		Choice string `json:"choice"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Choice {
	case session.ChoiceCreate, session.ChoiceLeave, session.ChoiceLink:
	default:
		writeError(w, http.StatusBadRequest, "Use one of the choices create, leave and link.")
		return
	}
	if in.Hash == "" || in.Repo == "" || in.Key == "" || in.Number < 1 {
		writeError(w, http.StatusBadRequest, "Send plan_sha256, repo, the key of the ticket and the number of the old issue.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// Publishing works with the choices that it read at its start.
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		writePublishError(w, in.Repo, tracker.ErrBusy)
		return
	}
	defer s.publishing.Delete(id)
	sess, err := store.Update(id, func(v *session.Session) error {
		switch {
		case v.Plan == nil:
			return errNoPlan
		case planHash(v) != in.Hash:
			return errPlanChanged
		case v.Repo != in.Repo:
			return errOtherRepo
		}
		at := slices.IndexFunc(v.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == in.Key })
		if at < 0 {
			return errNoTicket
		}
		if v.Issues[in.Key].Number > 0 {
			return errHasIssue
		}
		v.Doubles[in.Key] = session.Double{
			Repo: v.Repo, Number: in.Number, Ticket: session.TicketHash(v.Plan.Tickets[at]), Choice: in.Choice,
		}
		return nil
	})
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, sess)
	case errors.Is(err, errNoTicket):
		writeError(w, http.StatusNotFound, "Choose a ticket of the plan: this one is not in it.")
	case errors.Is(err, errHasIssue):
		writeError(w, http.StatusConflict, "Look again at what will be created: this ticket has an issue already.")
	case errors.Is(err, errOtherRepo):
		writePublishError(w, in.Repo, err)
	default:
		writePlanError(w, err)
	}
}
