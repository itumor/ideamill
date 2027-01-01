package settle

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const better = "For a number above 99 the page shows: Enter a number from 1 to 99."

// corrected returns a session in which Ideamill settled the question by itself, and the correction of the person. The
// answer stands in the ticket list, behind other words of build and as a criterion.
func corrected(t *testing.T) (*session.Session, []Answer) {
	t.Helper()
	sess := sample()
	first := answersTo(Collect(sess))
	ticket := &sess.Plan.Tickets[0]
	ticket.Open = []string{}
	ticket.Build = []string{"The page list. " + reply}
	ticket.Acceptance = append(ticket.Acceptance, reply)
	ticket.Tests = append(ticket.Tests, "Enter 120 and read Too many")
	sess.Brief.Assumptions = []string{"The team is small"}
	Close(sess, first)

	one, ok := Correctable(sess, first[0].ID)
	if !ok || !slices.Equal(one.Tickets, []string{"list"}) {
		t.Fatalf("correctable %t: %+v", ok, one)
	}
	return sess, []Answer{{one, session.Settled{Question: question, Answer: better, By: session.ByPerson}}}
}

func TestCorrectChecksTheTickets(t *testing.T) {
	good := func(x *plan.Ticket) {
		x.Build = []string{"The page list. " + better}
		x.Acceptance[2] = better
		x.Tests[1] = "Enter 120 and read Enter a number from 1 to 99"
	}
	for _, c := range []struct {
		name string
		edit func(*plan.Ticket)
		ok   bool
	}{
		{"the new answer in its place", good, true},
		{"the old answer stays in build", func(x *plan.Ticket) { good(x); x.Build = []string{"The page list. " + reply} }, false},
		{"the old answer stays beside the new one", func(x *plan.Ticket) { good(x); x.Acceptance = append(x.Acceptance, reply) }, false},
		{"the new answer is missing", func(x *plan.Ticket) { good(x); x.Build, x.Acceptance = []string{"The page list"}, x.Acceptance[:2] }, false},
		{"the words around it are lost", func(x *plan.Ticket) { good(x); x.Build = []string{better} }, false},
		{"another criterion is lost", func(x *plan.Ticket) { good(x); x.Acceptance = x.Acceptance[1:] }, false},
		{"a test is lost", func(x *plan.Ticket) { good(x); x.Tests = x.Tests[:1] }, false},
		{"another risk", func(x *plan.Ticket) { good(x); x.Risk = "high" }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess, answers := corrected(t)
			ticket := sess.Plan.Tickets[0]
			ticket.Build, ticket.Acceptance, ticket.Tests = slices.Clone(ticket.Build), slices.Clone(ticket.Acceptance), slices.Clone(ticket.Tests)
			c.edit(&ticket)
			m := &model{answers: []string{changing(t, ticket), changing(t, ticket)}}
			_, err := Write(t.Context(), m, sess, answers)
			if c.ok != (err == nil) || !c.ok && !errors.Is(err, ErrUnfit) {
				t.Fatalf("error %v", err)
			}
			if !strings.Contains(m.requests[0].Prompt, "Old answer: "+reply) {
				t.Error("the model does not get the old answer")
			}
		})
	}
}

func TestCorrectCanRepeatTheOldAnswer(t *testing.T) {
	sess, answers := corrected(t)
	longer := reply + " The number stays in the field."
	answers[0].Answer = longer
	ticket := sess.Plan.Tickets[0]
	ticket.Build, ticket.Acceptance = []string{"The page list. " + longer}, append(slices.Clone(ticket.Acceptance[:2]), longer)
	if _, err := Write(t.Context(), &model{answers: []string{changing(t, ticket)}}, sess, answers); err != nil {
		t.Error(err)
	}
}

// A person can have taken the old answer out of the tickets. The new one has to stand in one of them all the same.
func TestCorrectWithoutTicket(t *testing.T) {
	sess, answers := corrected(t)
	sess.Plan = sample().Plan
	sess.Plan.Tickets[0].Open = []string{}
	one, _ := Correctable(sess, answers[0].ID)
	answers[0].Open = one
	none := `{"changes": []}`
	if _, err := Write(t.Context(), &model{answers: []string{none, none}}, sess, answers); !errors.Is(err, ErrUnfit) {
		t.Errorf("without the answer: %v", err)
	}
	ticket := sess.Plan.Tickets[1]
	ticket.Acceptance = append(slices.Clone(ticket.Acceptance), better)
	if _, err := Write(t.Context(), &model{answers: []string{changing(t, ticket)}}, sess, answers); err != nil {
		t.Error(err)
	}
}

func TestCorrectReplacesWhatIdeamillSettled(t *testing.T) {
	sess, answers := corrected(t)
	Close(sess, answers)
	if got := sess.Settled[answers[0].ID]; got.Answer != better || got.By != session.ByPerson {
		t.Errorf("settled %+v", got)
	}
	if !slices.Equal(sess.Brief.Assumptions, []string{"The team is small"}) {
		t.Errorf("assumptions %q", sess.Brief.Assumptions)
	}
	// What the person decided is no answer of Ideamill any more.
	if _, ok := Correctable(sess, answers[0].ID); ok {
		t.Error("an answer of the person can be corrected")
	}
	if _, ok := Correctable(sess, "unknown"); ok {
		t.Error("an unknown question can be corrected")
	}
}

// The old answer has to go also when the new one is a part of it, and when it is so short that it could stand anywhere.
func TestCorrectLeavesNothingOfTheOldAnswer(t *testing.T) {
	const byDate, byName = "The list is sorted by name, then by date.", "The list is sorted by name."
	for _, c := range []struct {
		name     string
		old, new string
		build    []string
		ok       bool
	}{
		{"shorter, nothing changed", byDate, byName, []string{"The page list. " + byDate}, false},
		{"shorter, both stand there", byDate, byName, []string{"The page list. " + byDate, byName}, false},
		{"shorter, in its place", byDate, byName, []string{"The page list. " + byName}, true},
		{"longer, nothing changed", byName, byDate, []string{"The page list. " + byName}, false},
		{"longer, in its place", byName, byDate, []string{"The page list. " + byDate}, true},
		{"short, both stand there", "No limit.", "At most 50 entries.", []string{"The page list. No limit.", "At most 50 entries."}, false},
		{"short, in its place", "No limit.", "At most 50 entries.", []string{"The page list. At most 50 entries."}, true},
		{"short, the new one repeats it", "No limit.", "No limit for admins.", []string{"The page list. No limit for admins."}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess := sample()
			first := answersTo(Collect(sess))[:1]
			first[0].Answer = c.old
			Close(sess, first)
			sess.Plan.Tickets[0].Open = []string{}
			sess.Plan.Tickets[0].Build = []string{"The page list. " + c.old}
			one, ok := Correctable(sess, first[0].ID)
			if !ok || !slices.Equal(one.Tickets, []string{"list"}) {
				t.Fatalf("correctable %t: %+v", ok, one)
			}
			answers := []Answer{{one, session.Settled{Question: question, Answer: c.new, By: session.ByPerson}}}
			ticket := sess.Plan.Tickets[0]
			ticket.Build = c.build
			m := &model{answers: []string{changing(t, ticket), changing(t, ticket)}}
			_, err := Write(t.Context(), m, sess, answers)
			if c.ok != (err == nil) || !c.ok && !errors.Is(err, ErrUnfit) {
				t.Errorf("error %v", err)
			}
		})
	}
}
