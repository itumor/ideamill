package plan

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// validPlan returns a plan without problems for validInput. Every call returns a new one.
func validPlan() Plan {
	ticket := func(key, epic, covers string, after ...string) Ticket {
		return Ticket{
			Key: key, Epic: epic, Title: key, Goal: "It works.",
			Build:      []string{"the thing"},
			Acceptance: []string{"it starts", "it stops"},
			After:      after,
			Covers:     []string{covers},
		}
	}
	return Plan{
		Milestones: []Milestone{{Key: "m1", Title: "First"}},
		Epics:      []Epic{{Key: "e1", Milestone: "m1"}, {Key: "e2", Milestone: "m1"}},
		Tickets: []Ticket{
			ticket("t-1", "e1", "Login"),
			ticket("t-2", "e1", "Logout", "t-1"),
			ticket("t-3", "e2", "Search", "t-1", "t-2"),
		},
	}
}

func validInput() Input {
	return Input{InScope: []string{"Login", "Logout", "Search"}}
}

func TestCheck(t *testing.T) {
	// want holds one entry for each expected problem, in order: its key and parts of its text.
	type want struct {
		key   string
		parts []string
	}
	tests := []struct {
		name   string
		change func(p *Plan, in *Input)
		want   []want
	}{
		{"valid_plan", func(p *Plan, in *Input) {}, nil},
		{"duplicate_key", func(p *Plan, in *Input) {
			p.Milestones = append(p.Milestones, Milestone{Key: "m1"})
			p.Epics = append(p.Epics, Epic{Key: "e1", Milestone: "m1"})
			p.Tickets = append(p.Tickets, p.Tickets[0])
			p.Tickets[1].Key = "e2" // unique among tickets, but not in the plan
			p.Tickets[2].After = nil
		}, []want{
			{"m1", []string{"already in use (milestone)"}},
			{"e1", []string{"already in use (epic)"}},
			{"e2", []string{"already in use (epic)"}},
			{"t-1", []string{"already in use (ticket)"}},
		}},
		{"malformed_key", func(p *Plan, in *Input) {
			p.Milestones[0].Key = "M1"
			p.Epics[0].Milestone, p.Epics[1].Milestone = "M1", "M1"
			p.Epics[1].Key = "e_2"
			p.Tickets[2].Epic = "e_2"
			p.Tickets[1].Key = "t 2"
			p.Tickets[2].After = []string{"t 2"}
			p.Tickets[2].Key = ""
		}, []want{
			{"M1", []string{"small letters"}},
			{"e_2", []string{"small letters"}},
			{"t 2", []string{"small letters"}},
			{"", []string{"ticket number 3", "no key"}},
		}},
		{"epic_without_milestone", func(p *Plan, in *Input) {
			p.Epics[0].Milestone = ""
		}, []want{{"e1", []string{"no milestone"}}}},
		{"epic_with_unknown_milestone", func(p *Plan, in *Input) {
			p.Epics[0].Milestone = "m9"
		}, []want{{"e1", []string{`"m9"`, "does not exist"}}}},
		{"epic_without_ticket", func(p *Plan, in *Input) {
			p.Tickets[2].Epic = "e1"
		}, []want{{"e2", []string{"no ticket"}}}},
		{"ticket_with_unknown_epic", func(p *Plan, in *Input) {
			p.Tickets[0].Epic = "e9"
			p.Tickets[1].Epic = ""
			p.Epics = p.Epics[1:]
		}, []want{
			{"t-1", []string{`"e9"`, "does not exist"}},
			{"t-2", []string{"no epic"}},
		}},
		{"after_unknown_ticket", func(p *Plan, in *Input) {
			p.Tickets[0].After = []string{"t-9", "e1"} // an epic is not a ticket
		}, []want{
			{"t-1", []string{`"t-9"`}},
			{"t-1", []string{`"e1"`}},
		}},
		{"circle_names_every_ticket", func(p *Plan, in *Input) {
			p.Tickets[0].After = []string{"t-3"}
			p.Tickets[1].After = []string{"t-1"}
			p.Tickets[2].After = []string{"t-2"}
			itself, behind := p.Tickets[0], p.Tickets[0]
			itself.Key, itself.After = "t-4", []string{"t-4"}
			behind.Key, behind.After = "t-5", []string{"t-1"} // waits for a circle, is not in it
			p.Tickets = append(p.Tickets, itself, behind)
		}, []want{
			{"t-1", []string{"circle: t-1, t-2, t-3"}},
			{"t-4", []string{"t-4 waits for itself"}},
		}},
		{"ticket_without_goal", func(p *Plan, in *Input) {
			p.Tickets[0].Goal = " "
		}, []want{{"t-1", []string{"no goal"}}}},
		{"ticket_without_build", func(p *Plan, in *Input) {
			p.Tickets[0].Build = nil
			p.Tickets[1].Build = []string{""}
		}, []want{
			{"t-1", []string{"nothing to build"}},
			{"t-2", []string{"nothing to build"}},
		}},
		{"ticket_with_one_acceptance", func(p *Plan, in *Input) {
			p.Tickets[0].Acceptance = []string{"it starts"}
			p.Tickets[1].Acceptance = []string{"it starts", " "}
		}, []want{
			{"t-1", []string{"at least 2", "has 1"}},
			{"t-2", []string{"at least 2", "has 1"}},
		}},
		{"covers_unknown_item", func(p *Plan, in *Input) {
			p.Tickets[0].Covers = []string{"Login", "login"}
		}, []want{{"t-1", []string{`"login"`, "not in the scope"}}}},
		{"scope_item_not_covered", func(p *Plan, in *Input) {
			in.InScope = append(in.InScope, "Export", "Export")
		}, []want{{"", []string{`"Export"`}}}},
		{"all_problems_at_once", func(p *Plan, in *Input) {
			p.Milestones = append(p.Milestones, Milestone{Key: "M2"})
			p.Epics[0].Milestone = ""
			p.Epics = append(p.Epics, Epic{Key: "e3", Milestone: "m9"})
			p.Tickets[0] = Ticket{Key: "t-1", Epic: "e9", After: []string{"t-2", "t-9"}, Covers: []string{"Fax"}}
			p.Tickets = append(p.Tickets, p.Tickets[2])
		}, []want{
			{"M2", []string{"small letters"}},
			{"t-3", []string{"already in use"}},
			{"e1", []string{"no milestone"}},
			{"e3", []string{`"m9"`}},
			{"e3", []string{"no ticket"}},
			{"t-1", []string{`"e9"`}},
			{"t-1", []string{"no goal"}},
			{"t-1", []string{"nothing to build"}},
			{"t-1", []string{"has 0"}},
			{"t-1", []string{`"t-9"`}},
			{"t-1", []string{`"Fax"`}},
			{"t-1", []string{"circle: t-1, t-2"}},
			{"", []string{`"Login"`}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, in := validPlan(), validInput()
			tt.change(&p, &in)
			got := Check(p, in)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d problems, want %d: %+v", len(got), len(tt.want), got)
			}
			for i, w := range tt.want {
				if got[i].Key != w.key {
					t.Errorf("problem %d: got key %q, want %q (%s)", i, got[i].Key, w.key, got[i].Text)
				}
				for _, part := range w.parts {
					if !strings.Contains(got[i].Text, part) {
						t.Errorf("problem %d: %q does not contain %q", i, got[i].Text, part)
					}
				}
			}
			if again := Check(p, in); !slices.Equal(got, again) {
				t.Errorf("a second call differs:\n%+v\n%+v", got, again)
			}
		})
	}
}

func TestCheck200Tickets(t *testing.T) {
	p := Plan{Milestones: []Milestone{{Key: "m"}}, Epics: []Epic{{Key: "e", Milestone: "m"}}}
	var in Input
	for i := range 200 {
		item := fmt.Sprintf("item %d", i)
		in.InScope = append(in.InScope, item)
		ticket := Ticket{
			Key: fmt.Sprintf("t-%d", i), Epic: "e", Goal: "It works.",
			Build: []string{"the thing"}, Acceptance: []string{"it starts", "it stops"}, Covers: []string{item},
		}
		for _, before := range p.Tickets { // the most links that are possible without a circle
			ticket.After = append(ticket.After, before.Key)
		}
		p.Tickets = append(p.Tickets, ticket)
	}

	start := time.Now()
	problems := Check(p, in)
	took := time.Since(start)
	if len(problems) != 0 {
		t.Fatalf("got problems %+v", problems)
	}
	if took >= 100*time.Millisecond {
		t.Errorf("took %s, want less than 100ms", took)
	}
}
