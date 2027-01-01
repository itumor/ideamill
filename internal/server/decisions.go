package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/settle"
)

// What the chat shows in place of a message of the person. web/decisions.mjs has the same words.
const (
	acceptText  = "Accept all recommendations"
	improveText = "Improve again"
)

var errDecisionsChanged = &stepError{
	status:   http.StatusConflict,
	sentence: "Look at the new card, then decide: something changed after this card was drawn, so nothing was stored.",
}

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/quick/decisions", s.acceptDecisions)
	})
}

// decisionsView is the part "Your decisions" of the card of a Quick start. The person sends it back as it is.
type decisionsView struct {
	Hash        string               `json:"plan_sha256"`
	SpecHash    string               `json:"spec_sha256"`
	Questions   []decision           `json:"questions"`   // those that only a person can decide come first
	Assumptions []assumptionToAccept `json:"assumptions"` // those that need a yes
}

// decision is an open question in plain words.
type decision struct {
	ID       string `json:"id"`
	Title    string `json:"title"` // what it is about; empty if nobody knows
	Question string `json:"question"`
	Answer   string `json:"answer"` // the recommended one; empty if there is none, and then only a message answers it
	Reason   string `json:"reason"`
	OnlyYou  bool   `json:"only_you"` // such as money, law, personal data and access
}

type assumptionToAccept struct {
	ID   string `json:"id"`
	Text string `json:"text"` // in plain words
}

// lacking says in numbers why the specification is not ready.
type lacking struct {
	Decisions int `json:"decisions"` // open questions, and assumptions that need a yes
	Points    int `json:"points"`    // of the score, up to the threshold
	Others    int `json:"others"`    // anything else that the gate names
}

// lackingHeader has the numbers of a refused release, such as "decisions=5, points=0, others=2".
const lackingHeader = "Ideamill-Lacking"

func (l lacking) String() string {
	return fmt.Sprintf("decisions=%d, points=%d, others=%d", l.Decisions, l.Points, l.Others)
}

// quickDecisions is what GET /quick says about the decisions.
type quickDecisions struct {
	decisionsView
	Lacking lacking `json:"lacking"`
}

func (v decisionsView) count() int { return len(v.Questions) + len(v.Assumptions) }

// decisionsOf returns what the person has to decide before the specification can be ready, each once. It asks no model.
func decisionsOf(v *session.Session) decisionsView {
	view := decisionsView{Hash: planHash(v), SpecHash: specHash(v), Questions: []decision{}, Assumptions: []assumptionToAccept{}}
	if v.Plan == nil {
		return view
	}
	asked := map[string]bool{} // numbers of the refuted assumptions about which a question is open
	for _, one := range settle.Group(v, settle.CollectAll(v)) {
		about := refutedIn(v, one)
		for _, id := range about {
			asked[id] = true
		}
		r, known := v.Recommendations[one.ID]
		next := decision{ID: one.ID, Title: settle.Plain(v, one.Title()), Question: one.Text, OnlyYou: one.Person || settle.ForPerson(one.Text)}
		switch {
		case known:
			next.Title = "" // the question in plain words names what it is about
			next.Question, next.Answer, next.Reason = r.Question, r.Answer, r.Reason
			next.OnlyYou = entryOf(v, one).For == forPerson
		case len(about) == 0: // what came with such a question is no answer that can stand in a ticket
			next.Answer = one.Recommended()
		}
		next.Question, next.Answer, next.Reason = settle.Plain(v, next.Question), settle.Plain(v, next.Answer), settle.Plain(v, next.Reason)
		view.Questions = append(view.Questions, next)
	}
	for _, one := range quality.CriticalAssumptions(v) {
		text := settle.Plain(v, one.Text)
		switch {
		case !one.Refuted:
			if !slices.ContainsFunc(view.Assumptions, func(a assumptionToAccept) bool { return session.SameText(a.Text, text) }) {
				view.Assumptions = append(view.Assumptions, assumptionToAccept{ID: one.ID, Text: text})
			}
		case !asked[one.ID]: // nobody can say yes to it, so it is a question
			view.Questions = append(view.Questions, decision{
				ID: checkQuestion + one.ID, OnlyYou: true,
				Question: fmt.Sprintf("Ideamill assumed: “%s” The code says something else. What should count?", text),
			})
		}
	}
	slices.SortStableFunc(view.Questions, func(a, b decision) int {
		switch {
		case a.OnlyYou == b.OnlyYou:
			return 0
		case a.OnlyYou:
			return -1
		}
		return 1
	})
	return view
}

// refutedIn returns the numbers of the assumptions that the question, or another one of its group, is about because the code
// refutes them, see storeChecks.
func refutedIn(v *session.Session, one settle.Open) []string {
	ids := []string{}
	for _, q := range v.Questions {
		if id, ours := strings.CutPrefix(q.ID, checkQuestion); ours && one.Has(session.QuestionID(q.Text)) {
			ids = append(ids, id)
		}
	}
	for _, risk := range v.Brief.Risks {
		rest, ours := strings.CutPrefix(risk, checkPoint)
		if ours && one.Has(session.QuestionID(strings.TrimPrefix(risk, session.OpenPointMark))) {
			id, _, _ := strings.Cut(rest, ",")
			ids = append(ids, id)
		}
	}
	return ids
}

// lackingOf counts what the gate names. A server without the gate counts only the decisions.
func (s *Server) lackingOf(v *session.Session, decisions int) lacking {
	lack := lacking{Decisions: decisions}
	if s.gated {
		lack.Points, lack.Others = quality.Missing(v, s.rubric)
	}
	return lack
}

func (s *Server) quickDecisionsOf(v *session.Session) *quickDecisions {
	view := decisionsOf(v)
	return &quickDecisions{view, s.lackingOf(v, view.count())}
}

// same reports whether the person saw exactly what is so now.
func (v decisionsView) same(now decisionsView) bool {
	return v.Hash == now.Hash && v.SpecHash == now.SpecHash && slices.Equal(v.Questions, now.Questions) && slices.Equal(v.Assumptions, now.Assumptions)
}

// acceptDecisions takes the decisions of the card with their recommendations and starts a run that writes them into the plan and
// then brings the specification up to date. It does not ask the interview again. If anything is different from what the person
// saw, nothing is stored. Without a decision the run only improves the specification. It answers as startQuick.
func (s *Server) acceptDecisions(w http.ResponseWriter, r *http.Request) {
	var shown decisionsView
	if !readJSON(w, r, &shown) {
		return
	}
	id := r.PathValue("id")
	if _, _, err := s.openSession(id); err != nil {
		writeStepError(w, err)
		return
	}
	s.launchQuick(w, id, func(v *session.Session) (session.Quick, quickstart.Steps, error) {
		run, ok := v.LatestQuick()
		if !ok || run.State != session.QuickReady || v.Plan == nil || !shown.same(decisionsOf(v)) {
			return session.Quick{}, quickstart.Steps{}, errDecisionsChanged
		}
		words, accepted := improveText, acceptedOf(v, shown)
		if len(accepted.Answers)+len(accepted.Assumptions) > 0 {
			words = acceptText
		}
		goOnInChat(v, words) // keeps the card that stands there now
		change, _ := v.LatestQuickChange()
		change.Instructions = nil // the words are no wish for the plan, also not for the next message
		v.SetQuickChange(change)
		v.SetAccepted(accepted)
		v.SetQuickText(words)
		v.SetQuickInput(session.QuickInput{Text: words, Repo: v.Repo, Messages: len(v.Messages), Plan: planHash(v)})
		steps := s.quickSteps(id, words, v.Repo)
		next := quickstart.Done(quickstart.New(steps), quickstart.StepRepo, "What was read before counts.")
		return quickstart.Done(next, quickstart.StepInterview, "Nothing was asked again."), steps, nil
	})
}

// acceptedOf returns what the press accepts: each recommendation, and each assumption with the words of the brief.
func acceptedOf(v *session.Session, shown decisionsView) session.Accepted {
	var accepted session.Accepted
	for _, one := range shown.Questions {
		if one.Answer != "" {
			accepted.Answers = append(accepted.Answers, session.AcceptedAnswer{ID: one.ID, Question: one.Question, Answer: one.Answer, Reason: one.Reason})
		}
	}
	for _, one := range shown.Assumptions {
		accepted.Assumptions = append(accepted.Assumptions, session.AcceptedAssumption{ID: one.ID, Text: v.Statements[one.ID].Text})
	}
	return accepted
}

// acceptStep writes the accepted answers into the tickets as those of the person and confirms the accepted assumptions, all in one
// write. The model works outside of the lock of the Store, so a plan that a person saved meanwhile wins. What was settled since
// the press is left alone. The caller holds the lock of startRound.
func (s *Server) acceptStep(caller context.Context, id string) (*session.Session, error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	if sess.Plan == nil {
		return nil, errNoPlan
	}
	accepted, _ := sess.LatestAccepted()
	open := settle.Group(sess, settle.CollectAll(sess))
	given, taken := []questionEntry{}, map[string]bool{}
	for _, one := range accepted.Answers {
		i := slices.IndexFunc(open, func(o settle.Open) bool { return o.Has(one.ID) })
		if i >= 0 && !taken[open[i].ID] {
			taken[open[i].ID] = true
			given = append(given, questionEntry{ID: one.ID, Question: one.Question, Answer: one.Answer, Reason: one.Reason})
		}
	}
	answers, err := answersOf(sess, open, given)
	if err != nil {
		return nil, err
	}
	before := planHash(sess)
	var next plan.Plan
	if len(answers) > 0 {
		if s.provider == nil {
			return nil, errNoProvider
		}
		ctx, cancel := s.stepContext(caller, settleTimeout)
		defer cancel()
		if next, err = settle.Write(ctx, s.provider, sess, answers); errors.Is(err, settle.ErrUnfit) && caller.Err() == nil {
			log.Printf("session %s: %v", id, err)
			return nil, &stepError{http.StatusUnprocessableEntity,
				"Go on to try it again, or answer some of the questions in a message: the answers did not fit into the tickets together. Nothing was changed.", err}
		} else if err != nil {
			return nil, s.settleError(caller, id, err)
		}
	}
	return storeStep(caller, store, id, func(v *session.Session) error {
		if planHash(v) != before {
			return errPlanChanged
		}
		if len(answers) > 0 {
			for _, one := range answers {
				replaceRefuted(v, refutedIn(v, one.Open), one.Settled)
			}
			setPlan(v, next)
			settle.Close(v, answers)
		}
		live, ids := v.Assumptions(), []string{}
		for _, one := range accepted.Assumptions {
			if slices.ContainsFunc(live, func(st session.Statement) bool { return st.ID == one.ID && session.SameText(st.Text, one.Text) }) {
				ids = append(ids, one.ID)
			}
		}
		if len(ids) > 0 {
			if err := confirm(v, ids); err != nil {
				return err
			}
		}
		accepted.Applied = true
		v.SetAccepted(accepted)
		if change, ok := v.LatestQuickChange(); ok {
			change.Applied = true
			v.SetQuickChange(change)
			v.NoteChangedTickets()
		}
		return nil
	})
}

// replaceRefuted puts the answer of the person among the decisions in place of the assumptions that the code refutes. Otherwise
// these would stay in the brief, and with them the reason against the specification.
func replaceRefuted(v *session.Session, ids []string, answer session.Settled) {
	for _, id := range ids {
		st := v.Statements[id]
		if st.Kind != session.KindAssumption || st.Gone {
			continue
		}
		v.Brief.Assumptions = slices.DeleteFunc(v.Brief.Assumptions, func(text string) bool { return session.SameText(text, st.Text) })
		if !v.Brief.States(session.KindDecision, answer.Answer) {
			v.Brief.Decisions = append(v.Brief.Decisions, session.Decision{What: answer.Answer, Why: answer.Reason})
			if v.Quotes == nil {
				v.Quotes = map[string]session.Quote{}
			}
			v.Quotes[answer.Answer] = session.Quote{Said: answer.Answer}
		}
	}
}
