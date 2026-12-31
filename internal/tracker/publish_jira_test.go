package tracker

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
	"github.com/itumor/ideamill/internal/tracker/jira"
	"github.com/itumor/ideamill/internal/tracker/jira/jiratest"
)

// bothJiras runs a test for Cloud and for Data Center.
func bothJiras(t *testing.T, test func(t *testing.T, cloud bool)) {
	t.Run("cloud", func(t *testing.T) { t.Parallel(); test(t, true) })
	t.Run("data-center", func(t *testing.T) { t.Parallel(); test(t, false) })
}

// newJira returns a Jira in memory and a session whose test plan is approved for its project.
func newJira(t *testing.T, cloud bool) (*jiratest.Server, Session, string) {
	t.Helper()
	j := jiratest.New(t, cloud)
	s, data := newSession(t)
	update(t, s, func(x *session.Session) { x.Repo = j.Repo() })
	return j, s, data
}

// tryJira publishes with a new client, as a new start of the program does.
func tryJira(t *testing.T, j *jiratest.Server, s Session, dryRun bool) (Result, error) {
	t.Helper()
	client, err := jira.New(j.Token, jira.WithBaseURL(j.URL), jira.WithWritePause(0))
	if err != nil {
		t.Fatal(err)
	}
	return Publish(t.Context(), client, s, dryRun)
}

func publishJira(t *testing.T, j *jiratest.Server, s Session) Result {
	t.Helper()
	result, err := tryJira(t, j, s, false)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// jiraKey returns the key of the plan that an issue belongs to.
func jiraKey(s Session, i *jiratest.Issue) string {
	hidden, _ := i.Properties["ideamill"].(map[string]any)
	mark, _ := hidden["mark"].(string)
	return markedKey(s.ID, mark)
}

// checkJira fails unless every issue and link of the plan is there exactly once.
func checkJira(t *testing.T, j *jiratest.Server, s Session, p plan.Plan) {
	t.Helper()
	sess := get(t, s)
	if sess.Stage != session.StagePublished {
		t.Errorf("the stage is %s", sess.Stage)
	}
	if want := len(p.Epics) + len(p.Tickets); len(j.Issues) != want {
		t.Fatalf("%d issues, want %d", len(j.Issues), want)
	}
	at := map[string]*jiratest.Issue{}
	for _, i := range j.Issues {
		key := jiraKey(s, i)
		if at[key] != nil {
			t.Errorf("%s is there twice", key)
		}
		at[key] = i
		hidden, _ := i.Properties["ideamill"].(map[string]any)
		want := session.Issue{Repo: j.Repo(), Number: i.Number, ID: int64(i.Number), Hash: fmt.Sprint(hidden["text"])}
		if got := sess.Issues[key]; got != want {
			t.Errorf("stored for %q: %+v, want %+v", key, got, want)
		}
		if i.Status != "new" || strings.Contains(i.Text(), "ideamill:") {
			t.Errorf("%s: %+v", key, i)
		}
	}
	for _, e := range p.Epics {
		if i := at[e.Key]; i == nil || i.Title != e.Title || i.Type != "Epic" || !slices.Equal(i.Labels, []string{LabelEpic}) {
			t.Fatalf("epic %s: %+v", e.Key, i)
		}
	}
	var links [][2]int
	for _, ticket := range p.Tickets {
		i := at[ticket.Key]
		if i == nil || i.Title != ticket.Title || i.Type != "Task" || !slices.Equal(i.Labels, []string{LabelTicket}) {
			t.Fatalf("ticket %s: %+v", ticket.Key, i)
		}
		if want := fmt.Sprintf("SHOP-%d", at[ticket.Epic].Number); i.Epic != want {
			t.Errorf("%s is below %q, want %s", ticket.Key, i.Epic, want)
		}
		for _, key := range unique(ticket.After) {
			links = append(links, [2]int{at[key].Number, i.Number}) // the first blocks the second
			if at[key].Number > i.Number || !strings.Contains(i.Text(), fmt.Sprintf("SHOP-%d", at[key].Number)) {
				t.Errorf("%s does not name %s, or came first", ticket.Key, key)
			}
		}
	}
	order := func(a, b [2]int) int { return (a[0]-b[0])*1000 + a[1] - b[1] }
	got := slices.Clone(j.Links)
	slices.SortFunc(got, order)
	slices.SortFunc(links, order)
	if !reflect.DeepEqual(got, links) {
		t.Errorf("links %v, want %v", got, links)
	}
}

func TestPublishJiraResumesAfterEveryCall(t *testing.T) {
	first, changed := testPlan(), testPlan()
	changed.Epics[0].Title = "Epic e1, better"
	changed.Tickets[2].Title = "Ticket t1, better"
	changed.Tickets = append(changed.Tickets, plan.Ticket{Key: "t4", Epic: "e2", Title: "Ticket t4", Goal: "g", After: []string{"t3"}})

	bothJiras(t, func(t *testing.T, cloud bool) {
		for _, lost := range []bool{false, true} {
			for _, update := range []bool{false, true} { // of a published plan
				name := fmt.Sprintf("lost=%v, update=%v", lost, update)
				begin := func() (*jiratest.Server, Session, string, plan.Plan) {
					j, s, data := newJira(t, cloud)
					if !update {
						return j, s, data, first
					}
					publishJira(t, j, s)
					approve(t, s, changed)
					j.Calls = 0
					return j, s, data, changed
				}
				j, s, _, p := begin()
				publishJira(t, j, s)
				checkJira(t, j, s, p)
				total := j.Calls
				if total < 10 {
					t.Fatalf("%s: only %d calls", name, total)
				}

				for n := 1; n <= total; n++ {
					j, s, data, p := begin()
					j.BreakAt, j.Lost = n, lost
					if _, err := tryJira(t, j, s, false); !broke(err) {
						t.Fatalf("%s, call %d: got %v", name, n, err)
					}
					if j.Calls != n {
						t.Errorf("%s, call %d: %d more calls after the break", name, n, j.Calls-n)
					}
					if stage := get(t, s).Stage; stage != session.StageApproved {
						t.Errorf("%s, call %d: the stage is %s after the break", name, n, stage)
					}
					j.BreakAt = 0
					j.Late = n % 3 // the search does not know the newest issues yet
					s = reopen(t, s, data)
					if r := publishJira(t, j, s); len(r.Edited)+len(r.NotLinked)+len(r.Missing) != 0 {
						t.Errorf("%s, call %d: got %+v", name, n, r)
					}
					checkJira(t, j, s, p)

					// Once more changes nothing.
					j.Late, j.Writes = 0, nil
					publishJira(t, j, s)
					if len(j.Writes) != 0 {
						t.Errorf("%s, call %d: published again with %v", name, n, j.Writes)
					}
					if t.Failed() {
						t.FailNow()
					}
				}
			}
		}
	})
}

func TestPublishJiraNamesRequiredFieldsBeforeAnyWrite(t *testing.T) {
	bothJiras(t, func(t *testing.T, cloud bool) {
		j, s, _ := newJira(t, cloud)
		j.Required = []jiratest.Field{{Type: "Epic", ID: "customfield_1", Name: "Cost centre"}, {Type: "Task", ID: "customfield_2", Name: "Team"}}
		before := get(t, s)
		for _, dryRun := range []bool{true, false} {
			result, err := tryJira(t, j, s, dryRun)
			var missing *issue.FieldsError
			if !errors.As(err, &missing) || len(missing.Fields) != 2 || !strings.Contains(err.Error(), "Cost centre") || !strings.Contains(err.Error(), "Team") {
				t.Errorf("dry run %v: got %v", dryRun, err)
			}
			if len(j.Writes)+len(j.Issues)+len(result.Created) != 0 || !reflect.DeepEqual(get(t, s), before) {
				t.Errorf("dry run %v: wrote %v, or changed the session", dryRun, j.Writes)
			}
		}
		// A field that Jira fills by itself is no reason to stop.
		for i := range j.Required {
			j.Required[i].Default = true
		}
		publishJira(t, j, s)
		checkJira(t, j, s, testPlan())
	})
}

func TestPublishJiraDryRunWritesNothing(t *testing.T) {
	bothJiras(t, func(t *testing.T, cloud bool) {
		j, s, _ := newJira(t, cloud)
		before := get(t, s)
		dry, err := tryJira(t, j, s, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(j.Writes) != 0 || !reflect.DeepEqual(get(t, s), before) {
			t.Errorf("the dry run wrote %v, or changed the session", j.Writes)
		}
		if keys(dry.Created) != "e1 e2 t1 t2 t3" || len(dry.SubIssues) != 3 || len(dry.BlockedBy) != 3 || !slices.Equal(dry.Labels, []string{LabelEpic, LabelTicket}) {
			t.Errorf("got %+v", dry)
		}
		if real := publishJira(t, j, s); !reflect.DeepEqual(real.SubIssues, dry.SubIssues) || real.Created[0].URL != j.URL+"/browse/SHOP-1" {
			t.Errorf("got %+v", real)
		}
	})
}

// Texts of people stay, closed issues get no links, and an epic that a person chose stays.
func TestPublishJiraChangedPlan(t *testing.T) {
	bothJiras(t, func(t *testing.T, cloud bool) {
		j, s, _ := newJira(t, cloud)
		publishJira(t, j, s) // e1 and e2 are 1 and 2, t1 to t3 are 3 to 5
		j.Issues[3].Title = "mine"
		j.Issues[4].Status = "done"
		trap := *j.Issues[2] // everybody can write the property
		trap.Number, trap.Creator, trap.Title = 6, "mallory", "trap"
		trap.Properties = map[string]any{"ideamill": map[string]any{"mark": marker(s.ID, "t9")}}
		j.Issues = append(j.Issues, &trap)
		p := testPlan()
		for i := range p.Tickets {
			p.Tickets[i].Goal = "new goal"
		}
		p.Tickets[1].Epic = "e2"
		p.Tickets = append(p.Tickets, plan.Ticket{Key: "t9", Epic: "e1", Title: "Ticket t9", Goal: "g"})
		approve(t, s, p)
		r := publishJira(t, j, s)
		if keys(r.Updated) != "t1" || keys(r.Edited) != "t2" || keys(r.Closed) != "t3" || keys(r.Created) != "t9" || j.Issues[3].Title != "mine" {
			t.Errorf("got %+v", r)
		}
		if len(r.NotLinked) != 1 || r.NotLinked[0].To != "t2" || !strings.HasSuffix(r.NotLinked[0].Reason, "move it on Jira") || j.Issues[3].Epic != "SHOP-1" {
			t.Errorf("not linked %+v", r.NotLinked)
		}
		if j.Issues[4].Status != "done" || !strings.Contains(j.Issues[2].Text(), "new goal") {
			t.Errorf("%+v", j.Issues[4])
		}
	})
}

// A ticket that was left out for an old issue: the others wait for SHOP-1.
func TestPublishJiraDouble(t *testing.T) {
	bothJiras(t, func(t *testing.T, cloud bool) {
		j, s, _ := newJira(t, cloud)
		var description any = "h2. Goal\n\ngoal of t1"
		if cloud {
			description = nil
		}
		j.Issues = []*jiratest.Issue{{Number: 1, Type: "Task", Title: "Ticket t1", Description: description, Status: "new", Creator: "somebody"}}
		dry, err := tryJira(t, j, s, true)
		if err != nil || !slices.ContainsFunc(dry.Doubles, func(d Double) bool { return d.Key == "t1" && d.Number == 1 && d.URL == j.URL+"/browse/SHOP-1" }) {
			t.Fatalf("got %+v, %v", dry.Doubles, err)
		}
		update(t, s, func(x *session.Session) {
			x.Doubles["t1"] = session.Double{Repo: x.Repo, Number: 1, Ticket: session.TicketHash(x.Plan.Tickets[2]), Choice: session.ChoiceLeave}
		})
		r := publishJira(t, j, s)
		if keys(r.Created) != "e1 e2 t2 t3" || !slices.Contains(r.BlockedBy, Link{From: "t2", To: "SHOP-1"}) || !slices.Contains(j.Links, [2]int{1, 4}) {
			t.Errorf("got %+v, links %v", r, j.Links)
		}
	})
}

func TestJiraText(t *testing.T) {
	for in, want := range map[string]string{
		"run `a_b *c*` in *d*": "run `a_b *c*` in \\*d\\*",
		"one ` alone":          "one \\` alone",
		"- a\n@me #1":          "\\- a @me #1",
	} {
		if got := inJira.markdown(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := []rune(inJira.title(strings.Repeat("ä", 300))); len(got) != 255 {
		t.Errorf("a long title has %d characters", len(got))
	}
}

func TestPublishJiraRefusesBeforeAnyCall(t *testing.T) {
	j, s, _ := newJira(t, true)
	p := testPlan()
	p.Tickets[0].Goal = strings.Repeat("*", jira.MaxText/2+1) // each gets a backslash
	approve(t, s, p)
	if _, err := tryJira(t, j, s, false); err == nil || !strings.Contains(err.Error(), "longer than Jira allows") {
		t.Errorf("got %v", err)
	}
	approve(t, s, testPlan())
	update(t, s, func(x *session.Session) { x.Issues["t1"] = session.Issue{Repo: testRepo, Number: 1, ID: 1} })
	if _, err := tryJira(t, j, s, false); !errors.Is(err, ErrOtherRepo) {
		t.Errorf("got %v, want ErrOtherRepo", err)
	}
	if j.Calls != 0 {
		t.Errorf("%d calls", j.Calls)
	}
}

func TestJiraHasNoProofmillAndNoProgress(t *testing.T) {
	j, s, _ := newJira(t, false)
	publishJira(t, j, s)
	r := asked("t1")
	r.Repo = j.Repo()
	if err := CheckRelease(get(t, s), r); !errors.Is(err, ErrNoProofmill) {
		t.Errorf("got %v, want ErrNoProofmill", err)
	}
	if _, err := Look(t.Context(), nil, s); !errors.Is(err, ErrNotOnGitHub) {
		t.Errorf("got %v, want ErrNotOnGitHub", err)
	}
}
