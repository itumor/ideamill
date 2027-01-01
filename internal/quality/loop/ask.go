package loop

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
)

// task is one thing that the model can correct.
type task struct {
	Number   int    `json:"number"`
	Place    string `json:"place"`
	Evidence string `json:"evidence,omitempty"`
	Wrong    string `json:"wrong"`
	Write    string `json:"write,omitempty"`
	Asks     string `json:"asks,omitempty"` // it was put to the person, who said more since
}

// checksOfText are the mandatory checks whose reasons the model can correct. The others need a person, or repeat findings.
var checksOfText = []string{quality.MustRequirements, quality.MustScenarios, quality.MustTrace, quality.MustPlan, quality.MustFiles}

// work returns what is wrong with the best revision and can be corrected without the person.
func (r *runner) work() []task {
	sess := r.at(r.best)
	tasks := []task{}
	add := func(t task) {
		if !r.canChange(t.Place) {
			return
		}
		if one, ok := r.wasAsked(session.Asked{Text: t.Asks, Place: t.Place, Quote: t.Evidence, About: t.Wrong}); ok {
			if r.isOpen(one) {
				return
			}
			t.Asks = one.Text
		} else if t.Asks != "" {
			return // there was no room for the question
		}
		t.Number = len(tasks) + 1
		tasks = append(tasks, t)
	}

	if r.best.review != nil {
		for _, f := range r.best.review.Findings {
			if f.Asks == "" && ofBrief(sess, f.Place) {
				continue // see askReview
			}
			// Write can be an answer that nobody gave. So add lets a finding with a question pass only after the person said
			// more, and improve.md says that their answer counts and not Write.
			t := task{Place: f.Place, Evidence: f.Quote, Wrong: f.Wrong, Write: f.Write, Asks: f.Asks}
			if f.Against != "" {
				t.Wrong += fmt.Sprintf(" The other place says: %q", f.Against)
			}
			add(t)
		}
	}

	left := map[string]bool{} // what to write for a gap that only publishing closes
	for _, gap := range trace.Of(sess).Gaps {
		if gap.Kind == trace.NotPublished {
			left[gap.Text] = true
		}
	}
	known := map[string]bool{}
	for _, f := range quality.Check(quality.Input{Session: sess}, r.Rubric, nil).Findings {
		known[f.Write] = true
		if !left[f.Write] && !isOpenInTicket(r.best.plan, f) {
			add(task{Place: f.Place, Evidence: f.Evidence, Wrong: f.Wrong, Write: f.Write})
		}
	}
	for _, check := range quality.MandatoryChecks(sess, &r.Rubric) {
		if !slices.Contains(checksOfText, check.Name) {
			continue
		}
		for _, reason := range check.Reasons {
			if !known[reason.Text] && !left[reason.Text] {
				add(task{Place: reason.Place, Wrong: reason.Text})
			}
		}
	}
	return tasks
}

// isOpenInTicket reports whether the finding is a question in a ticket, which only a person can answer.
func isOpenInTicket(p plan.Plan, f quality.Finding) bool {
	return slices.ContainsFunc(p.Tickets, func(t plan.Ticket) bool { return t.Key == f.Place && slices.Contains(t.Open, f.Evidence) })
}

var requirementPlace = regexp.MustCompile(`^(R[0-9]+)(\.[0-9]+)?$`)

// canChange reports whether an improvement may change something at one of the places.
func (r *runner) canChange(places string) bool {
	return slices.ContainsFunc(strings.Split(places, ", "), func(place string) bool {
		if parts := requirementPlace.FindStringSubmatch(place); parts != nil {
			return slices.ContainsFunc(r.best.spec.Requirements, func(one plan.Requirement) bool {
				return one.ID == parts[1] && !one.Edited && !r.hidden(one)
			})
		}
		if i := slices.IndexFunc(r.best.plan.Tickets, func(t plan.Ticket) bool { return t.Key == place }); i >= 0 {
			return !r.sess.HandEdited[place]
		}
		switch {
		case ofBrief(r.sess, place) || place == r.sess.Repo:
			return false
		case place == "Plan" || place == "Specification" || r.sess.Statements[place].ID != "":
			return true
		case slices.ContainsFunc(r.best.plan.Epics, func(e plan.Epic) bool { return e.Key == place }) ||
			slices.ContainsFunc(r.best.plan.Milestones, func(m plan.Milestone) bool { return m.Key == place }):
			return false // an improvement cannot return them
		case path.Base(place) == "spec.md" || path.Base(place) == "tasks.md":
			return true
		}
		return r.best.spec.Design != nil && !r.closed() // the design, design.md, or a file of the code that it is about
	})
}

// ofBrief reports whether only a change of the brief could correct something at the place.
func ofBrief(sess *session.Session, place string) bool {
	return place == "Brief" || path.Base(place) == "proposal.md" || sess.Statements[place].Kind == session.KindAssumption
}

// askReview puts what only the person can decide into questions, according to the review of the best revision.
func (r *runner) askReview() {
	if r.best.review == nil {
		return
	}
	for _, f := range r.best.review.Findings {
		if q, ok := r.questionOf(f); ok {
			r.ask(q, f.Place, f.Quote, f.Wrong)
		}
	}
}

// questionOf returns the question that a finding of the review puts to the person, if it puts one. What is wrong and what to
// write is worded for the specification, so the person sees it only if the reviewer gave no plain words.
func (r *runner) questionOf(f session.ReviewFinding) (session.Question, bool) {
	plain, ok := r.sess.PlainQuestions[f.Key()]
	ok = ok && oneLine(plain.Title) != "" && oneLine(plain.Recommended) != ""
	switch {
	case ok && f.Asks != "":
		return session.Question{Title: plain.Title, Text: f.Asks, Recommended: plain.Recommended}, true
	case ok && ofBrief(r.sess, f.Place):
		// The title makes the text another one for each finding. The rest has no word that sameQuestion compares.
		text := strings.TrimRight(oneLine(plain.Title), ".:?! ") + ": what should it be?"
		return session.Question{Title: plain.Title, Text: text, Recommended: plain.Recommended}, true
	case f.Asks != "":
		return session.Question{Title: f.Wrong, Text: f.Asks, Recommended: f.Write}, true
	case ofBrief(r.sess, f.Place):
		return session.Question{Title: "The brief, at " + f.Place, Text: f.Wrong + " What should count?", Recommended: f.Write}, true
	}
	return session.Question{}, false
}

// askedFor returns what was asked, as the score needs it for the revision: its review can prove a gap with another quote
// than the one with which the question is stored, and the finding waits for the same answer then.
func (r *runner) askedFor(rev revision) []session.Asked {
	asked := slices.Clone(r.asked)
	if rev.review == nil {
		return asked
	}
	for _, f := range rev.review.Findings {
		if q, ok := r.questionOf(f); ok {
			if again, ok := r.askedAgain(session.Asked{Text: oneLine(q.Text), Place: f.Place, Quote: f.Quote, About: f.Wrong}); ok {
				asked = append(asked, again)
			}
		}
	}
	return asked
}

// askedAgain returns the entry that is missing if an open question is asked again about another place or quote. It has the
// text of the question that the person sees.
func (r *runner) askedAgain(next session.Asked) (session.Asked, bool) {
	one, ok := r.wasAsked(next)
	if !ok || !r.isOpen(one) {
		return session.Asked{}, false
	}
	next.Text = one.Text
	return next, !slices.ContainsFunc(r.asked, func(old session.Asked) bool {
		return words(old.Text) == words(next.Text) && old.Place == next.Place && sameFinding(old, next)
	})
}

// ask puts a question about the finding to the person, unless it was asked before or the mode allows no more. In the mode autonomous it
// becomes an open point of the brief, and its title and recommendation become a note of it.
func (r *runner) ask(q session.Question, place, quote, wrong string) {
	q.Title, q.Text, q.Recommended = oneLine(q.Title), oneLine(q.Text), oneLine(q.Recommended)
	next := session.Asked{Text: q.Text, Place: place, Quote: quote, About: wrong}
	if _, ok := r.wasAsked(next); ok {
		if again, ok := r.askedAgain(next); ok {
			r.asked = append(r.asked, again)
		}
		return
	}
	// The interview may have asked the same by itself.
	waits := slices.ContainsFunc(r.sess.Questions, func(other session.Question) bool { return words(other.Text) == words(q.Text) }) ||
		slices.ContainsFunc(r.sess.Brief.OpenPoints(), func(point string) bool { return words(point) == words(q.Text) })
	limit := interview.QuestionLimit(r.sess)
	switch {
	case waits:
	case limit == 0:
		r.points = append(r.points, q.Text)
		r.notes[session.QuestionID(q.Text)] = session.PointNote{Text: q.Text, Title: q.Title, Recommended: q.Recommended}
		r.sess.Brief.Risks = append(r.sess.Brief.Risks, session.OpenPointMark+q.Text)
		r.sess.NumberStatements(session.NoMessage, nil)
	case len(r.sess.Questions) >= limit:
		return
	default:
		q.ID = fmt.Sprintf("improve-%d", len(r.asked)+1)
		r.questions = append(r.questions, q)
		r.sess.Questions = append(r.sess.Questions, q)
	}
	r.asked = append(r.asked, next)
}

// wasAsked returns the question that was put to the person about the same, see sameQuestion. Without a text it is about a
// finding that asks nothing, which must be exactly the one for which the model asked.
func (r *runner) wasAsked(next session.Asked) (session.Asked, bool) {
	for _, one := range r.asked {
		switch {
		case next.Text == "":
			if one.Place == next.Place && sameFinding(one, next) {
				return one, true
			}
		case words(one.Text) == words(next.Text),
			topPlace(one.Place) == topPlace(next.Place) && sameQuestion(one, next):
			return one, true
		}
	}
	return session.Asked{}, false
}

// isOpen reports whether the question still waits for the person.
func (r *runner) isOpen(one session.Asked) bool {
	return quality.IsOpen(r.sess, one)
}

// topPlace returns R1 for R1.2.
func topPlace(place string) string {
	if parts := requirementPlace.FindStringSubmatch(place); parts != nil {
		return parts[1]
	}
	return place
}

func overlap(a, b string) bool {
	a, b = words(a), words(b)
	return a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a))
}

// words makes texts equal that differ only in case, spaces and signs around words.
func words(s string) string { return quality.Words(s) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
