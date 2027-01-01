package settle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	question = "What does the page show for a wrong number?"
	reply    = "For a number above 99 the page shows: Too many."
)

// model gives its answers in order and keeps the requests.
type model struct {
	answers  []string
	requests []llm.Request
}

func (m *model) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	m.requests = append(m.requests, r)
	if len(m.answers) == 0 {
		return nil, errors.New("no answer left")
	}
	next := m.answers[0]
	m.answers = m.answers[1:]
	return json.RawMessage(next), nil
}

func sample() *session.Session {
	ticket := func(key string, open ...string) plan.Ticket {
		return plan.Ticket{
			Key: key, Epic: "e", Title: "Show " + key, Goal: "Somebody sees " + key, Build: []string{"The page " + key},
			Acceptance: []string{"The page shows 3 plants", "A long name is refused"}, Tests: []string{"Add 3 plants"},
			NotIn: []string{"An app"}, After: []string{}, Risk: "low", Open: append([]string{}, open...), Covers: []string{"A page"},
		}
	}
	return &session.Session{
		Brief: session.Brief{InScope: []string{"A page"}},
		Plan: &plan.Plan{
			Milestones: []plan.Milestone{{Key: "m", Title: "M", Goal: "G"}}, Epics: []plan.Epic{{Key: "e", Title: "E", Goal: "G", Milestone: "m"}},
			Tickets: []plan.Ticket{ticket("list", question), ticket("mail")},
		},
	}
}

func answersTo(open []Open) []Answer {
	out := []Answer{}
	for _, one := range open {
		out = append(out, Answer{one, session.Settled{Question: one.Text, Answer: reply, By: session.ByIdeamill, Reason: "It helps."}})
	}
	return out
}

func changing(t *testing.T, tickets ...plan.Ticket) string {
	t.Helper()
	changes := []plan.Change{}
	for _, ticket := range tickets {
		changes = append(changes, plan.Change{Kind: plan.ChangeTicket, Key: ticket.Key, Tickets: []plan.Ticket{ticket}, Drops: []string{}, Quote: ticket.Title})
	}
	data, err := json.Marshal(map[string]any{"changes": changes})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWriteChecksTheTickets(t *testing.T) {
	good := func(x *plan.Ticket) { x.Open, x.Build = []string{}, append(x.Build, reply) }
	for _, c := range []struct {
		name string
		edit func(*plan.Ticket)
		ok   bool
	}{
		{"an item of its own", good, true},
		{"at the end of an item", func(x *plan.Ticket) { x.Open, x.Build = []string{}, []string{x.Build[0] + ". " + reply} }, true},
		{"the question stays", func(x *plan.Ticket) { x.Build = append(x.Build, reply) }, false},
		{"no answer", func(x *plan.Ticket) { x.Open = []string{} }, false},
		{"other words", func(x *plan.Ticket) { x.Open, x.Build = []string{}, append(x.Build, "It shows something") }, false},
		{"a criterion is lost", func(x *plan.Ticket) { good(x); x.Acceptance = []string{"The page shows 3 plants", reply} }, false},
		{"a thing to build is lost", func(x *plan.Ticket) { good(x); x.Build = []string{reply} }, false},
		{"another risk", func(x *plan.Ticket) { good(x); x.Risk = "high" }, false},
		{"8 things to build", func(x *plan.Ticket) {
			good(x)
			for i := range 6 {
				x.Build = append(x.Build, fmt.Sprintf("Part %d", i))
			}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess := sample()
			ticket := sess.Plan.Tickets[0]
			ticket.Build, ticket.Acceptance = slices.Clone(ticket.Build), slices.Clone(ticket.Acceptance)
			c.edit(&ticket)
			m := &model{answers: []string{changing(t, ticket), changing(t, ticket)}}
			next, err := Write(t.Context(), m, sess, answersTo(Collect(sess)))
			if c.ok != (err == nil) || !c.ok && !errors.Is(err, ErrUnfit) {
				t.Fatalf("error %v", err)
			}
			if c.ok && len(next.Tickets[0].Open) != 0 {
				t.Errorf("the ticket is %+v", next.Tickets[0])
			}
			if !c.ok && (len(m.requests) != 2 || !strings.Contains(m.requests[1].Prompt, "were refused")) {
				t.Errorf("%d requests: the reasons must go back once", len(m.requests))
			}
			if !slices.Equal(sess.Plan.Tickets[0].Open, []string{question}) {
				t.Error("the session changed")
			}
		})
	}
}

// An open point of the brief has to stand in a ticket, and a ticket that a person edited has to be named.
func TestWriteClosesPointInEditedTicket(t *testing.T) {
	sess := sample()
	sess.Brief.Risks = []string{session.OpenPointMark + question}
	sess.HandEdited = session.KeySet{"list": true}
	ticket := sess.Plan.Tickets[0]
	ticket.Open, ticket.Acceptance = []string{}, append(slices.Clone(ticket.Acceptance), reply)
	answers := answersTo(Collect(sess))
	next, err := Write(t.Context(), &model{answers: []string{changing(t, ticket)}}, sess, answers)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Tickets[0].Open) != 0 || len(sess.Brief.OpenPoints()) != 1 {
		t.Errorf("ticket %+v, points %q", next.Tickets[0], sess.Brief.OpenPoints())
	}
	Close(sess, answers)
	if want := reply + " Why: It helps."; len(sess.Brief.Risks) != 0 || !slices.Equal(sess.Brief.Assumptions, []string{want}) || len(sess.Settled) != 1 {
		t.Errorf("brief %+v, settled %+v", sess.Brief, sess.Settled)
	}
}

// A question of improving that no ticket has needs its answer in one ticket.
func TestWriteAnswerWithoutTicket(t *testing.T) {
	sess := sample()
	sess.Plan.Tickets[0].Open = []string{}
	sess.Brief.Risks = []string{session.OpenPointMark + question}
	sess.Revisions = map[string]session.Revision{"x": {Asked: []session.Asked{{Text: question, Place: "mail"}}}}
	open := Collect(sess)
	if len(open) != 1 || open[0].Person || len(open[0].Tickets) != 0 || !slices.Equal(open[0].near, []string{"mail"}) {
		t.Fatalf("open %+v", open)
	}
	none := `{"changes": []}`
	if _, err := Write(t.Context(), &model{answers: []string{none, none}}, sess, answersTo(open)); !errors.Is(err, ErrUnfit) {
		t.Errorf("without the answer: %v", err)
	}
	ticket := sess.Plan.Tickets[1]
	ticket.Acceptance = append(slices.Clone(ticket.Acceptance), reply)
	if _, err := Write(t.Context(), &model{answers: []string{changing(t, ticket)}}, sess, answersTo(open)); err != nil {
		t.Error(err)
	}
}

func TestCollectLeavesOutWhatTheInterviewAsks(t *testing.T) {
	sess := sample()
	sess.Plan.Tickets[0].Open = []string{" "}
	sess.Questions = []session.Question{{ID: "r1q1", Text: "For whom is it?"}}
	sess.Brief.Risks = []string{session.OpenPointMark + "Who pays?", "It may rain"}
	if open := Collect(sess); len(open) != 0 {
		t.Errorf("open %+v", open)
	}
	// In a ticket too it is an open question, but never one that Ideamill settles.
	sess.Plan.Tickets[0].Open = []string{"For whom is it?"}
	if open := Collect(sess); len(open) != 1 || !open[0].Person {
		t.Errorf("open %+v", open)
	}
}

func TestRecommendWantsPlainWords(t *testing.T) {
	entry := func(number int, who, asks string) string {
		return fmt.Sprintf(`{"answers": [{"number": %d, "for": %q, "question": %q, "answer": %q, "reason": "It helps."}]}`, number, who, asks, reply)
	}
	good := entry(1, "small", question)
	for _, c := range []struct {
		name, answer string
		said         string
		refused      bool
	}{
		{"good", good, "", false},
		{"a number of a requirement", entry(1, "small", "What does R14 show?"), "", true},
		{"a number that the person used", entry(1, "small", "What does R14 show?"), "My room is R14", false},
		{"the name of a field", entry(1, "small", "Is it in in_scope?"), "", true},
		{"no question", entry(1, "small", " "), "", true},
		{"another number", entry(2, "small", question), "", true},
		{"no answer", `{"answers": []}`, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess := sample()
			sess.Messages = []session.Message{{Role: "person", Text: c.said}}
			m := &model{answers: []string{c.answer, good}}
			got, err := Recommend(t.Context(), m, sess, Collect(sess))
			if err != nil || len(got) != 1 || !got[0].Small || got[0].Answer != reply {
				t.Fatalf("got %+v, %v", got, err)
			}
			if refused := len(m.requests) == 2; refused != c.refused {
				t.Errorf("refused %t", refused)
			}
		})
	}
}
