package tracker

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/gitlab/gitlabtest"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// lab returns a GitLab in memory and a session whose test plan is approved for its project.
func lab(t *testing.T) (*gitlabtest.Server, Session, string) {
	t.Helper()
	g := gitlabtest.New(t)
	s, data := newSession(t)
	update(t, s, func(x *session.Session) { x.Repo = g.Repo() })
	return g, s, data
}

// tryLab publishes with a new client, as a new start of the program does.
func tryLab(t *testing.T, g *gitlabtest.Server, s Session, dryRun bool) (Result, error) {
	t.Helper()
	client, err := gitlab.New(gitlabtest.Token, gitlab.WithBaseURL(g.URL), gitlab.WithWritePause(0))
	if err != nil {
		t.Fatal(err)
	}
	return Publish(t.Context(), client, s, dryRun)
}

func publishLab(t *testing.T, g *gitlabtest.Server, s Session) Result {
	t.Helper()
	result, err := tryLab(t, g, s, false)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// broke reports whether err is the answer of a call at which the server broke off.
func broke(err error) bool {
	var e *issue.Error
	return errors.As(err, &e) && e.Status == http.StatusBadGateway
}

// checkLab fails unless every issue, link and label of the plan is there exactly once.
func checkLab(t *testing.T, g *gitlabtest.Server, s Session, p plan.Plan) {
	t.Helper()
	sess := get(t, s)
	if sess.Stage != session.StagePublished {
		t.Errorf("the stage is %s", sess.Stage)
	}
	if want := []string{"epic", LabelTicket}; !reflect.DeepEqual(g.Labels, want) {
		t.Errorf("labels %v, want %v", g.Labels, want)
	}
	if want := len(p.Epics) + len(p.Tickets); len(g.Issues) != want {
		t.Fatalf("%d issues, want %d", len(g.Issues), want)
	}
	at := map[string]*gitlabtest.Issue{}
	for _, i := range g.Issues {
		key := markedKey(s.ID, i.Body)
		if at[key] != nil {
			t.Errorf("%s is there twice", key)
		}
		at[key] = i
		want := session.Issue{Repo: g.Repo(), Number: i.Number, ID: int64(i.Number), Hash: textHash(i.Title, i.Body)}
		if got := sess.Issues[key]; got != want {
			t.Errorf("stored for %q: %+v, want %+v", key, got, want)
		}
	}
	var links [][2]int
	link := func(a, b int) { links = append(links, [2]int{min(a, b), max(a, b)}) }
	for _, e := range p.Epics {
		if i := at[e.Key]; i == nil || i.Title != e.Title || !slices.Equal(i.Labels, []string{"epic"}) {
			t.Fatalf("epic %s: %+v", e.Key, i)
		}
	}
	for _, ticket := range p.Tickets {
		i := at[ticket.Key]
		if i == nil || i.Title != ticket.Title || !slices.Equal(i.Labels, []string{LabelTicket}) {
			t.Fatalf("ticket %s: %+v", ticket.Key, i)
		}
		link(at[ticket.Epic].Number, i.Number)
		for _, key := range unique(ticket.After) {
			link(i.Number, at[key].Number)
			if at[key].Number > i.Number || !strings.Contains(i.Body, fmt.Sprintf("- #%d\n", at[key].Number)) {
				t.Errorf("%s does not name %s, or came first", ticket.Key, key)
			}
		}
	}
	order := func(a, b [2]int) int { return (a[0]-b[0])*1000 + a[1] - b[1] }
	got := slices.Clone(g.Links)
	slices.SortFunc(got, order)
	slices.SortFunc(links, order)
	if !reflect.DeepEqual(got, links) {
		t.Errorf("links %v, want %v", got, links)
	}
}

func TestPublishGitLabResumesAfterEveryCall(t *testing.T) {
	first, changed := testPlan(), testPlan()
	changed.Epics[0].Title = "Epic e1, better"
	changed.Tickets[2].Title = "Ticket t1, better"
	changed.Tickets = append(changed.Tickets, plan.Ticket{Key: "t4", Epic: "e2", Title: "Ticket t4", Goal: "g", After: []string{"t3"}})

	for _, lost := range []bool{false, true} {
		for _, update := range []bool{false, true} { // of a published plan
			name := fmt.Sprintf("lost=%v, update=%v", lost, update)
			begin := func() (*gitlabtest.Server, Session, string, plan.Plan) {
				g, s, data := lab(t)
				if !update {
					return g, s, data, first
				}
				publishLab(t, g, s)
				approve(t, s, changed)
				g.Calls = 0
				return g, s, data, changed
			}
			g, s, _, p := begin()
			publishLab(t, g, s)
			checkLab(t, g, s, p)
			total := g.Calls
			if total < 10 {
				t.Fatalf("%s: only %d calls", name, total)
			}

			for n := 1; n <= total; n++ {
				g, s, data, p := begin()
				g.BreakAt, g.Lost = n, lost
				if _, err := tryLab(t, g, s, false); !broke(err) {
					t.Fatalf("%s, call %d: got %v", name, n, err)
				}
				if g.Calls != n {
					t.Errorf("%s, call %d: %d more calls after the break", name, n, g.Calls-n)
				}
				if stage := get(t, s).Stage; stage != session.StageApproved {
					t.Errorf("%s, call %d: the stage is %s after the break", name, n, stage)
				}
				g.BreakAt = 0
				s = reopen(t, s, data)
				if r := publishLab(t, g, s); len(r.Edited)+len(r.NotLinked)+len(r.Missing) != 0 {
					t.Errorf("%s, call %d: got %+v", name, n, r)
				}
				checkLab(t, g, s, p)

				// Once more changes nothing.
				g.Writes = nil
				publishLab(t, g, s)
				if len(g.Writes) != 0 {
					t.Errorf("%s, call %d: published again with %v", name, n, g.Writes)
				}
				if t.Failed() {
					t.FailNow()
				}
			}

			// A run that breaks off at a later call each time, again and again.
			g, s, data, p := begin()
			for n := 1; ; n++ {
				g.Calls, g.BreakAt, g.Lost = 0, n, lost
				s = reopen(t, s, data)
				_, err := tryLab(t, g, s, false)
				if err == nil {
					break
				}
				if !broke(err) || n > 10*total {
					t.Fatalf("%s, try %d: %v", name, n, err)
				}
			}
			checkLab(t, g, s, p)
		}
	}
}

func TestPublishGitLabDryRunWritesNothing(t *testing.T) {
	g, s, _ := lab(t)
	before := get(t, s)
	dry, err := tryLab(t, g, s, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Writes) != 0 || !reflect.DeepEqual(get(t, s), before) {
		t.Errorf("the dry run wrote %v, or changed the session", g.Writes)
	}
	if keys(dry.Created) != "e1 e2 t1 t2 t3" || len(dry.SubIssues) != 3 || len(dry.BlockedBy) != 3 || !slices.Equal(dry.Labels, []string{"epic", LabelTicket}) {
		t.Errorf("got %+v", dry)
	}
	if real := publishLab(t, g, s); !reflect.DeepEqual(real.SubIssues, dry.SubIssues) || real.Created[0].URL != g.URL+"/"+gitlabtest.Path+"/-/issues/1" {
		t.Errorf("got %+v", real)
	}
}

// Texts of people stay, closed issues get no links, and a ticket that moves gets a link to its new epic.
func TestPublishGitLabChangedPlan(t *testing.T) {
	g, s, _ := lab(t)
	publishLab(t, g, s) // e1 and e2 are 1 and 2, t1 to t3 are 3 to 5
	g.Issues[3].Body = "mine"
	g.Issues[4].State = "closed"
	g.Issues = append(g.Issues, &gitlabtest.Issue{Number: 6, Title: "trap", Body: marker(s.ID, "t9"), State: "opened", Author: 6})
	p := testPlan()
	for i := range p.Tickets {
		p.Tickets[i].Goal = "new goal"
	}
	p.Tickets[2].Epic = "e2"
	p.Tickets = append(p.Tickets, plan.Ticket{Key: "t9", Epic: "e1", Title: "Ticket t9", Goal: "g"})
	approve(t, s, p)
	links := len(g.Links)
	r := publishLab(t, g, s)
	if keys(r.Updated) != "t1" || keys(r.Edited) != "t2" || keys(r.Closed) != "t3" || keys(r.Created) != "t9" || g.Issues[3].Body != "mine" {
		t.Errorf("got %+v", r)
	}
	if len(r.NotLinked) != 0 || len(g.Links) != links+2 || !slices.Contains(g.Links, [2]int{2, 3}) || !slices.Contains(g.Links, [2]int{1, 7}) {
		t.Errorf("links %v, not linked %v", g.Links, r.NotLinked)
	}
}

func TestGitLabTextIsHarmless(t *testing.T) {
	for _, test := range []struct{ name, in, title, body string }{
		{"plain", "Show the list, in 2 seconds (at most)", "Show the list, in 2 seconds (at most)", "Show the list, in 2 seconds (at most)"},
		{"signs alone", "100% & more, 5 $ or #", "100% & more, 5 $ or #", `100% &amp; more, 5 \$ or #`},
		{"quick action", "/close", z + "/close", z + "/close"},
		{"quick action in a later line", "a\n/assign @me", "a /assign @" + z + "me", "a /assign @" + z + "me"},
		{"mention", "ask @all", "ask @" + z + "all", "ask @" + z + "all"},
		{"two signs", "@@a", "@" + z + "@" + z + "a", "@" + z + "@" + z + "a"},
		{"issue", "g/p#1 GL-2 [issue:3]", "g/p#" + z + "1 GL-" + z + "2 [" + z + "issue:3]", "g/p#" + z + "1 GL-" + z + `2 \[` + z + `issue:3\]`},
		{"merge request", "!12", "!" + z + "12", "!" + z + "12"},
		{"epic", "&12", "&" + z + "12", "&amp;" + z + "12"},
		{"label", `~bug ~"two words"`, "~" + z + "bug ~" + z + `"two words"`, `\~` + z + `bug \~` + z + `"two words"`},
		{"milestone", "%v1", "%" + z + "v1", "%" + z + "v1"},
		{"snippet", "$12", "$" + z + "12", `\$` + z + "12"},
		{"address", "https://gitlab.com/g/p/-/issues/1", "https://gitlab.com/g/p/-" + z + "/issues/" + z + "1", "https://gitlab.com/g/p/-" + z + "/issues/" + z + "1"},
		{"old address", "https://gitlab.com/g/p/merge_requests/1", "https://gitlab.com/g/p/merge_requests/" + z + "1", `https://gitlab.com/g/p/merge\_requests/` + z + "1"},
		{"HTML", "<b>", "<b>", "&lt;b&gt;"},
	} {
		if got := gitLab.title(test.in); got != test.title {
			t.Errorf("%s: title %q, want %q", test.name, got, test.title)
		}
		if got := gitLab.markdown(test.in); got != test.body {
			t.Errorf("%s: body %q, want %q", test.name, got, test.body)
		}
	}
	if got := []rune(gitLab.title(strings.Repeat("ä", 300))); len(got) != 255 || got[254] != '…' {
		t.Errorf("a long title has %d characters", len(got))
	}

	// The same bad text in every place of an epic and a ticket.
	for _, bad := range []string{"/close", "\n\n/label ~bug", " \t/title x", "@a #1 !2 &3 ~4 %5 $6"} {
		many := []string{bad, bad}
		bodies := gitLab.ticketBody(testID, plan.Ticket{Key: "t1", Goal: bad, Build: many, Acceptance: many, Tests: many, NotIn: many}, []string{"#12"}, many) + "\n" +
			gitLab.epicBody(testID, plan.Epic{Key: "e1", Goal: bad, Milestone: "m1"}, []plan.Milestone{{Key: "m1", Title: bad, Goal: bad}})
		for _, line := range strings.Split(bodies, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "/") {
				t.Errorf("%q gives the line %q", bad, line)
			}
			if line == "- #12" || strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "<!-- ideamill:") {
				continue // written by us
			}
			line = strings.NewReplacer("&amp;", "&", "&lt;", "", "&gt;", "").Replace(line)
			for at, r := range line {
				if next := line[at+1:]; strings.ContainsRune("@#!&~%$", r) && next != "" && next[0] != ' ' && !strings.HasPrefix(next, z) {
					t.Errorf("%q gives a reference in %q", bad, line)
				}
			}
		}
	}
}

func TestPublishGitLabRefusesBeforeAnyCall(t *testing.T) {
	g, s, _ := lab(t)
	p := testPlan()
	p.Tickets[0].Goal = strings.Repeat("a", 1<<20)
	approve(t, s, p)
	if _, err := tryLab(t, g, s, false); err == nil || !strings.Contains(err.Error(), "longer than GitLab allows") {
		t.Errorf("got %v", err)
	}
	// Issues on GitHub are never mixed with issues on GitLab.
	approve(t, s, testPlan())
	update(t, s, func(x *session.Session) { x.Issues["t1"] = session.Issue{Repo: testRepo, Number: 1, ID: 1} })
	if _, err := tryLab(t, g, s, false); !errors.Is(err, ErrOtherRepo) {
		t.Errorf("got %v, want ErrOtherRepo", err)
	}
	if g.Calls != 0 {
		t.Errorf("%d calls", g.Calls)
	}
}

func TestCheckReleaseRefusesGitLab(t *testing.T) {
	g, s, _ := lab(t)
	publishLab(t, g, s)
	r := asked("t1")
	r.Repo = g.Repo()
	if err := CheckRelease(get(t, s), r); !errors.Is(err, ErrNoProofmill) {
		t.Errorf("got %v, want ErrNoProofmill", err)
	}
}
