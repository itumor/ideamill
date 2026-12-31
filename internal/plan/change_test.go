package plan

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// apply applies changes that must fit validPlan, and checks that validPlan itself is not touched.
func apply(t *testing.T, changes ...Change) (Plan, []string) {
	t.Helper()
	p := validPlan()
	got, dropped, err := Apply(p, validInput().InScope, nil, changes)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, validPlan()) {
		t.Errorf("the old plan was changed: %+v", p)
	}
	return got, dropped
}

func ticketKeys(p Plan) []string {
	var keys []string
	for _, t := range p.Tickets {
		keys = append(keys, t.Key)
	}
	return keys
}

// like returns a ticket of validPlan with another key.
func like(i int, key string, after ...string) Ticket {
	t := validPlan().Tickets[i]
	t.Key, t.After = key, after
	return t
}

func TestApplyKeepsKeysOfUnchangedTickets(t *testing.T) {
	changed := like(1, "t-2", "t-1")
	changed.Title = "Another title"
	got, dropped := apply(t,
		Change{Kind: ChangeAdd, Tickets: []Ticket{like(0, "t-4", "t-2")}},
		Change{Kind: ChangeTicket, Key: "t-2", Tickets: []Ticket{changed}},
	)
	old := validPlan()
	want := old
	want.Tickets = []Ticket{old.Tickets[0], changed, old.Tickets[2], like(0, "t-4", "t-2")}
	if !reflect.DeepEqual(got, want) || dropped != nil {
		t.Errorf("got  %+v, dropped %q\nwant %+v", got, dropped, want)
	}

	same, _ := apply(t)
	if Hash(same) != Hash(old) {
		t.Errorf("no change gives another plan: %+v", same)
	}
}

func TestApplySplitKeepsKeyAndWaiters(t *testing.T) {
	waiter := like(2, "t-3", "t-1", "t-2")
	waiter.Title = "Changed too"
	got, _ := apply(t,
		Change{Kind: ChangeSplit, Key: "t-1", Tickets: []Ticket{like(0, "t-1"), like(0, "t-1b", "t-1"), like(0, "t-1c", "t-1")}},
		Change{Kind: ChangeTicket, Key: "t-3", Tickets: []Ticket{waiter}},
		Change{Kind: ChangeAdd, Tickets: []Ticket{like(0, "t-4", "t-1")}},
	)
	if want := []string{"t-1", "t-1b", "t-1c", "t-2", "t-3", "t-4"}; !slices.Equal(ticketKeys(got), want) {
		t.Fatalf("keys %q, want %q", ticketKeys(got), want)
	}
	for i, want := range [][]string{nil, {"t-1"}, {"t-1"}, {"t-1", "t-1b", "t-1c"}, {"t-1", "t-2", "t-1b", "t-1c"}, {"t-1"}} {
		if after := got.Tickets[i].After; !slices.Equal(after, want) {
			t.Errorf("%s waits for %q, want %q", got.Tickets[i].Key, after, want)
		}
	}
	if problems := Check(got, validInput()); len(problems) != 0 {
		t.Errorf("problems %+v", problems)
	}
}

func TestApplyTakeOutCleansAfterAndEmptyEpic(t *testing.T) {
	got, dropped := apply(t, Change{Kind: ChangeTakeOut, Key: "t-1", Drops: []string{"Login"}})
	if after := got.Tickets[1].After; !slices.Equal(ticketKeys(got), []string{"t-2", "t-3"}) || !slices.Equal(after, []string{"t-2"}) {
		t.Errorf("tickets %+v", got.Tickets)
	}
	if len(got.Epics) != 2 || !slices.Equal(dropped, []string{"Login"}) {
		t.Errorf("epics %+v, dropped %q", got.Epics, dropped)
	}

	p := validPlan()
	p.Milestones = append(p.Milestones, Milestone{Key: "m2"}, Milestone{Key: "m3"})
	p.Epics[1].Milestone = "m2"
	p.Epics = append(p.Epics, Epic{Key: "e3", Milestone: "m1"})
	got, _, err := Apply(p, validInput().InScope, nil, []Change{{Kind: ChangeTakeOut, Key: "t-3"}})
	if err != nil {
		t.Fatal(err)
	}
	// e3 and m3 were empty before.
	if want := []Epic{p.Epics[0], p.Epics[2]}; !reflect.DeepEqual(got.Epics, want) {
		t.Errorf("epics %+v, want %+v", got.Epics, want)
	}
	if want := []Milestone{p.Milestones[0], p.Milestones[2]}; !reflect.DeepEqual(got.Milestones, want) {
		t.Errorf("milestones %+v, want %+v", got.Milestones, want)
	}
}

// A person can take over one of two changes that belong together.
func TestApplyPartOfTheChanges(t *testing.T) {
	changed := like(1, "t-2", "t-1", "t-new")
	changed.Covers = []string{"Login", "Logout"}
	got, dropped := apply(t,
		Change{Kind: ChangeTicket, Key: "t-2", Tickets: []Ticket{changed}},
		Change{Kind: ChangeTakeOut, Key: "t-1", Drops: []string{"Login"}},
	)
	if len(got.Tickets[0].After) != 0 {
		t.Errorf("t-2 waits for %q, which are not in the plan", got.Tickets[0].After)
	}
	if len(dropped) != 0 {
		t.Errorf("dropped %q, which a ticket still covers", dropped)
	}
}

func TestApplyRefuses(t *testing.T) {
	one := func(key string) []Ticket { return []Ticket{like(0, key)} }
	for _, tc := range []struct {
		name   string
		change Change
		want   string
	}{
		{"unknown key", Change{Kind: ChangeTicket, Key: "t-9", Tickets: one("t-9")}, `"t-9", which is not in the plan`},
		{"take out an epic", Change{Kind: ChangeTakeOut, Key: "e1"}, `"e1", which is not in the plan`},
		{"split an unknown ticket", Change{Kind: ChangeSplit, Key: "", Tickets: one("a")}, "not in the plan"},
		{"used by a ticket", Change{Kind: ChangeAdd, Tickets: one("t-1")}, "already in use"},
		{"used by an epic", Change{Kind: ChangeAdd, Tickets: one("e1")}, "already in use"},
		{"used by a milestone", Change{Kind: ChangeAdd, Tickets: one("m1")}, "already in use"},
		{"used by an issue", Change{Kind: ChangeAdd, Tickets: one("old")}, "already in use"},
		{"bad key", Change{Kind: ChangeAdd, Tickets: one("T 4")}, "small letters"},
		{"another key", Change{Kind: ChangeTicket, Key: "t-1", Tickets: one("t-4")}, "same key"},
		{"add nothing", Change{Kind: ChangeAdd}, "exactly one"},
		{"add beside a ticket", Change{Kind: ChangeAdd, Key: "t-1", Tickets: one("t-4")}, "names another one"},
		{"take out with a ticket", Change{Kind: ChangeTakeOut, Key: "t-1", Tickets: one("t-1")}, "no ticket"},
		{"one part", Change{Kind: ChangeSplit, Key: "t-1", Tickets: one("t-1")}, "at least two"},
		{"parts without the old key", Change{Kind: ChangeSplit, Key: "t-1", Tickets: append(one("a"), one("b")...)}, "keeps the key"},
		{"part with a used key", Change{Kind: ChangeSplit, Key: "t-1", Tickets: append(one("t-1"), one("t-2")...)}, "already in use"},
		{"unknown kind", Change{Kind: "move", Key: "t-1"}, "unknown kind"},
		{"unknown scope", Change{Kind: ChangeTakeOut, Key: "t-1", Drops: []string{"login"}}, "not in the scope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := Apply(validPlan(), validInput().InScope, []string{"old"}, []Change{tc.change})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %q", err, tc.want)
			}
		})
	}

	twice := []Change{{Kind: ChangeTakeOut, Key: "t-1"}, {Kind: ChangeTicket, Key: "t-1", Tickets: one("t-1")}}
	if _, _, err := Apply(validPlan(), nil, nil, twice); err == nil || !strings.Contains(err.Error(), "more than one change") {
		t.Errorf("two changes of one ticket: %v", err)
	}
	double := validPlan()
	double.Tickets = append(double.Tickets, like(0, "t-1"))
	if _, _, err := Apply(double, nil, nil, twice[:1]); err == nil || !strings.Contains(err.Error(), "2 tickets have this key") {
		t.Errorf("a key that is used twice: %v", err)
	}
}
