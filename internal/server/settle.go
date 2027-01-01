package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/settle"
)

// settleTimeout is for the question about the answers and for two tries to write them into the tickets, each with one
// more try.
const settleTimeout = 6 * modelTimeout

// Who an open question is for.
const (
	forPerson = "person"
	forSmall  = "small" // Ideamill may settle it in the mode autonomous
)

var errModeChanged = &stepError{status: http.StatusConflict, sentence: "Settle the questions again: the mode was changed meanwhile, so nothing was settled."}

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/settle", s.settleQuestions)
	})
}

// questionEntry is a question with the recommended answer. The person sends it back with the answer that counts, so a list
// that comes back as it is takes all recommendations.
type questionEntry struct {
	ID       string   `json:"id"`
	Question string   `json:"question"` // in plain words
	Answer   string   `json:"answer"`   // the recommended one; empty if no model was asked
	Reason   string   `json:"reason"`
	For      string   `json:"for"`     // small or person
	Tickets  []string `json:"tickets"` // keys of the tickets that have it
}

// settledReport says what a step settled and what is left.
type settledReport struct {
	Questions []questionEntry `json:"questions"`        // the ones that are still open
	Settled   int             `json:"settled"`          // how many were settled now
	Failed    string          `json:"failed,omitempty"` // what the person can do if Ideamill could not write its answers
}

// settleQuestions settles what may be settled and answers with the questions that are left, or stores the answers of the
// person.
func (s *Server) settleQuestions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Answers []questionEntry `json:"answers"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	// The other steps change the questions and the plan, so they never run side by side.
	step := s.startStep(w, r, id, workSettle, "settle the open questions")
	if step == nil {
		return
	}
	defer step.end()
	extendDeadlines(w, settleTimeout+10*time.Second)
	sess, report, err := s.settleStep(step.ctx, id, in.Answers, nil)
	if err != nil {
		step.fail(w, err)
		return
	}
	step.note(report.Failed)
	writeJSON(w, http.StatusOK, struct {
		Session *session.Session `json:"session"`
		settledReport
	}{sess, report})
}

// settleStep brings the open questions of the plan, of improving and of its open points to an end. Without given the model
// recommends an answer for each, and in the mode autonomous the small ones are settled with it; no model is asked if nothing
// is open. With given exactly these answers of the person are stored, also in place of one that Ideamill gave by itself. The
// answers are written into the tickets, all or none.
//
// leave has the ids of questions that the model left to the person before: they stay open and it is not asked again. The model
// works outside of the lock of the Store, so a plan that a person saved meanwhile wins. The caller holds the lock of startRound.
func (s *Server) settleStep(caller context.Context, id string, given []questionEntry, leave map[string]bool) (*session.Session, settledReport, error) {
	fail := func(err error) (*session.Session, settledReport, error) { return nil, settledReport{}, err }
	store, sess, err := s.openSession(id)
	if err != nil {
		return fail(err)
	}
	if sess.Plan == nil {
		return fail(errNoPlan)
	}
	open := settle.Collect(sess)
	report := settledReport{Questions: []questionEntry{}}
	ask, answers := []settle.Open{}, []settle.Answer{}
	if len(given) > 0 {
		if answers, err = answersOf(sess, open, given); err != nil {
			return fail(err)
		}
	}
	for _, one := range open {
		switch {
		case slices.ContainsFunc(answers, func(a settle.Answer) bool { return a.ID == one.ID }):
		case len(given) > 0 || leave[one.ID]:
			report.Questions = append(report.Questions, questionEntry{ID: one.ID, Question: one.Text, For: forPerson, Tickets: one.Tickets})
		default:
			ask = append(ask, one)
		}
	}
	if len(ask) == 0 && len(answers) == 0 {
		return sess, report, nil
	}
	if s.provider == nil {
		return fail(errNoProvider)
	}

	ctx, cancel := s.stepContext(caller, settleTimeout)
	defer cancel()
	proposals, err := settle.Recommend(ctx, s.provider, sess, ask)
	if err != nil {
		return fail(s.settleError(caller, id, err))
	}
	small := []questionEntry{}
	for _, p := range proposals {
		one := questionEntry{ID: p.ID, Question: p.Question, Answer: p.Answer, Reason: p.Reason, For: forPerson, Tickets: p.Tickets}
		if p.Small {
			one.For = forSmall
		}
		if !p.Small || sess.Mode != modeAutonomous {
			report.Questions = append(report.Questions, one)
			continue
		}
		small = append(small, one)
		answers = append(answers, settle.Answer{Open: p.Open, Settled: session.Settled{
			Question: p.Question, Answer: p.Answer, By: session.ByIdeamill, Reason: p.Reason,
		}})
	}
	if len(answers) == 0 {
		return sess, report, nil
	}

	next, err := settle.Write(ctx, s.provider, sess, answers)
	if err != nil {
		err = s.settleError(caller, id, err)
		if len(given) > 0 || caller.Err() != nil {
			return fail(err)
		}
		// Nothing changed, and the person can answer all of them.
		report.Questions = append(report.Questions, small...)
		report.Failed = quickSentence(err)
		return sess, report, nil
	}
	before := planHash(sess)
	sess, err = storeStep(caller, store, id, func(v *session.Session) error {
		if planHash(v) != before {
			return errPlanChanged
		}
		if len(given) == 0 && v.Mode != modeAutonomous {
			return errModeChanged
		}
		setPlan(v, next)
		settle.Close(v, answers)
		return nil
	})
	if err != nil {
		return fail(err)
	}
	report.Settled = len(answers)
	return sess, report, nil
}

// answersOf joins what the person sent with the open questions, or with one that Ideamill settled by itself. Their own
// question counts only as the wording of it.
func answersOf(sess *session.Session, open []settle.Open, given []questionEntry) ([]settle.Answer, error) {
	refuse := func(status int, sentence string) ([]settle.Answer, error) {
		return nil, &stepError{status: status, sentence: sentence}
	}
	answers := []settle.Answer{}
	for _, one := range given {
		var about settle.Open
		i := slices.IndexFunc(open, func(o settle.Open) bool { return o.ID == one.ID })
		correct := false
		if i >= 0 {
			about = open[i]
		} else {
			about, correct = settle.Correctable(sess, one.ID)
		}
		if i < 0 && !correct {
			return refuse(http.StatusConflict, "Ask for the open questions again: one of these is not open any more, so nothing was stored.")
		}
		if slices.ContainsFunc(answers, func(a settle.Answer) bool { return a.ID == one.ID }) {
			return refuse(http.StatusBadRequest, "Give one answer to each question: one of them has two.")
		}
		settled := session.Settled{Question: oneLine(one.Question), Answer: oneLine(one.Answer), By: session.ByPerson, Reason: oneLine(one.Reason)}
		if settled.Question == "" {
			settled.Question = about.Text
		}
		if strings.Trim(settled.Answer, ".,;:!? ") == "" {
			return refuse(http.StatusBadRequest, "Write an answer to each question that you send: one of them is empty.")
		}
		if correct && session.SameText(settled.Answer, sess.Settled[one.ID].Answer) {
			return refuse(http.StatusBadRequest, "Write another answer: Ideamill gave this one already.")
		}
		for _, text := range []string{settled.Answer, settled.Reason} {
			if utf8.RuneCountInString(text) > settle.MaxText {
				return refuse(http.StatusBadRequest, "Write shorter: an answer and its reason have at most 500 characters each.")
			}
		}
		answers = append(answers, settle.Answer{Open: about, Settled: settled})
	}
	return answers, nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// settleError says what to do after a step that settled nothing.
func (s *Server) settleError(caller context.Context, id string, err error) error {
	const stored = " Nothing was changed, and the questions stay open."
	if caller.Err() != nil || s.life.Err() != nil {
		return err
	}
	log.Printf("session %s: %v", id, err)
	switch {
	case errors.Is(err, settle.ErrUnfit):
		return &stepError{http.StatusUnprocessableEntity, "Answer in fewer words, or split the tickets first: the answers do not fit into them." + stored, err}
	case errors.Is(err, context.DeadlineExceeded):
		return &stepError{http.StatusGatewayTimeout, "Settle the questions again, or use a faster model: it took too long." + stored, err}
	}
	return &stepError{http.StatusBadGateway, "Settle the questions again, or look at the output of Ideamill: the model gave no usable answer." + stored, err}
}
