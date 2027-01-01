package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

const (
	leaveOut  = "leave out the export"
	whoPays   = "Who pays for the mails?"
	officePay = "The office pays for the mails"
)

// roundWith is quickReady with parts of its own. brief replaces fields of the brief.
func roundWith(t *testing.T, brief map[string]any, more map[string]any) string {
	t.Helper()
	var round map[string]any
	if err := json.Unmarshal([]byte(quickReady), &round); err != nil {
		t.Fatal(err)
	}
	for key, value := range brief {
		round["brief"].(map[string]any)[key] = value
	}
	for key, value := range more {
		round[key] = value
	}
	return text(t, round)
}

// withoutExportRound is the interview after leaveOut: the scope has no export any more, before the plan changes.
func withoutExportRound(t *testing.T) string {
	t.Helper()
	return roundWith(t, map[string]any{"in_scope": []string{reminder}, "out_of_scope": []string{export}},
		map[string]any{"replaced": []session.Replacement{{Old: export, New: "", Quote: leaveOut}}})
}

func exportGone(t *testing.T) string {
	t.Helper()
	gone := withoutExport()
	gone.Drops = []string{}
	return changesAnswer(t, gone)
}

// afterExportPlan is afterPlan for the plan of withExport, whose two epics are worded one after the other.
func afterExportPlan(t *testing.T) []string {
	t.Helper()
	all := criteriaOf(exportPlan())
	return []string{wording(t, all[:4]...), wording(t, all[4:]...), designWithoutCode(t), flaws(t, 0)}
}

// chatWithCard returns a session with the plan of withExport and a card for it.
func chatWithCard(t *testing.T, s *Server) string {
	t.Helper()
	id := withExport(t, s)
	runIs(t, s, id, session.QuickReady)
	change(t, s, id, func(v *session.Session) { v.SetQuickText(quickText) })
	return id
}

func sendChat(t *testing.T, s *Server, id, words string) session.Quick {
	t.Helper()
	answer[session.Quick](t, call(s, "POST", "/api/sessions/"+id+"/quick", text(t, map[string]string{"text": words})), http.StatusAccepted)
	return ended(t, s, id)
}

func latestChange(t *testing.T, s *Server, id string) session.QuickChange {
	t.Helper()
	v := read(t, s, id)
	got, ok := v.LatestQuickChange()
	if !ok {
		t.Fatal("nothing is noted about the message")
	}
	return got
}

func ticketOf(t *testing.T, p plan.Plan, key string) plan.Ticket {
	t.Helper()
	i := slices.IndexFunc(p.Tickets, func(one plan.Ticket) bool { return one.Key == key })
	if i < 0 {
		t.Fatalf("no ticket %q in %+v", key, p.Tickets)
	}
	return p.Tickets[i]
}

func keysOf(list []session.QuickTicket) string {
	keys := []string{}
	for _, one := range list {
		keys = append(keys, one.Key)
	}
	return strings.Join(keys, " ")
}

// listening keeps the prompts that the model gets.
type listening struct {
	llm.Provider
	mu      sync.Mutex
	prompts []string
}

func (l *listening) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	l.mu.Lock()
	l.prompts = append(l.prompts, r.Prompt)
	l.mu.Unlock()
	return l.Provider.Complete(ctx, r)
}

func TestChatLeavesOutTheExport(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	id := chatWithCard(t, s)
	change(t, s, id, func(v *session.Session) { // a ticket that stays covers the export too
		p := *v.Plan
		p.Tickets = slices.Clone(p.Tickets)
		p.Tickets[0].Covers = []string{reminder, export}
		setPlan(v, p)
	})
	model := scripted(s, append([]string{withoutExportRound(t), exportGone(t)}, afterPlan(t, designWithoutCode(t))...)...)
	wantReady(t, sendChat(t, s, id, leaveOut))
	if _, left := model.used(); left != 0 {
		t.Errorf("%d answers left: not every step ran again", left)
	}

	card := report(t, s, id)
	if slices.ContainsFunc(card.Plan.Tickets, func(one plan.Ticket) bool { return one.Key == "export" }) || len(card.Plan.Tickets) != 2 {
		t.Errorf("the new card has %+v", card.Plan.Tickets)
	}
	if len(card.Problems) != 0 {
		t.Errorf("the new card cannot be approved: %+v", card.Problems)
	}
	if v := read(t, s, id); slices.Contains(v.Brief.InScope, export) || v.QuickText["latest"] != leaveOut {
		t.Errorf("brief %+v, text %q", v.Brief, v.QuickText["latest"])
	}
	got := latestChange(t, s, id)
	if !got.Applied || len(got.Removed) != 1 || got.Removed[0] != (session.QuickTicket{Key: "export", Title: "Export"}) || len(got.New)+len(got.Changed) != 0 {
		t.Errorf("noted new %+v, changed %+v, removed %+v", got.New, got.Changed, got.Removed)
	}
	if got.Text != quickText || got.State != session.QuickReady || got.Card == nil || got.Plan == nil || len(got.Plan.Tickets) != 3 {
		t.Errorf("the earlier turn is %+v", got)
	}
}

func TestChatChangeTakesApprovalBack(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	id := chatWithCard(t, s)
	change(t, s, id, func(v *session.Session) { v.Repo = "octo/shop" })
	h := withHub(t, s)
	old := report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, old), http.StatusOK)
	scripted(s, append([]string{withoutExportRound(t), exportGone(t)}, afterPlan(t, designWithoutCode(t))...)...)
	// Another repo would be asked for its files, which is no part of this test.
	change(t, s, id, func(v *session.Session) { v.Repo = "" })
	wantReady(t, sendChat(t, s, id, leaveOut))

	card := report(t, s, id)
	if card.Hash == old || card.Approved || read(t, s, id).Stage != session.StagePlanned {
		t.Errorf("approved %t, stage %q", card.Approved, read(t, s, id).Stage)
	}
	change(t, s, id, func(v *session.Session) { v.Repo = "octo/shop" })
	for _, hash := range []string{old, card.Hash} {
		wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
	}
	wantError(t, approve(s, id, old), http.StatusConflict) // the button of the earlier card, in another window
	if len(h.writes) != 0 {
		t.Errorf("wrote %q", h.writes)
	}
}

func TestChatSettledPointLeavesTheCard(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	id := chatWithCard(t, s)
	change(t, s, id, func(v *session.Session) {
		p := *v.Plan
		p.Tickets = slices.Clone(p.Tickets)
		p.Tickets[0].Open = []string{whoPays}
		p.Tickets[1].Open = []string{whoPays}
		setPlan(v, p)
		v.HandEdited = session.KeySet{"store": true}
		v.Brief.Risks = []string{session.OpenPointMark + whoPays}
	})
	round := roundWith(t, map[string]any{"in_scope": []string{reminder, export}, "decisions": []map[string]string{{"what": "The office pays", "why": "It was said", "said": officePay}}},
		map[string]any{"settled": []map[string]string{{"point": whoPays, "said": officePay}}})
	told := ticketOf(t, *read(t, s, id).Plan, "send") // the model leaves the point in open
	told.Build = append(slices.Clone(told.Build), "The office pays")
	answers := []string{round, changesAnswer(t, plan.Change{Kind: plan.ChangeTicket, Key: "send", Tickets: []plan.Ticket{told}, Drops: []string{}})}
	scripted(s, append(answers, afterExportPlan(t)...)...)
	wantReady(t, sendChat(t, s, id, officePay))

	v := read(t, s, id)
	if points := v.Brief.OpenPoints(); len(points) != 0 {
		t.Errorf("the brief has the open points %q", points)
	}
	for _, one := range v.Plan.Tickets {
		if len(one.Open) != 0 {
			t.Errorf("%s has the open points %q", one.Key, one.Open)
		}
	}
	if !slices.Contains(ticketOf(t, *v.Plan, "send").Build, "The office pays") {
		t.Error("the answer is not in the ticket")
	}
}

func TestChatGoesOnAfterDrop(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	answers := append([]string{quickDrop, quickReady}, planAnswers(t)...)
	scripted(s, append(answers, afterPlan(t, designWithoutCode(t))...)...)
	id := create(t, s, `{"title": "Plants"}`).ID
	startIt(t, s, id, "")
	if run := ended(t, s, id); run.State != session.QuickDropped {
		t.Fatalf("the run ended as %+v", run)
	}
	wantReady(t, sendChat(t, s, id, "The calendar is not read by half of the team"))
	if card := report(t, s, id); len(card.Plan.Tickets) != 2 || len(card.Problems) != 0 {
		t.Errorf("the card is %+v", card)
	}
	if v := read(t, s, id); len(v.Messages) != 4 {
		t.Errorf("messages %+v", v.Messages)
	}
	got := latestChange(t, s, id)
	if got.Text != quickText || got.State != session.QuickDropped || got.Reason != "The calendar does it already." || got.Card != nil || got.Plan != nil {
		t.Errorf("the earlier turn is %+v", got)
	}
}

func TestChatKeepsHandEditedTickets(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	id := chatWithCard(t, s)
	edited := exportPlan()
	edited.Tickets[1].Title = "Keep the plants"
	save(t, s, id, edited)
	mine := ticketOf(t, edited, "store")
	both := roundWith(t, map[string]any{"in_scope": []string{reminder, export}}, nil)
	other := mine
	other.Title = "Store all plants"
	overMine := plan.Change{Kind: plan.ChangeTicket, Key: "store", Tickets: []plan.Ticket{other}, Drops: []string{}}
	later := afterExportPlan(t)

	// The first answer changes the ticket although nobody named it, so the model is asked again.
	scripted(s, append([]string{both, changesAnswer(t, renamed("send", "Send mails"), overMine), changesAnswer(t, renamed("send", "Send mails"))}, later...)...)
	wantReady(t, sendChat(t, s, id, "Use better titles"))
	v := read(t, s, id)
	if text(t, ticketOf(t, *v.Plan, "store")) != text(t, mine) || ticketOf(t, *v.Plan, "send").Title != "Send mails" {
		t.Errorf("the plan is %+v", v.Plan.Tickets)
	}
	if got := latestChange(t, s, id); keysOf(got.Changed) != "send" || !v.HandEdited["store"] {
		t.Errorf("changed %+v, edited by hand %v", got.Changed, v.HandEdited)
	}

	overMine.Quote = "plants ticket"
	scripted(s, append([]string{both, changesAnswer(t, overMine)}, later[2:]...)...)
	wantReady(t, sendChat(t, s, id, "Say in the plants ticket that it is about all of them"))
	if got := ticketOf(t, *read(t, s, id).Plan, "store").Title; got != other.Title {
		t.Errorf("the ticket that was named has the title %q", got)
	}
}

func TestChatChangeResumes(t *testing.T) {
	hushLog(t)
	// cut makes the run look as the file does when the program ends in the plan step.
	cut := func(t *testing.T, s *Server, id, before string) {
		t.Helper()
		change(t, s, id, func(v *session.Session) {
			run, _ := v.LatestQuick()
			at := slices.IndexFunc(run.Steps, func(one session.QuickStep) bool { return one.Name == quickstart.StepPlan })
			run.Steps[at].Ended, run.Steps[at].Says = nil, ""
			for i := at + 1; i < len(run.Steps); i++ {
				run.Steps[i] = session.QuickStep{Name: run.Steps[i].Name}
			}
			run.State, run.Reason, run.Ended = session.QuickRunning, "", nil
			v.SetQuick(run)
			in, _ := v.LatestQuickInput()
			in.Plan = before
			v.SetQuickInput(in)
		})
		s.stopCutOffRuns()
	}

	t.Run("after it was applied", func(t *testing.T) {
		s := fakeServer(t)
		s.cfg.SpecRounds = "0"
		id := chatWithCard(t, s)
		before := report(t, s, id).Hash
		scripted(s, withoutExportRound(t), exportGone(t))
		if run := sendChat(t, s, id, leaveOut); quickstart.First(run) != quickstart.StepRequirements {
			t.Fatalf("the run ended as %+v", run)
		}
		applied := report(t, s, id).Hash
		cut(t, s, id, before)
		// Each question about the plan would take an answer of a later step and so break the run.
		model := scripted(s, afterPlan(t, designWithoutCode(t))...)
		wantReady(t, goOn(t, s, id))
		if calls, left := model.used(); calls != 3 || left != 0 {
			t.Errorf("%d calls, %d answers left", calls, left)
		}
		if got := latestChange(t, s, id); report(t, s, id).Hash != applied || keysOf(got.Removed) != "export" {
			t.Errorf("the plan changed again, removed %+v", got.Removed)
		}
	})

	t.Run("before it was applied", func(t *testing.T) {
		s := fakeServer(t)
		id := chatWithCard(t, s)
		scripted(s, withoutExportRound(t), noUse, noUse, noUse, noUse)
		if run := sendChat(t, s, id, leaveOut); quickstart.First(run) != quickstart.StepPlan {
			t.Fatalf("the run ended as %+v", run)
		}
		if got := latestChange(t, s, id); got.Applied || len(read(t, s, id).Plan.Tickets) != 3 {
			t.Errorf("a change that failed is noted as %+v", got)
		}
		edited := exportPlan() // a person saves the plan meanwhile, and the message counts all the same
		edited.Tickets[1].Title = "Keep the plants"
		save(t, s, id, edited)
		scripted(s, append([]string{exportGone(t)}, afterPlan(t, designWithoutCode(t))...)...)
		wantReady(t, goOn(t, s, id))
		p := *read(t, s, id).Plan
		if len(p.Tickets) != 2 || ticketOf(t, p, "store").Title != "Keep the plants" {
			t.Errorf("the plan is %+v", p.Tickets)
		}
	})
}

// The interview knows a message whose run ended before the plan, so the next message must bring it along.
func TestChatNextMessageBringsTheLostOne(t *testing.T) {
	hushLog(t)
	for _, known := range []bool{true, false} { // whether the interview had its answer
		s := fakeServer(t)
		id := chatWithCard(t, s)
		if known {
			scripted(s, withoutExportRound(t), noUse, noUse, noUse, noUse)
		} else {
			scripted(s)
		}
		sendChat(t, s, id, leaveOut)
		const next = "And be quick"
		brief := read(t, s, id).Brief
		round := roundWith(t, map[string]any{"in_scope": brief.InScope, "out_of_scope": brief.OutOfScope}, nil)
		heard := &listening{Provider: scripted(s, append([]string{round, exportGone(t)}, afterPlan(t, designWithoutCode(t))...)...)}
		s.provider = heard
		sendChat(t, s, id, next)
		var asked struct {
			Instruction string `json:"instruction"`
		}
		if err := json.Unmarshal([]byte(heard.prompts[1]), &asked); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(asked.Instruction, leaveOut) != known || !strings.HasSuffix(asked.Instruction, next) {
			t.Errorf("known %t: the instruction is %q", known, asked.Instruction)
		}
	}
}

// The interview words the scope anew before the plan changes. That must not leave errors in the plan.
func TestChatRewordedScopeStaysCovered(t *testing.T) {
	hushLog(t)
	const tuesday, said = "One reminder each Tuesday", "Make it Tuesday"
	s := fakeServer(t)
	id := chatWithCard(t, s)
	round := roundWith(t, map[string]any{"in_scope": []string{tuesday, export}},
		map[string]any{"replaced": []session.Replacement{{Old: reminder, New: tuesday, Quote: said}}})
	nothing := text(t, map[string]any{"changes": []any{}, "left_out": []map[string]string{{"wish": said, "why": "No ticket names a day."}}})
	scripted(s, append([]string{round, nothing}, afterExportPlan(t)...)...)
	wantReady(t, sendChat(t, s, id, said))
	if card := report(t, s, id); len(card.Problems) != 0 || !slices.Equal(ticketOf(t, card.Plan, "store").Covers, []string{tuesday}) {
		t.Errorf("problems %+v, tickets %+v", card.Problems, card.Plan.Tickets)
	}
	got := latestChange(t, s, id)
	if !got.Applied || len(got.New)+len(got.Changed)+len(got.Removed) != 0 || len(got.LeftOut) != 1 || got.LeftOut[0].Wish != said {
		t.Errorf("noted %+v", got)
	}
}
