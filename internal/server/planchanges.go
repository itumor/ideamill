package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
	"github.com/itumor/ideamill/internal/session"
)

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/plan/changes", s.takeOver)
	})
}

// proposal is what an instruction would change. Nothing of it is stored.
type proposal struct {
	Hash    string        `json:"plan_sha256"` // of the plan that the changes belong to
	Changes []plan.Change `json:"changes"`
}

// instructionAnswer is the proposal with what the person asked for and does not get.
type instructionAnswer struct {
	proposal
	LeftOut []makeplan.LeftOut `json:"left_out"` // never null
}

// proposeChanges asks the model what the instruction changes and answers with the proposals.
func (s *Server) proposeChanges(w http.ResponseWriter, r *http.Request, instruction string) {
	if strings.TrimSpace(instruction) == "" {
		writeError(w, http.StatusBadRequest, "Say first what should be different: the instruction is empty.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	if !s.startNamed(w, id, "change the plan", work{name: workChanges}) {
		return
	}
	defer s.endRound(id)
	sess, err := store.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if sess.Plan == nil {
		writeError(w, http.StatusBadRequest, "Make the plan first, without an instruction: there is nothing to change yet.")
		return
	}
	if s.provider == nil {
		writeError(w, http.StatusServiceUnavailable, "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model.")
		return
	}

	extendDeadlines(w, roundTimeout+10*time.Second)
	changes, leftOut, err := s.askChanges(r.Context(), sess, instruction)
	if err != nil {
		writeStepError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, instructionAnswer{proposal{planHash(sess), changes}, leftOut})
}

// askChanges asks the model what the instruction changes in the plan of sess. It stores nothing.
func (s *Server) askChanges(caller context.Context, sess *session.Session, instruction string) ([]plan.Change, []makeplan.LeftOut, error) {
	ctx, cancel := s.stepContext(caller, roundTimeout)
	defer cancel()
	changes, leftOut, err := makeplan.InstructFully(ctx, s.provider, sess, instruction)
	if err == nil {
		return changes, leftOut, nil
	}
	late := errors.Is(ctx.Err(), context.DeadlineExceeded)
	if ctx.Err() == nil || late {
		log.Printf("session %s: %v", sess.ID, err)
	}
	if late {
		return nil, nil, &stepError{http.StatusGatewayTimeout, "Try again, or use a faster model: the changes took too long.", err}
	}
	return nil, nil, &stepError{http.StatusBadGateway, "Try again in other words, or look at the output of Ideamill: the model gave no usable changes.", err}
}

// errUnfit means that changes do not fit the plan, so none was applied.
var errUnfit = errors.New("the changes do not fit the plan")

// applyChanges puts base with the changes into v, all or none. base is the plan of v, perhaps with what the caller corrected.
func applyChanges(v *session.Session, base plan.Plan, changes []plan.Change) error {
	used := []string{}
	for key := range v.Issues {
		used = append(used, key)
	}
	next, dropped, err := plan.Apply(base, scopeOf(v), used, changes)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnfit, err)
	}
	dropScope(&v.Brief, dropped)
	dropPoints(&v.Brief, base, next)
	v.HandEdited = stillHandEdited(v.HandEdited, next, changes)
	setPlan(v, next)
	return nil
}

// takeOver applies the changes that the person took over, all or none. Like a plan that was
// edited, the result is stored also with errors: the person may have left a change that
// belongs to another one.
func (s *Server) takeOver(w http.ResponseWriter, r *http.Request) {
	var in proposal
	if !readJSON(w, r, &in) {
		return
	}
	if in.Hash == "" || len(in.Changes) == 0 {
		writeError(w, http.StatusBadRequest, "Send the changes to take over and the plan_sha256 of the plan that they belong to.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	// A round ends with a whole new brief, which would bring back the scope that is dropped here.
	if !s.startNamed(w, id, "take the changes over", work{name: workChanges}) {
		return
	}
	defer s.endRound(id)
	sess, err := store.Update(id, func(v *session.Session) error {
		if v.Plan == nil {
			return errNoPlan
		}
		if planHash(v) != in.Hash {
			return errPlanChanged
		}
		return applyChanges(v, *v.Plan, in.Changes)
	})
	if errors.Is(err, errUnfit) {
		writeError(w, http.StatusUnprocessableEntity, "Ask for the changes again: these do not fit the plan.")
		return
	}
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// dropScope notes the items as out of scope. Otherwise plan.Check would want a ticket for each.
func dropScope(b *session.Brief, items []string) {
	b.InScope = slices.DeleteFunc(slices.Clone(b.InScope), func(item string) bool { return slices.Contains(items, item) })
	for _, item := range items {
		if !slices.Contains(b.OutOfScope, item) {
			b.OutOfScope = append(b.OutOfScope, item)
		}
	}
}

// dropPoints takes the open points out of the brief that went away with the last ticket that asked
// them. A point that no ticket asked before stays, and so does one that is only missing in the new
// text of its ticket: nobody decided those.
func dropPoints(b *session.Brief, old, next plan.Plan) {
	left := map[string]bool{} // keys of the tickets that are still there
	kept := map[string]bool{} // open points
	for _, t := range next.Tickets {
		left[t.Key] = true
		for _, point := range t.Open {
			kept[point] = true
		}
	}
	gone := map[string]bool{}
	for _, t := range old.Tickets {
		for _, point := range t.Open {
			gone[point] = true
			if left[t.Key] {
				kept[point] = true
			}
		}
	}
	b.Risks = slices.DeleteFunc(slices.Clone(b.Risks), func(risk string) bool {
		point, open := strings.CutPrefix(risk, session.OpenPointMark)
		return open && gone[point] && !kept[point]
	})
}

// handEdited returns the keys of the tickets of next that a person edited, now or before. That
// a ticket no longer waits for one that was taken out is no edit of its own.
func handEdited(v *session.Session, next plan.Plan) session.KeySet {
	next = withLists(next)
	old := plan.Plan{}
	if v.Plan != nil {
		old = withLists(*v.Plan)
	}
	exists := map[string]bool{}
	for _, t := range next.Tickets {
		exists[t.Key] = true
	}
	keys := session.KeySet{}
	for _, t := range next.Tickets {
		same := slices.ContainsFunc(old.Tickets, func(before plan.Ticket) bool {
			if reflect.DeepEqual(before, t) {
				return true
			}
			before.After = slices.DeleteFunc(slices.Clone(before.After), func(key string) bool { return !exists[key] })
			return reflect.DeepEqual(before, t)
		})
		if !same || v.HandEdited[t.Key] {
			keys[t.Key] = true
		}
	}
	return keys
}

// stillHandEdited returns the keys that stay hand-edited after the changes. The parts of a
// split ticket hold the words of the person too.
func stillHandEdited(old session.KeySet, next plan.Plan, changes []plan.Change) session.KeySet {
	parts := session.KeySet{}
	for _, c := range changes {
		if c.Kind == plan.ChangeSplit && old[c.Key] {
			for _, part := range c.Tickets {
				parts[part.Key] = true
			}
		}
	}
	keys := session.KeySet{}
	for _, t := range next.Tickets {
		if old[t.Key] || parts[t.Key] {
			keys[t.Key] = true
		}
	}
	return keys
}
