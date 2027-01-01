package settle

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

// ErrUnfit means that the model wrote the answers twice in a way that Go refuses, such as into a ticket that is too large
// then. The plan stays as it is.
var ErrUnfit = errors.New("the answers do not fit into the tickets")

//go:embed write.md
var writeInstruction string

// minWords is how long an answer must be so that a text which stood there before can hold it already. "12" stands in many.
const minWords = 3

// Write returns the plan of the session with the answers in its tickets, all of them or an error. The model changes the
// tickets with makeplan.InstructFully, which refuses new errors of the plan, and Go checks that nothing else changed. What it
// refuses goes back once with the reasons. The session stays as it is.
func Write(ctx context.Context, provider llm.Provider, sess *session.Session, answers []Answer) (plan.Plan, error) {
	if sess.Plan == nil {
		return plan.Plan{}, errors.New("write the answers: the session has no plan")
	}
	// Without these points, because the plan has an error while a point of the brief stands in no ticket.
	own := *sess
	own.Questions, own.Brief.Risks = withoutAnswered(sess, answers)

	instruction := instructionFor(*sess.Plan, answers)
	used := slices.Sorted(maps.Keys(sess.Issues))
	var refused error
	for range 2 {
		text := instruction
		if refused != nil {
			text += "\n\nYour last changes were refused, so nothing of them counts. Do all of it again and correct this:\n" + refused.Error()
		}
		changes, _, err := makeplan.InstructFully(ctx, provider, &own, text)
		if err != nil {
			return plan.Plan{}, fmt.Errorf("write the answers: %w", err)
		}
		if refused = checkChanges(changes); refused != nil {
			continue
		}
		next, _, err := plan.Apply(*sess.Plan, sess.Brief.InScope, used, changes)
		if err != nil {
			return plan.Plan{}, fmt.Errorf("write the answers: %w", err)
		}
		if refused = checkWritten(*sess.Plan, next, answers); refused == nil {
			return next, nil
		}
	}
	return plan.Plan{}, fmt.Errorf("write the answers: %w: %w", ErrUnfit, refused)
}

// Close takes the answered questions out of the interview and the brief of v, and notes the answers in settled. One of
// Ideamill also becomes an assumption of the brief. The plan is not touched.
func Close(v *session.Session, answers []Answer) {
	v.Questions, v.Brief.Risks = withoutAnswered(v, answers)
	if v.Settled == nil {
		v.Settled = map[string]session.Settled{}
	}
	for _, a := range answers {
		v.Settled[a.ID] = a.Settled
		if a.By == session.ByIdeamill {
			if text := assumption(a.Settled); !v.Brief.States(session.KindAssumption, text) {
				v.Brief.Assumptions = append(v.Brief.Assumptions, text)
			}
		}
	}
}

// assumption has the form in which the interview stores one with its reason.
func assumption(s session.Settled) string {
	what := s.Answer
	if !strings.HasSuffix(what, ".") && !strings.HasSuffix(what, "!") && !strings.HasSuffix(what, "?") {
		what += "."
	}
	return what + " Why: " + s.Reason
}

// withoutAnswered returns the questions of the interview and the risks of the brief that are left, as new lists.
func withoutAnswered(sess *session.Session, answers []Answer) ([]session.Question, []string) {
	questions := slices.DeleteFunc(append([]session.Question{}, sess.Questions...), func(q session.Question) bool { return isAnswered(q.Text, answers) })
	risks := slices.DeleteFunc(append([]string{}, sess.Brief.Risks...), func(risk string) bool {
		point, open := strings.CutPrefix(risk, session.OpenPointMark)
		return open && isAnswered(point, answers)
	})
	return questions, risks
}

func isAnswered(text string, answers []Answer) bool {
	id := idOf(text)
	return slices.ContainsFunc(answers, func(a Answer) bool { return a.ID == id })
}

func instructionFor(p plan.Plan, answers []Answer) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(writeInstruction) + "\n")
	title := map[string]string{}
	for _, t := range p.Tickets {
		title[t.Key] = oneLine(t.Title)
		fmt.Fprintf(&b, "\nTicket %s: %s", t.Key, title[t.Key])
	}
	list := func(keys []string) string {
		named := []string{}
		for _, key := range keys {
			named = append(named, fmt.Sprintf("%s (%s)", key, title[key]))
		}
		return strings.Join(named, ", ")
	}
	for i, a := range answers {
		fmt.Fprintf(&b, "\n\nQuestion %d, as it stands in open: %s\nThe same in plain words: %s\nAnswer: %s\n", i+1, a.Text, a.Question, a.Answer)
		switch {
		case len(a.Tickets) > 0:
			b.WriteString("Tickets that have it: " + list(a.Tickets))
		case len(a.near) > 0:
			b.WriteString("No ticket has it. It came up at: " + list(a.near))
		default:
			b.WriteString("No ticket has it.")
		}
	}
	return b.String()
}

// checkChanges refuses every change that is more than another text for a ticket.
func checkChanges(changes []plan.Change) error {
	var broken []error
	for _, c := range changes {
		if c.Kind != plan.ChangeTicket || len(c.Drops) > 0 {
			broken = append(broken, fmt.Errorf("the entry for the ticket %q has the kind %q and drops %d items: only the kind change without drops is allowed", c.Key, c.Kind, len(c.Drops)))
		}
	}
	return errors.Join(broken...)
}

// checkWritten returns what is wrong with the tickets of next, which has the same tickets as old in the same order.
func checkWritten(old, next plan.Plan, answers []Answer) error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }
	written := map[string]bool{} // IDs of the answers that stand in a ticket
	for i, was := range old.Tickets {
		is := next.Tickets[i]
		if was.Epic != is.Epic || was.Title != is.Title || was.Goal != is.Goal || was.Risk != is.Risk ||
			!slices.Equal(was.NotIn, is.NotIn) || !slices.Equal(was.After, is.After) || !slices.Equal(was.Covers, is.Covers) {
			refuse("the ticket %q has another epic, title, goal, risk, not_in, after or covers: copy them word for word", was.Key)
		}
		for _, criterion := range was.Acceptance {
			if !slices.ContainsFunc(is.Acceptance, func(now string) bool { return session.SameText(now, criterion) }) {
				refuse("the ticket %q lost the criterion %q: keep it word for word", was.Key, criterion)
			}
		}
		for _, part := range []struct {
			name    string
			was, is []string
		}{{"build", was.Build, is.Build}, {"tests", was.Tests, is.Tests}} {
			for _, item := range part.was {
				if !slices.ContainsFunc(part.is, func(now string) bool { return says(now, item) }) {
					refuse("the ticket %q lost the words %q in %s: keep them word for word", was.Key, item, part.name)
				}
			}
		}
		// A ticket that was too large before is no reason to leave its questions open.
		if n := countFilled(is.Build); n > readiness.MaxBuild && n > countFilled(was.Build) {
			refuse("the ticket %q has %d things to build, and at most %d are allowed: add the answer to an item that is there", was.Key, n, readiness.MaxBuild)
		}
		if n := countFilled(is.Acceptance); n > readiness.MaxAcceptance && n > countFilled(was.Acceptance) {
			refuse("the ticket %q has %d criteria, and at most %d are allowed: write the answer into build", was.Key, n, readiness.MaxAcceptance)
		}
		left := slices.DeleteFunc(slices.Clone(was.Open), func(text string) bool { return isAnswered(text, answers) })
		if !slices.Equal(left, is.Open) {
			refuse("the ticket %q must have exactly these entries in open: %q", was.Key, left)
		}
		for _, a := range answers {
			if stands(was, is, a.Answer) {
				written[a.ID] = true
			} else if slices.Contains(a.Tickets, was.Key) {
				refuse("the ticket %q does not have the answer %q word for word in build or acceptance", was.Key, a.Answer)
			}
		}
	}
	for _, a := range answers {
		if len(a.Tickets) == 0 && !written[a.ID] {
			refuse("no ticket has the answer %q word for word in build or acceptance", a.Answer)
		}
	}
	return errors.Join(broken...)
}

// stands reports whether the ticket says the answer: in a new text, or in an old one if the answer is long enough.
func stands(was, is plan.Ticket, answer string) bool {
	before := slices.Concat(was.Build, was.Acceptance)
	return slices.ContainsFunc(slices.Concat(is.Build, is.Acceptance), func(item string) bool {
		return says(item, answer) && (!slices.Contains(before, item) || len(strings.Fields(quality.Words(answer))) >= minWords)
	})
}

// says reports whether the words of part stand in text, one after the other.
func says(text, part string) bool {
	return strings.Contains(" "+quality.Words(text)+" ", " "+quality.Words(part)+" ")
}

func countFilled(items []string) int {
	n := 0
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			n++
		}
	}
	return n
}
