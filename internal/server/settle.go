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
	Tickets  []string `json:"tickets"` // keys of the tickets that have it, or another question of its group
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
		Again   bool            `json:"again"` // ask the model for all open questions, also for those with a recommendation
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Again && len(in.Answers) > 0 {
		writeError(w, http.StatusBadRequest, "Send the answers first, and ask for new recommendations after that: both at once do not work.")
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
	sess, report, err := s.settleOpen(step.ctx, id, in.Answers, nil, in.Again, settle.Collect)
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

// settleStep brings the open questions of the plan, of improving and of its open points to an end. Without given each one gets
// a recommended answer: the stored one, or else one of the model, which is stored at once. In the mode autonomous the small
// ones are settled with it. Questions that ask the same are one, and its answer closes all of them. No model is asked if every question has a recommendation. With given exactly these answers of the
// person are stored, also in place of one that Ideamill gave by itself. The answers are written into the tickets, all or none.
//
// leave has the ids of questions that the model left to the person before: they stay open and it is not asked again. The model
// works outside of the lock of the Store, so a plan that a person saved meanwhile wins. The caller holds the lock of startRound.
func (s *Server) settleStep(caller context.Context, id string, given []questionEntry, leave map[string]bool) (*session.Session, settledReport, error) {
	return s.settleOpen(caller, id, given, leave, false, settle.Collect)
}

// settleOpen is settleStep. With again the model is asked for all open questions, and its answers replace the stored ones.
// collect says which questions it is about: settle.Collect, or settle.CollectAll for a run, whose card shows all of them.
func (s *Server) settleOpen(caller context.Context, id string, given []questionEntry, leave map[string]bool, again bool, collect func(*session.Session) []settle.Open) (*session.Session, settledReport, error) {
	fail := func(err error) (*session.Session, settledReport, error) { return nil, settledReport{}, err }
	store, sess, err := s.openSession(id)
	if err != nil {
		return fail(err)
	}
	if sess.Plan == nil {
		return fail(errNoPlan)
	}
	open := collect(sess)
	answers := []settle.Answer{}
	ask := []settle.Open{}
	if len(given) > 0 {
		if answers, err = answersOf(sess, settle.Group(sess, open), given); err != nil {
			return fail(err)
		}
	} else {
		for _, one := range open {
			if _, stored := sess.Recommendations[one.ID]; !leave[one.ID] && (again || !stored) {
				ask = append(ask, one)
			}
		}
	}

	ctx, cancel := s.stepContext(caller, settleTimeout)
	defer cancel()
	if len(ask) > 0 {
		if s.provider == nil {
			return fail(errNoProvider)
		}
		proposals, err := settle.Recommend(ctx, s.provider, sess, ask)
		if err != nil {
			return fail(s.settleError(caller, id, err))
		}
		// They are stored before anything is written into the tickets, so they are there also if that fails. An entry belongs to
		// its question, so it is good for another plan too, but nothing is settled then: the model did not see that plan.
		shown, mode := planHash(sess), sess.Mode
		var changed error
		if sess, err = storeStep(caller, store, id, func(v *session.Session) error {
			if v.Plan == nil {
				return errPlanChanged
			}
			for _, p := range proposals {
				v.Recommendations[p.ID] = recommendationOf(p)
			}
			settle.Join(v, proposals)
			if planHash(v) != shown {
				changed = errPlanChanged
			} else if v.Mode != mode {
				changed = errModeChanged
			}
			return nil
		}); err != nil {
			return fail(err)
		}
		if changed != nil {
			return fail(changed)
		}
		open = collect(sess)
	}

	// From here on questions that ask the same are one.
	open = settle.Group(sess, open)
	report := settledReport{Questions: []questionEntry{}}
	left := []questionEntry{} // what is open if the answers cannot be written
	for _, one := range open {
		if slices.ContainsFunc(answers, func(a settle.Answer) bool { return a.ID == one.ID }) {
			continue
		}
		entry := entryOf(sess, one)
		left = append(left, entry)
		if len(given) > 0 || leftBefore(one, leave) || entry.For != forSmall || sess.Mode != modeAutonomous {
			report.Questions = append(report.Questions, entry)
			continue
		}
		one.Choice = true // the model called it small
		answers = append(answers, settle.Answer{Open: one, Settled: session.Settled{
			Question: entry.Question, Answer: entry.Answer, By: session.ByIdeamill, Reason: entry.Reason,
		}})
	}
	if len(answers) == 0 {
		return sess, report, nil
	}
	if s.provider == nil {
		return fail(errNoProvider)
	}

	next, err := settle.Write(ctx, s.provider, sess, answers)
	if err != nil {
		err = s.settleError(caller, id, err)
		if len(given) > 0 || caller.Err() != nil {
			return fail(err)
		}
		// Nothing changed, and the person can answer all of them.
		report.Questions = left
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

// leftBefore reports whether leave has the question or another one of its group.
func leftBefore(one settle.Open, leave map[string]bool) bool {
	for id, left := range leave {
		if left && one.Has(id) {
			return true
		}
	}
	return false
}

func recommendationOf(p settle.Proposal) session.Recommendation {
	r := session.Recommendation{Text: p.Text, Question: p.Question, Answer: p.Answer, Reason: p.Reason, For: forPerson}
	if p.Small {
		r.For = forSmall
	}
	return r
}

// entryOf returns the question with its stored recommendation, or only its text. What is small can have become a matter of
// the person since, because the interview wrote it too. An older version may have called a question about access small.
func entryOf(sess *session.Session, one settle.Open) questionEntry {
	entry := questionEntry{ID: one.ID, Question: one.Text, For: forPerson, Tickets: one.Tickets}
	if r, ok := sess.Recommendations[one.ID]; ok {
		entry.Question, entry.Answer, entry.Reason = r.Question, r.Answer, r.Reason
		if r.For == forSmall && !one.Person && !slices.ContainsFunc([]string{one.Text, r.Question, r.Answer}, settle.ForPerson) {
			entry.For = forSmall
		}
	}
	return entry
}

// answersOf joins what the person sent with the open questions, or with one that Ideamill settled by itself. Their own
// question counts only as the wording of it. The ID can be that of each question of a group.
func answersOf(sess *session.Session, open []settle.Open, given []questionEntry) ([]settle.Answer, error) {
	refuse := func(status int, sentence string) ([]settle.Answer, error) {
		return nil, &stepError{status: status, sentence: sentence}
	}
	answers := []settle.Answer{}
	for _, one := range given {
		var about settle.Open
		i := slices.IndexFunc(open, func(o settle.Open) bool { return o.Has(one.ID) })
		correct := false
		if i >= 0 {
			about = open[i]
		} else {
			about, correct = settle.Correctable(sess, one.ID)
		}
		if i < 0 && !correct {
			return refuse(http.StatusConflict, "Ask for the open questions again: one of these is not open any more, so nothing was stored.")
		}
		if slices.ContainsFunc(answers, func(a settle.Answer) bool { return a.ID == about.ID }) {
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
