package tracker

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// doublePlan has a ticket that looks like the issue of oldIssue, and one that waits for it.
func doublePlan() plan.Plan {
	return plan.Plan{
		Epics: []plan.Epic{{Key: "care", Title: "Care", Goal: "Plants live"}},
		Tickets: []plan.Ticket{
			{Key: "chart", Epic: "care", Title: "Draw a chart", Goal: "Somebody sees the growth", After: []string{"export"}},
			{Key: "export", Epic: "care", Title: "Export plants as CSV", Goal: "Open them in a spreadsheet"},
		},
	}
}

func oldIssue(h *hub) *github.Issue {
	return h.add(stranger, "Export plants as CSV", "I want to open them in a spreadsheet")
}

func doubleSession(t *testing.T) Session {
	t.Helper()
	s, _ := newSession(t)
	approve(t, s, doublePlan())
	return s
}

func choose(t *testing.T, s Session, key string, number int, choice string) {
	t.Helper()
	update(t, s, func(x *session.Session) {
		at := slices.IndexFunc(x.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == key })
		x.Doubles[key] = session.Double{Repo: x.Repo, Number: number, Ticket: session.TicketHash(x.Plan.Tickets[at]), Choice: choice}
	})
}

func dryRun(t *testing.T, h *hub, s Session) Result {
	t.Helper()
	result, err := Publish(t.Context(), h, s, true)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// checkSame fails if the dry run does not say what publishing did.
func checkSame(t *testing.T, dry, real Result) {
	t.Helper()
	real.DryRun, real.Created = true, slices.Clone(real.Created)
	for i := range real.Created {
		real.Created[i].Number = 0
	}
	if !reflect.DeepEqual(dry, real) {
		t.Errorf("\ndry  %+v\nreal %+v", dry, real)
	}
}

func bodyOf(t *testing.T, h *hub, s Session, key string) string {
	t.Helper()
	for _, issue := range h.issues {
		if markedKey(s.ID, issue.Body) == key {
			return issue.Body
		}
	}
	t.Fatalf("there is no issue for %s", key)
	return ""
}

func TestDoublesExamples(t *testing.T) {
	files, err := filepath.Glob("testdata/doubles/*.json")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var example struct {
				Want   int            `json:"want"` // number of the issue, 0 for none
				Ticket plan.Ticket    `json:"ticket"`
				Issues []github.Issue `json:"issues"`
			}
			if err := json.Unmarshal(data, &example); err != nil {
				t.Fatal(err)
			}
			kind, _, _ := strings.Cut(name, "-")
			seen[kind]++
			if (kind == "different") != (example.Want == 0) {
				t.Fatalf("the name does not fit to want %d", example.Want)
			}
			example.Ticket.Key = "new"
			p := publisher{
				plan: plan.Plan{Tickets: []plan.Ticket{example.Ticket}}, session: &session.Session{},
				others: example.Issues, found: map[string]*found{}, leftOut: map[string]*found{},
			}
			p.compare()
			got := 0
			if len(p.result.Doubles) == 1 {
				got = p.result.Doubles[0].Number
			}
			if got != example.Want {
				ticket := textOf(example.Ticket.Title, example.Ticket.Goal)
				for _, issue := range example.Issues {
					all := []text{ticket}
					for _, i := range example.Issues {
						all = append(all, textOf(i.Title, goalOf(i.Body)))
					}
					t.Logf("#%d: %.2f", issue.Number, likeness(ticket, textOf(issue.Title, goalOf(issue.Body)), weights(all)))
				}
				t.Errorf("looks like #%d, want #%d", got, example.Want)
			}
		})
	}
	if seen["same"] == 0 || seen["similar"] == 0 || seen["different"] == 0 {
		t.Errorf("examples %v: one kind is missing", seen)
	}
}

func TestDoublesRareWordsCountMore(t *testing.T) {
	ticket := textOf("Export plants list", "")
	common, rare := textOf("Show plants list", ""), textOf("Export plants page", "")
	all := []text{ticket, common, rare, textOf("Sort list", ""), textOf("Filter list", ""), textOf("Print list", "")}
	weigh := weights(all)
	if weigh("export") <= weigh("list") {
		t.Errorf("the rare word counts %.2f, the common one %.2f", weigh("export"), weigh("list"))
	}
	// Both share two of three words with the ticket.
	if r, c := likeness(ticket, rare, weigh), likeness(ticket, common, weigh); r <= c {
		t.Errorf("with the rare word %.2f, with the common one %.2f", r, c)
	}
}

func TestDoublesIgnoreIssuesOfSession(t *testing.T) {
	h := newHub(t)
	s := doubleSession(t)
	publish(t, h, s)
	number := get(t, s).Issues["export"].Number

	// A new ticket says the same as one that is published already, and as one that left the plan. One issue
	// is known by its number only, one by its hidden line only.
	h.issue(number).Body = "a person wrote this"
	update(t, s, func(x *session.Session) { delete(x.Issues, "chart") })
	p := doublePlan()
	again, chart := p.Tickets[1], p.Tickets[0]
	again.Key, chart.Key, chart.After = "again", "chart-again", nil
	p.Tickets = []plan.Ticket{again, chart}
	approve(t, s, p)
	if got := dryRun(t, h, s); len(got.Doubles) != 0 || keys(got.Created) != "again chart-again" {
		t.Errorf("doubles %+v, created %q", got.Doubles, keys(got.Created))
	}

	// The same issue made by another session is one.
	h.add(owner, again.Title, ticketBody("fedcba9876543210", again, nil, nil))
	if got := dryRun(t, h, s).Doubles; len(got) != 1 || got[0].Key != "again" {
		t.Errorf("doubles %+v", got)
	}

	// Everybody can write the hidden line, so it does not hide the issue of somebody else.
	h.add(stranger, chart.Title, chart.Goal+"\n"+marker(s.ID, "chart-again"))
	if got := dryRun(t, h, s).Doubles; len(got) != 2 {
		t.Errorf("doubles %+v", got)
	}
}

func TestDoublesCreatedWithoutChoice(t *testing.T) {
	for _, choice := range []string{"", session.ChoiceCreate, "unknown"} {
		h := newHub(t)
		s := doubleSession(t)
		old := oldIssue(h)
		if choice != "" {
			choose(t, s, "export", old.Number, choice)
		}
		dry := dryRun(t, h, s)
		want := []Double{{Key: "export", Number: old.Number, Title: old.Title, Choice: session.ChoiceCreate}}
		if !reflect.DeepEqual(dry.Doubles, want) {
			t.Errorf("%q: doubles %+v, want %+v", choice, dry.Doubles, want)
		}
		real := publish(t, h, s)
		checkSame(t, dry, real)
		if keys(real.Created) != "care export chart" || strings.Contains(bodyOf(t, h, s, "export"), "Looks like") {
			t.Errorf("%q: created %q", choice, keys(real.Created))
		}
		if got := h.blockedBy[get(t, s).Issues["chart"].Number]; slices.Contains(got, old.ID) {
			t.Errorf("%q: the chart waits for the old issue", choice)
		}
	}
}

func TestDoublesLeftOutWaitsForOldIssue(t *testing.T) {
	for _, state := range []string{"open", "closed"} {
		h := newHub(t)
		s := doubleSession(t)
		p := doublePlan()
		// Two tickets that say the same as the old issue: it is named and linked once.
		twin := p.Tickets[1]
		twin.Key, twin.After = "twin", []string{"export"}
		p.Tickets = append(p.Tickets, twin)
		p.Tickets[0].After = []string{"export", "twin"}
		approve(t, s, p)
		old := oldIssue(h)
		old.State = state
		before := *old
		choose(t, s, "export", old.Number, session.ChoiceLeave)
		choose(t, s, "twin", old.Number, session.ChoiceLeave)

		dry := dryRun(t, h, s)
		real := publish(t, h, s)
		checkSame(t, dry, real)
		if keys(real.Created) != "care chart" || len(real.Doubles) != 2 || real.Doubles[0].Choice != session.ChoiceLeave {
			t.Errorf("%s: created %q, doubles %+v", state, keys(real.Created), real.Doubles)
		}
		if body := bodyOf(t, h, s, "chart"); strings.Count(body, "- #1\n") != 1 || strings.Contains(body, "export") {
			t.Errorf("%s: body %s", state, body)
		}
		sess := get(t, s)
		links, want := h.blockedBy[sess.Issues["chart"].Number], []github.IssueID{old.ID}
		wantLinks := []Link{{From: "chart", To: "#1"}}
		if state == "closed" {
			want, wantLinks = nil, []Link{}
		}
		if !reflect.DeepEqual(links, want) || !reflect.DeepEqual(real.BlockedBy, wantLinks) {
			t.Errorf("%s: waits for %v, named %+v", state, links, real.BlockedBy)
		}
		if _, there := sess.Issues["export"]; there || len(real.SubIssues) != 1 || !reflect.DeepEqual(*old, before) || sess.Stage != session.StagePublished {
			t.Errorf("%s: session %+v, old issue %+v", state, sess.Issues, *old)
		}

		// Once more changes nothing.
		h.writes = nil
		if publish(t, h, s); len(h.writes) != 0 {
			t.Errorf("%s: published again with %v", state, h.writes)
		}
	}
}

// A run that breaks off at any call leaves nothing out twice and creates nothing twice.
func TestDoublesLeftOutAfterBreak(t *testing.T) {
	for n, done := 1, false; !done; n++ {
		h := newHub(t)
		s := doubleSession(t)
		old := oldIssue(h)
		choose(t, s, "export", old.Number, session.ChoiceLeave)
		h.breakAt, h.lost = n, true
		_, err := Publish(t.Context(), h, s, false)
		if done = err == nil; !done && !errors.Is(err, errBreak) {
			t.Fatal(err)
		}
		h.breakAt = 0
		publish(t, h, s)
		if links := h.blockedBy[get(t, s).Issues["chart"].Number]; len(h.issues) != 3 || !reflect.DeepEqual(links, []github.IssueID{old.ID}) {
			t.Errorf("call %d: %d issues, the chart waits for %v", n, len(h.issues), links)
		}
	}
}

func TestDoublesLinkNamesOldIssue(t *testing.T) {
	h := newHub(t)
	s := doubleSession(t)
	old := oldIssue(h)
	choose(t, s, "export", old.Number, session.ChoiceLink)
	dry := dryRun(t, h, s)
	if len(dry.Doubles) != 1 || dry.Doubles[0].Choice != session.ChoiceLink {
		t.Errorf("doubles %+v", dry.Doubles)
	}
	real := publish(t, h, s)
	checkSame(t, dry, real)
	if body := bodyOf(t, h, s, "export"); keys(real.Created) != "care export chart" || !strings.Contains(body, "## Looks like\n\n- #1\n") {
		t.Errorf("created %q, body %s", keys(real.Created), body)
	}
	if got := h.blockedBy[get(t, s).Issues["chart"].Number]; len(got) != 1 || got[0] == old.ID {
		t.Errorf("the chart waits for %v", got)
	}
	// Once more keeps the line.
	h.writes = nil
	if publish(t, h, s); len(h.writes) != 0 {
		t.Errorf("published again with %v", h.writes)
	}
}

func TestDoublesChoiceLapses(t *testing.T) {
	edit := func(change func(*plan.Ticket)) func(*testing.T, *hub, Session) {
		return func(t *testing.T, _ *hub, s Session) {
			p := doublePlan()
			change(&p.Tickets[1])
			approve(t, s, p)
		}
	}
	for _, test := range []struct {
		name   string
		change func(*testing.T, *hub, Session)
		holds  bool
	}{
		{"nothing", func(*testing.T, *hub, Session) {}, true},
		{"build", edit(func(t *plan.Ticket) { t.Build = []string{"more"} }), true},
		{"title", edit(func(t *plan.Ticket) { t.Title += " file" }), false},
		{"goal", edit(func(t *plan.Ticket) { t.Goal += " quickly" }), false},
		{"changed and changed back", func(t *testing.T, h *hub, s Session) {
			edit(func(t *plan.Ticket) { t.Title += " file" })(t, h, s)
			approve(t, s, doublePlan())
		}, false},
		{"repo", func(t *testing.T, _ *hub, s Session) {
			update(t, s, func(x *session.Session) { x.Repo = "octo/other" })
			update(t, s, func(x *session.Session) { x.Repo = testRepo })
		}, false},
		{"old issue is gone", func(_ *testing.T, h *hub, _ Session) { h.issues = h.issues[1:] }, false},
	} {
		for _, choice := range []string{session.ChoiceLeave, session.ChoiceLink} {
			h := newHub(t)
			s := doubleSession(t)
			old := oldIssue(h)
			h.add(stranger, "Something else", "")
			choose(t, s, "export", old.Number, choice)
			test.change(t, h, s)
			dry := dryRun(t, h, s)
			for _, d := range dry.Doubles {
				if (d.Choice == choice) != test.holds {
					t.Errorf("%s, %s: doubles %+v", test.name, choice, dry.Doubles)
				}
			}
			real := publish(t, h, s)
			checkSame(t, dry, real)
			leftOut := test.holds && choice == session.ChoiceLeave
			if created := strings.Contains(keys(real.Created), "export"); created == leftOut {
				t.Errorf("%s, %s: created %q", test.name, choice, keys(real.Created))
			}
			if !leftOut && strings.Contains(bodyOf(t, h, s, "export"), "## Looks like") != test.holds {
				t.Errorf("%s, %s: body %s", test.name, choice, bodyOf(t, h, s, "export"))
			}
		}
	}

	// A file that holds a choice for another repo, such as one that a person edited.
	sess := session.Session{Repo: testRepo, Doubles: map[string]session.Double{"export": {
		Repo: "octo/other", Number: 1, Ticket: session.TicketHash(doublePlan().Tickets[1]), Choice: session.ChoiceLeave,
	}}}
	if _, ok := sess.Double(doublePlan().Tickets[1]); ok {
		t.Error("the choice for another repo holds")
	}
}

func TestGoalOf(t *testing.T) {
	for body, want := range map[string]string{
		"":          "",
		"Only text": "Only text",
		"Intro\r\n\r\n## Goal\r\n\r\nIt works\r\n\r\n## Tests\r\n\r\nmore": "It works",
		"**Goal.** It works\n\n## Build\nmore":                             "It works",
		"Our goal\n\nis more":                                              "Our goal\n\nis more",
		"<!-- a template\nto fill in -->\nText":                            "Text",
		"## Goal\n\nA &lt;b&gt; &amp; c":                                   "A <b> & c",
		strings.Repeat("ä", maxGoal+1):                                     strings.Repeat("ä", maxGoal),
	} {
		if got := goalOf(body); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}
