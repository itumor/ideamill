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

	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

// planTimeout is for all questions of one plan together: the outline, the tickets of each
// epic, the look at the whole and the repairs, each with one more try.
const planTimeout = 30 * time.Minute

var (
	errNoPlan      = errors.New("the session has no plan")
	errPlanChanged = errors.New("the plan changed meanwhile")
	errPlanBroken  = errors.New("the plan has errors")
	errRules       = errors.New("read the accepted rules")
)

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/plan", s.makePlan)
		s.handle("PUT /api/sessions/{id}/plan", s.savePlan)
		s.handle("GET /api/sessions/{id}/readiness", s.getReadiness)
		s.handle("POST /api/sessions/{id}/approve", s.approvePlan)
	})
}

// planReport is everything that the page shows about a plan. It comes from one reading of
// the session, so the hash, the scores and the waves belong to exactly this plan.
type planReport struct {
	Plan     plan.Plan      `json:"plan"`
	Hash     string         `json:"plan_sha256"`
	SpecHash string         `json:"spec_sha256,omitempty"` // of the specification of this plan, if it has one
	Approved bool           `json:"approved"`
	Problems []plan.Problem `json:"problems"` // errors: with one of them the plan cannot be approved
	Scores   []ticketScore  `json:"scores"`   // one for each ticket, in the order of the plan; only warnings
	Waves    [][]string     `json:"waves"`    // keys of tickets; empty while the errors allow no order
}

type ticketScore struct {
	Key string `json:"key"`
	readiness.Result
}

// makePlan makes the plan from the brief, or proposes changes of it if there is an instruction.
func (s *Server) makePlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Instruction *string `json:"instruction"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Instruction != nil {
		s.proposeChanges(w, r, *in.Instruction)
		return
	}
	id := r.PathValue("id")
	// A round changes the brief, so the two never run side by side.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then make the plan.")
		return
	}
	defer s.endRound(id)
	extendDeadlines(w, planTimeout+10*time.Second)
	sess, err := s.planStep(r.Context(), id)
	if errors.Is(err, errRules) {
		writeLessonsError(w, err)
		return
	}
	writeStep(w, sess, err)
}

// planStep makes the plan from the brief and replaces the present one. The model works outside of the lock of the Store, so
// a plan that a person saved meanwhile wins. The caller holds the lock of startRound.
func (s *Server) planStep(caller context.Context, id string) (*session.Session, error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	if len(scopeOf(sess)) == 0 {
		return nil, &stepError{status: http.StatusConflict, sentence: "Go on with the interview first: the brief has no scope yet."}
	}
	if s.provider == nil {
		return nil, errNoProvider
	}
	lessons, ids, err := s.activeLessons()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRules, err)
	}

	ctx, cancel := s.stepContext(caller, planTimeout)
	defer cancel()
	result, err := makeplan.PlanWith(ctx, s.provider, sess, lessons)
	if err != nil {
		late := errors.Is(ctx.Err(), context.DeadlineExceeded)
		if ctx.Err() == nil || late {
			log.Printf("session %s: %v", id, err)
		}
		if late {
			return nil, &stepError{http.StatusGatewayTimeout, "Try again, or use a faster model: the plan took too long.", err}
		}
		return nil, &stepError{http.StatusBadGateway, "Try again, or look at the output of Ideamill: the model gave no usable plan.", err}
	}
	before := planHash(sess)
	return storeStep(caller, store, id, func(v *session.Session) error {
		if planHash(v) != before {
			return errPlanChanged
		}
		setPlan(v, result.Plan)
		v.HandEdited = session.KeySet{}
		v.Lessons = ids
		return nil
	})
}

// savePlan stores what the person edited, also with errors, so that no work gets lost. With
// plan_sha256 in the address it replaces only that plan.
func (s *Server) savePlan(w http.ResponseWriter, r *http.Request) {
	var in *plan.Plan
	if !readJSON(w, r, &in) {
		return
	}
	if in == nil {
		writeError(w, http.StatusBadRequest, "Send the whole plan.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	base := r.URL.Query().Get("plan_sha256")
	sess, err := store.Update(r.PathValue("id"), func(v *session.Session) error {
		if base != "" && planHash(v) != base {
			return errPlanChanged
		}
		v.HandEdited = handEdited(v, *in)
		setPlan(v, *in)
		return nil
	})
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) getReadiness(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	if sess.Plan == nil {
		writePlanError(w, errNoPlan)
		return
	}
	writeJSON(w, http.StatusOK, reportOn(sess))
}

// approvePlan approves the plan with the hash that the page showed, together with its
// specification if it has one. Hashes and errors are checked under the lock of the session, so no change can slip in between.
func (s *Server) approvePlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash     string `json:"plan_sha256"`
		SpecHash string `json:"spec_sha256"` // needed if the plan has a specification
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
	sess, err := store.Update(r.PathValue("id"), func(v *session.Session) error {
		if v.Plan == nil {
			return errNoPlan
		}
		if planHash(v) != in.Hash {
			return errPlanChanged
		}
		if specHash(v) != in.SpecHash {
			return errSpecChanged
		}
		if len(problemsOf(v)) > 0 {
			return errPlanBroken
		}
		if approved(v) {
			return nil // keeps the time, and the stage of a published plan
		}
		if v.Approvals == nil { // a file of an older version
			v.Approvals = map[string]time.Time{}
		}
		v.Approvals[in.Hash] = time.Now().UTC().Round(0)
		v.Stage = session.StageApproved
		return nil
	})
	if err != nil {
		writePlanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func writePlanError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNoPlan):
		writeError(w, http.StatusNotFound, "Make the plan first: this session has none.")
	case errors.Is(err, errPlanChanged):
		writeError(w, http.StatusConflict, "Look at the new plan first: the plan was changed meanwhile.")
	case errors.Is(err, errNoSpec):
		writeError(w, http.StatusNotFound, "Store the requirements first: this plan has none.")
	case errors.Is(err, errSpecChanged):
		writeError(w, http.StatusConflict, "Look at the new requirements first: they are not the ones that you sent.")
	case errors.Is(err, errPlanBroken):
		writeError(w, http.StatusUnprocessableEntity, "Correct the errors of the plan first, then approve it.")
	default:
		writeSessionError(w, err)
	}
}

// setPlan puts the plan into v. A plan with another hash takes the approval back, also after
// the plan was published. The old entry in Approvals stays: it holds only together with the stage.
// The specification moves to the new plan, with the code that its design rests on.
func setPlan(v *session.Session, p plan.Plan) {
	p = withLists(p)
	old, hash := planHash(v), plan.Hash(p)
	if spec, ok := v.Specs[old]; ok && hash != old {
		delete(v.Specs, old)
		v.Specs[hash] = plan.MoveSpec(p, spec)
		if code, ok := v.DesignCode[old]; ok {
			delete(v.DesignCode, old)
			v.DesignCode[hash] = code
		}
	}
	if hash != old || v.Stage == session.StageInterview {
		v.Stage = session.StagePlanned
	}
	v.Plan = &p
}

// planHash returns "" for a session without a plan.
func planHash(v *session.Session) string {
	if v.Plan == nil {
		return ""
	}
	return plan.Hash(*v.Plan)
}

// approved reports whether the present plan is approved, by the same rule as the tracker.
func approved(v *session.Session) bool {
	_, ok := v.Approvals[planHash(v)]
	return ok && (v.Stage == session.StageApproved || v.Stage == session.StagePublished)
}

func reportOn(v *session.Session) planReport {
	report := planReport{
		Plan: *v.Plan, Hash: planHash(v), SpecHash: specHash(v), Approved: approved(v), Problems: problemsOf(v),
		Scores: []ticketScore{}, Waves: [][]string{},
	}
	for _, t := range v.Plan.Tickets {
		report.Scores = append(report.Scores, ticketScore{t.Key, scoreOf(v, t)})
	}
	// Whatever makes the order impossible is one of the problems already.
	waves, _ := plan.Order(*v.Plan)
	for _, wave := range waves {
		var keys []string
		for _, t := range wave {
			keys = append(keys, t.Key)
		}
		report.Waves = append(report.Waves, keys)
	}
	return report
}

// scoreOf is the readiness of a ticket of the present plan, with its size if the specification has one. The page and
// the release both use it, so that no ticket is ready for only one of them.
func scoreOf(v *session.Session, t plan.Ticket) readiness.Result {
	return readiness.CheckSized(t, v.Plan.Tickets, v.Specs[planHash(v)])
}

func problemsOf(v *session.Session) []plan.Problem {
	return append([]plan.Problem{}, plan.Check(*v.Plan, plan.Input{InScope: scopeOf(v)})...)
}

// scopeOf returns the scope without blank items, as plan/make sees it: no ticket can cover those.
func scopeOf(v *session.Session) []string {
	return slices.DeleteFunc(slices.Clone(v.Brief.InScope), func(item string) bool { return strings.TrimSpace(item) == "" })
}

// withLists turns missing lists into empty ones, because the page expects lists. It also
// gives plans that differ only in this the same hash.
func withLists(p plan.Plan) plan.Plan {
	p.Milestones = append([]plan.Milestone{}, p.Milestones...)
	p.Epics = append([]plan.Epic{}, p.Epics...)
	p.Tickets = append([]plan.Ticket{}, p.Tickets...)
	for i := range p.Tickets {
		t := &p.Tickets[i]
		for _, list := range []*[]string{&t.Build, &t.Acceptance, &t.Tests, &t.NotIn, &t.After, &t.Open, &t.Covers} {
			if *list == nil {
				*list = []string{}
			}
		}
	}
	return p
}
