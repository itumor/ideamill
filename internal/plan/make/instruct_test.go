package make

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// planned returns a session whose plan has no problems: login <- list <- export.
func planned() *session.Session {
	return &session.Session{
		Brief: briefOf("log in", "list receipts", "export as CSV"),
		Plan: &plan.Plan{
			Summary:    "A box for receipts.",
			Milestones: []plan.Milestone{{Key: "m1", Title: "First"}},
			Epics:      []plan.Epic{{Key: "box", Milestone: "m1"}, {Key: "out", Milestone: "m1"}},
			Tickets: []plan.Ticket{
				ticket("login", "box", "log in"), ticket("list", "box", "list receipts", "login"), ticket("export", "out", "export as CSV", "list"),
			},
		},
		Issues: map[string]session.Issue{"old": {Number: 7}},
	}
}

func answerOf(changes ...plan.Change) instructed { return instructed{changes} }

// instruct wants proposals after that many questions, and an untouched session.
func instruct(t *testing.T, sess *session.Session, instruction string, calls int, answers ...any) []plan.Change {
	t.Helper()
	before, _ := json.Marshal(sess)
	model := fake(t, answers...)
	got, err := Instruct(context.Background(), model, sess, instruction)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.requests) != calls {
		t.Errorf("%d questions to the model, want %d", len(model.requests), calls)
	}
	if after, _ := json.Marshal(sess); string(after) != string(before) {
		t.Errorf("the session was changed: %s", after)
	}
	if !strings.Contains(model.requests[0].Prompt, instruction) || strings.Contains(model.requests[0].System, instruction) {
		t.Error("the instruction must be data in the prompt, not a rule")
	}
	return got
}

// refused wants an error after both tries, and that the reason went back to the model.
func refused(t *testing.T, sess *session.Session, instruction, reason string, change plan.Change) {
	t.Helper()
	model := fake(t, answerOf(change), answerOf(change))
	got, err := Instruct(context.Background(), model, sess, instruction)
	if err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("changes %+v, error %v, want %q", got, err, reason)
	}
	if len(model.requests) != 2 || !strings.Contains(model.requests[1].Prompt, reason) {
		t.Errorf("%d questions to the model, want 2 with the reason in the second", len(model.requests))
	}
}

func TestInstructAdd(t *testing.T) {
	add := plan.Change{Kind: plan.ChangeAdd, Tickets: []plan.Ticket{ticket("search", "box", "list receipts", "list")}, Drops: []string{}}
	got := instruct(t, planned(), "Add a search", 1, answerOf(add))
	if !reflect.DeepEqual(got, []plan.Change{add}) {
		t.Errorf("got %+v", got)
	}
	for _, key := range []string{"login", "out", "old"} {
		used := add
		used.Tickets = []plan.Ticket{ticket(key, "box", "list receipts")}
		refused(t, planned(), "Add a search", "already in use", used)
	}
	lost := add
	lost.Tickets = []plan.Ticket{ticket("search", "nowhere", "list receipts", "gone")}
	refused(t, planned(), "Add a search", `waits for "gone"`, lost)
	refused(t, planned(), "Add a search", `the epic "nowhere"`, lost)
}

func TestInstructChange(t *testing.T) {
	changed := ticket("list", "box", "list receipts", "login")
	changed.Goal = "The user sees the newest receipt first"
	same := plan.Change{Kind: plan.ChangeTicket, Key: "login", Tickets: []plan.Ticket{ticket("login", "box", "log in")}}
	got := instruct(t, planned(), "The newest receipt first", 1,
		answerOf(plan.Change{Kind: plan.ChangeTicket, Key: "list", Tickets: []plan.Ticket{changed}}, same))
	if len(got) != 1 || got[0].Key != "list" || !reflect.DeepEqual(got[0].Tickets, []plan.Ticket{changed}) {
		t.Errorf("got %+v, want only the ticket that is different", got)
	}
	changed.Covers = nil
	refused(t, planned(), "The newest receipt first", `no ticket covers "list receipts"`,
		plan.Change{Kind: plan.ChangeTicket, Key: "list", Tickets: []plan.Ticket{changed}})
}

func TestInstructTakeOut(t *testing.T) {
	const instruction = "we do not need export now"
	out := plan.Change{Kind: plan.ChangeTakeOut, Key: "export"}
	dropped := out
	dropped.Drops = []string{"export as CSV"}
	// Without the item in drops nobody could approve the plan, so the first answer goes back.
	got := instruct(t, planned(), instruction, 2, answerOf(out), answerOf(dropped))
	if len(got) != 1 || got[0].Kind != plan.ChangeTakeOut || !slices.Equal(got[0].Drops, dropped.Drops) || got[0].Tickets == nil {
		t.Errorf("got %+v", got)
	}

	still := planned()
	still.Plan.Tickets[1].Covers = append(still.Plan.Tickets[1].Covers, "export as CSV")
	refused(t, still, instruction, "a ticket still covers it", dropped)

	// The open point goes with its only ticket, but not with a new text for that ticket.
	open := planned()
	open.Brief.Risks = []string{session.OpenPointMark + "Who may export?"}
	open.Plan.Tickets[2].Open = []string{"Who may export?"}
	instruct(t, open, instruction, 1, answerOf(dropped))
	refused(t, open, "Export as PDF too", "open point", plan.Change{Kind: plan.ChangeTicket, Key: "export", Tickets: []plan.Ticket{ticket("export", "out", "export as CSV", "list")}})

	one := planned()
	one.Plan.Tickets = one.Plan.Tickets[:1]
	refused(t, one, "Nothing at all", "keep at least one", plan.Change{Kind: plan.ChangeTakeOut, Key: "login"})
}

func TestInstructSplit(t *testing.T) {
	parts := []plan.Ticket{ticket("login", "box", "log in"), ticket("login-reset", "box", "log in", "login")}
	split := plan.Change{Kind: plan.ChangeSplit, Key: "login", Tickets: parts, Quote: "login"}
	got := instruct(t, planned(), "Split the login ticket", 1, answerOf(split))
	if len(got) != 1 || !reflect.DeepEqual(got[0].Tickets, parts) {
		t.Errorf("got %+v", got)
	}
	split.Tickets = []plan.Ticket{ticket("login-a", "box", "log in"), ticket("login-b", "box", "log in")}
	refused(t, planned(), "Split the login ticket", "keeps the key", split)
}

func TestInstructUnknownKeyRefused(t *testing.T) {
	refused(t, planned(), "Change the search", `"search", which is not in the plan`,
		plan.Change{Kind: plan.ChangeTicket, Key: "search", Tickets: []plan.Ticket{ticket("search", "box", "list receipts")}})
	refused(t, planned(), "Take the search out", `"search", which is not in the plan`, plan.Change{Kind: plan.ChangeTakeOut, Key: "search"})
}

// What was wrong before is not the fault of the instruction.
func TestInstructOldProblemStays(t *testing.T) {
	sess := planned()
	sess.Plan.Tickets[0].Goal = ""
	changed := ticket("list", "box", "list receipts", "login")
	changed.Title = "All receipts"
	instruct(t, sess, "Another title for the list", 1, answerOf(plan.Change{Kind: plan.ChangeTicket, Key: "list", Tickets: []plan.Ticket{changed}}))
}

func loginChange(quote string) plan.Change {
	changed := ticket("login", "box", "log in")
	changed.Title = "Log in with a link"
	return plan.Change{Kind: plan.ChangeTicket, Key: "login", Tickets: []plan.Ticket{changed}, Quote: quote}
}

func TestInstructHandEditedStays(t *testing.T) {
	const instruction = "Make the ticket about the list shorter and rename all logins"
	for _, quote := range []string{
		"",                   // not named
		"the login",          // not said
		"the list",           // names another ticket
		"Make the ticket",    // these words name nothing
		"rename all login",   // only a part of a word
		"about the list\nto", // not word for word
	} {
		sess := planned()
		sess.HandEdited = session.KeySet{"login": true}
		refused(t, sess, instruction, "by hand", loginChange(quote))
	}
	sess := planned()
	sess.HandEdited = session.KeySet{"login": true}
	refused(t, sess, "Fewer tickets", "by hand", plan.Change{Kind: plan.ChangeTakeOut, Key: "login"})
	if got := instruct(t, sess, instruction, 2, answerOf(loginChange("")), answerOf()); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
	// Only hand-edited tickets need the quote.
	sess.HandEdited = session.KeySet{"list": true}
	instruct(t, sess, instruction, 1, answerOf(loginChange("")))
}

func TestInstructHandEditedNamed(t *testing.T) {
	for instruction, quote := range map[string]string{
		"The LOGIN goes with a link":            "The LOGIN", // the key
		"Use a link to authenticate the person": "to authenticate the person",
	} {
		sess := planned()
		sess.HandEdited = session.KeySet{"login": true}
		sess.Plan.Tickets[0].Title = "Authenticate" // a word of the title is enough
		if got := instruct(t, sess, instruction, 1, answerOf(loginChange(quote))); len(got) != 1 {
			t.Errorf("%q: got %+v", instruction, got)
		}
	}
}
