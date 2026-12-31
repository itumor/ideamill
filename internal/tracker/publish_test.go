package tracker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const testRepo = "octo/demo"

var (
	owner    = github.User{ID: 5, Login: "octocat"}
	stranger = github.User{ID: 6, Login: "mallory"}
	errBreak = errors.New("broken off")
)

// hub is a GitHub in memory. Like the real one it refuses a link that is there already.
type hub struct {
	t         *testing.T
	issues    []*github.Issue
	labels    []string
	subIssues map[int][]github.IssueID // parent -> children
	blockedBy map[int][]github.IssueID

	calls  int
	writes []string
	// breakAt is the number of the call that fails, 0 for none. With lost the call takes effect before it fails.
	breakAt int
	lost    bool
	before  func(call string) // runs before a call takes effect
}

func newHub(t *testing.T) *hub {
	return &hub{t: t, subIssues: map[int][]github.IssueID{}, blockedBy: map[int][]github.IssueID{}}
}

// call runs one call of the API.
func (h *hub) call(ctx context.Context, repo, name string, write bool, effect func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if repo != testRepo {
		h.t.Errorf("%s goes to the repo %q", name, repo)
	}
	h.calls++
	breaks := h.calls == h.breakAt
	if breaks && !h.lost {
		return errBreak
	}
	if h.before != nil {
		h.before(name)
	}
	if write {
		h.writes = append(h.writes, name)
	}
	if err := effect(); err != nil {
		return err
	}
	if breaks {
		return errBreak
	}
	return nil
}

func refused(message string) error { return &github.Error{Status: 422, Message: message} }

func (h *hub) issue(number int) *github.Issue {
	for _, issue := range h.issues {
		if issue.Number == number {
			return issue
		}
	}
	h.t.Fatalf("there is no issue %d", number)
	return nil
}

func (h *hub) add(author github.User, title, body string, labels ...string) *github.Issue {
	n := 1
	if len(h.issues) > 0 {
		n = h.issues[len(h.issues)-1].Number + 1
	}
	issue := &github.Issue{ID: github.IssueID(1000 + n), Number: n, Title: title, Body: body, State: "open", User: author}
	for _, label := range labels {
		issue.Labels = append(issue.Labels, github.Label{Name: label})
	}
	h.issues = append(h.issues, issue)
	return issue
}

func (h *hub) byID(ids []github.IssueID) []github.Issue {
	var out []github.Issue
	for _, issue := range h.issues {
		if slices.Contains(ids, issue.ID) {
			out = append(out, *issue)
		}
	}
	return out
}

func (h *hub) Viewer(ctx context.Context) (github.User, error) {
	return owner, h.call(ctx, testRepo, "viewer", false, func() error { return nil })
}

func (h *hub) ListIssues(ctx context.Context, repo string) (out []github.Issue, err error) {
	err = h.call(ctx, repo, "list", false, func() error {
		for _, issue := range h.issues {
			out = append(out, *issue)
		}
		return nil
	})
	return out, err
}

func (h *hub) GetIssue(ctx context.Context, repo string, number int) (out github.Issue, err error) {
	err = h.call(ctx, repo, fmt.Sprintf("get %d", number), false, func() error { out = *h.issue(number); return nil })
	return out, err
}

func (h *hub) CreateLabel(ctx context.Context, repo string, label github.Label) error {
	return h.call(ctx, repo, "label "+label.Name, true, func() error {
		if !slices.Contains(h.labels, label.Name) { // the client takes "already exists" as a success
			h.labels = append(h.labels, label.Name)
		}
		return nil
	})
}

func (h *hub) CreateIssue(ctx context.Context, repo string, in github.NewIssue) (out github.Issue, err error) {
	err = h.call(ctx, repo, "create "+in.Title, true, func() error {
		out = *h.add(owner, in.Title, in.Body, in.Labels...)
		return nil
	})
	if err != nil {
		return github.Issue{}, err
	}
	return out, nil
}

func (h *hub) EditIssue(ctx context.Context, repo string, number int, change github.IssueChange) (out github.Issue, err error) {
	err = h.call(ctx, repo, fmt.Sprintf("edit %d", number), true, func() error {
		issue := h.issue(number)
		issue.Title, issue.Body = *change.Title, *change.Body
		if change.State != nil {
			h.t.Error("the state of an issue was changed")
		}
		out = *issue
		return nil
	})
	return out, err
}

func (h *hub) ListSubIssues(ctx context.Context, repo string, number int) (out []github.Issue, err error) {
	err = h.call(ctx, repo, "list sub-issues", false, func() error { out = h.byID(h.subIssues[number]); return nil })
	return out, err
}

func (h *hub) AddSubIssue(ctx context.Context, repo string, parent int, child github.IssueID) error {
	return h.call(ctx, repo, fmt.Sprintf("sub-issue %d %d", parent, child), true, func() error {
		for _, children := range h.subIssues {
			if slices.Contains(children, child) {
				return refused("Issue may only have one parent")
			}
		}
		h.subIssues[parent] = append(h.subIssues[parent], child)
		return nil
	})
}

func (h *hub) ListBlockedBy(ctx context.Context, repo string, number int) (out []github.Issue, err error) {
	err = h.call(ctx, repo, "list blocked by", false, func() error { out = h.byID(h.blockedBy[number]); return nil })
	return out, err
}

func (h *hub) AddBlockedBy(ctx context.Context, repo string, number int, blocker github.IssueID) error {
	return h.call(ctx, repo, fmt.Sprintf("blocked by %d %d", number, blocker), true, func() error {
		if slices.Contains(h.blockedBy[number], blocker) {
			return refused("already taken")
		}
		h.blockedBy[number] = append(h.blockedBy[number], blocker)
		return nil
	})
}

// testPlan has the ticket that waits before the one it waits for.
func testPlan() plan.Plan {
	ticket := func(key, epic string, after ...string) plan.Ticket {
		return plan.Ticket{Key: key, Epic: epic, Title: "Ticket " + key, Goal: "goal of " + key,
			Build: []string{"build"}, Acceptance: []string{"one", "two"}, After: after}
	}
	return plan.Plan{
		Milestones: []plan.Milestone{{Key: "m1", Title: "First", Goal: "it runs"}},
		Epics: []plan.Epic{
			{Key: "e1", Title: "Epic e1", Goal: "goal", Milestone: "m1"},
			{Key: "e2", Title: "Epic e2", Goal: "goal", Milestone: "m1"},
		},
		Tickets: []plan.Ticket{ticket("t3", "e2", "t1", "t2", "t1"), ticket("t2", "e1", "t1"), ticket("t1", "e1")},
	}
}

func newSession(t *testing.T) (s Session, data string) {
	t.Helper()
	data = t.TempDir()
	store, err := session.NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.Create("Ideas", "guided", testRepo)
	if err != nil {
		t.Fatal(err)
	}
	s = Session{Store: store, ID: sess.ID}
	update(t, s, func(x *session.Session) { x.Brief.Assumptions = []string{"one user"} })
	approve(t, s, testPlan())
	return s, data
}

func update(t *testing.T, s Session, change func(*session.Session)) {
	t.Helper()
	if _, err := s.Store.Update(s.ID, func(x *session.Session) error { change(x); return nil }); err != nil {
		t.Fatal(err)
	}
}

func approve(t *testing.T, s Session, p plan.Plan) {
	t.Helper()
	update(t, s, func(x *session.Session) {
		x.Plan, x.Stage = &p, session.StageApproved
		x.Approvals[plan.Hash(p)] = time.Now()
	})
}

func get(t *testing.T, s Session) *session.Session {
	t.Helper()
	sess, err := s.Store.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// reopen is what a restart of the program does.
func reopen(t *testing.T, s Session, data string) Session {
	t.Helper()
	store, err := session.NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	return Session{Store: store, ID: s.ID}
}

func publish(t *testing.T, h *hub, s Session) Result {
	t.Helper()
	result, err := Publish(t.Context(), h, s, false)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func keys(items []Item) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Key)
	}
	return strings.Join(out, " ")
}

// checkPublished fails unless every issue, link and label of the plan is there exactly once.
func checkPublished(t *testing.T, h *hub, s Session, p plan.Plan) {
	t.Helper()
	sess := get(t, s)
	if sess.Stage != session.StagePublished {
		t.Errorf("the stage is %s", sess.Stage)
	}
	if want := []string{LabelEpic, LabelTicket}; !reflect.DeepEqual(h.labels, want) {
		t.Errorf("labels %v, want %v", h.labels, want)
	}
	if want := len(p.Epics) + len(p.Tickets); len(h.issues) != want {
		t.Fatalf("%d issues, want %d", len(h.issues), want)
	}
	at := map[string]*github.Issue{}
	for _, issue := range h.issues {
		key := markedKey(s.ID, issue.Body)
		if at[key] != nil {
			t.Errorf("%s is there twice", key)
		}
		at[key] = issue
		want := session.Issue{Repo: testRepo, Number: issue.Number, ID: int64(issue.ID), Hash: textHash(issue.Title, issue.Body)}
		if got := sess.Issues[key]; got != want {
			t.Errorf("stored for %q: %+v, want %+v", key, got, want)
		}
	}
	id := func(key string) github.IssueID { return at[key].ID }
	subIssues, blockedBy := map[int][]github.IssueID{}, map[int][]github.IssueID{}
	for _, e := range p.Epics {
		if at[e.Key] == nil || at[e.Key].Title != e.Title || at[e.Key].Labels[0].Name != LabelEpic {
			t.Fatalf("epic %s: %+v", e.Key, at[e.Key])
		}
	}
	for _, ticket := range p.Tickets {
		issue := at[ticket.Key]
		if issue == nil || issue.Title != ticket.Title || issue.Labels[0].Name != LabelTicket {
			t.Fatalf("ticket %s: %+v", ticket.Key, issue)
		}
		epic := at[ticket.Epic].Number
		subIssues[epic] = append(subIssues[epic], id(ticket.Key))
		for _, key := range unique(ticket.After) {
			blockedBy[issue.Number] = append(blockedBy[issue.Number], id(key))
			if at[key].Number > issue.Number || !strings.Contains(issue.Body, fmt.Sprintf("- #%d\n", at[key].Number)) {
				t.Errorf("%s does not name %s, or came first", ticket.Key, key)
			}
		}
	}
	for name, links := range map[string][2]map[int][]github.IssueID{
		"sub-issues": {h.subIssues, subIssues}, "blocked by": {h.blockedBy, blockedBy},
	} {
		if !reflect.DeepEqual(links[0], links[1]) {
			t.Errorf("%s: %v, want %v", name, links[0], links[1])
		}
	}
}

func TestPublishResumesAfterEveryCall(t *testing.T) {
	first, changed := testPlan(), testPlan()
	changed.Epics[0].Title = "Epic e1, better"
	changed.Tickets[2].Title = "Ticket t1, better"
	changed.Tickets = append(changed.Tickets, plan.Ticket{Key: "t4", Epic: "e2", Title: "Ticket t4", Goal: "g", After: []string{"t3"}})

	for _, lost := range []bool{false, true} {
		for _, update := range []bool{false, true} { // of a published plan
			name := fmt.Sprintf("lost=%v, update=%v", lost, update)
			// begin returns a session whose plan is not on GitHub yet.
			begin := func() (*hub, Session, string, plan.Plan) {
				h := newHub(t)
				s, data := newSession(t)
				if !update {
					return h, s, data, first
				}
				publish(t, h, s)
				approve(t, s, changed)
				h.calls = 0
				return h, s, data, changed
			}
			h, s, _, p := begin()
			publish(t, h, s)
			checkPublished(t, h, s, p)
			total := h.calls
			if total < 10 {
				t.Fatalf("%s: only %d calls", name, total)
			}

			for n := 1; n <= total; n++ {
				h, s, data, p := begin()
				h.breakAt, h.lost = n, lost
				if _, err := Publish(t.Context(), h, s, false); !errors.Is(err, errBreak) {
					t.Fatalf("%s, call %d: got %v", name, n, err)
				}
				if h.calls != n {
					t.Errorf("%s, call %d: %d more calls after the break", name, n, h.calls-n)
				}
				if stage := get(t, s).Stage; stage != session.StageApproved {
					t.Errorf("%s, call %d: the stage is %s after the break", name, n, stage)
				}
				h.breakAt = 0
				s = reopen(t, s, data)
				if r := publish(t, h, s); len(r.Edited)+len(r.NotLinked)+len(r.Missing) != 0 {
					t.Errorf("%s, call %d: got %+v", name, n, r)
				}
				checkPublished(t, h, s, p)

				// Once more changes nothing.
				h.writes = nil
				publish(t, h, s)
				if len(h.writes) != 0 {
					t.Errorf("%s, call %d: published again with %v", name, n, h.writes)
				}
				if t.Failed() {
					t.FailNow()
				}
			}

			// A run that breaks off at a later call each time, again and again.
			h, s, data, p := begin()
			for n := 1; ; n++ {
				h.calls, h.breakAt, h.lost = 0, n, lost
				s = reopen(t, s, data)
				_, err := Publish(t.Context(), h, s, false)
				if err == nil {
					break
				}
				if !errors.Is(err, errBreak) || n > 10*total {
					t.Fatalf("%s, try %d: %v", name, n, err)
				}
			}
			checkPublished(t, h, s, p)
		}
	}
}

func TestPublishNeedsFittingApproval(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*session.Session)
		want   error // nil for any error
	}{
		{"no plan", func(x *session.Session) { x.Plan = nil }, ErrNotApproved},
		{"still planned", func(x *session.Session) { x.Stage = session.StagePlanned }, ErrNotApproved},
		{"interview", func(x *session.Session) { x.Stage = session.StageInterview }, ErrNotApproved},
		{"no approval", func(x *session.Session) { x.Approvals = nil }, ErrNotApproved},
		{"other plan", func(x *session.Session) { x.Plan.Tickets[0].Goal = "changed" }, ErrNotApproved},
		{"other plan after publishing", func(x *session.Session) {
			x.Stage, x.Plan.Tickets[0].Goal = session.StagePublished, "changed"
		}, ErrNotApproved},
		{"other repo", func(x *session.Session) {
			x.Issues = map[string]session.Issue{"t1": {Repo: "octo/other", Number: 1, ID: 1}}
		}, ErrOtherRepo},
		{"no repo", func(x *session.Session) { x.Repo = "" }, nil},
		{"key used twice", func(x *session.Session) {
			x.Plan.Tickets[2].Key = "e1"
			x.Plan.Tickets = x.Plan.Tickets[2:]
			x.Approvals[plan.Hash(*x.Plan)] = time.Now()
		}, nil},
		{"key that ends the comment", func(x *session.Session) {
			x.Plan.Epics[1].Key = "e2 -->"
			x.Approvals[plan.Hash(*x.Plan)] = time.Now()
		}, nil},
		{"text too long", func(x *session.Session) {
			x.Plan.Tickets[0].Goal = strings.Repeat("a", maxBody)
			x.Approvals[plan.Hash(*x.Plan)] = time.Now()
		}, nil},
	} {
		for _, dryRun := range []bool{false, true} {
			h := newHub(t)
			s, _ := newSession(t)
			update(t, s, test.change)
			_, err := Publish(t.Context(), h, s, dryRun)
			if err == nil || test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("%s: got %v, want %v", test.name, err, test.want)
			}
			if h.calls != 0 {
				t.Errorf("%s: %d calls", test.name, h.calls)
			}
		}
	}
}

func TestPublishChangedPlan(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	publish(t, h, s)
	number := map[string]int{}
	for key, issue := range get(t, s).Issues {
		number[key] = issue.Number
	}

	// People edit the body of t2 and the title of e2, and close e1. The page saves t1 with other line endings.
	t1, t2, e2, e1 := h.issue(number["t1"]), h.issue(number["t2"]), h.issue(number["e2"]), h.issue(number["e1"])
	t1.Body = strings.ReplaceAll(t1.Body, "\n", "\r\n")
	t2.Body = "My words\n" + t2.Body
	e2.Title = "My title"
	e1.State = "closed"
	before := []github.Issue{*t2, *e2, *e1}

	p := testPlan()
	for i := range p.Epics {
		p.Epics[i].Goal = "new goal"
	}
	for i := range p.Tickets {
		p.Tickets[i].Goal = "new goal"
	}
	p.Tickets = append(p.Tickets, plan.Ticket{Key: "t5", Epic: "e1", Title: "Ticket t5", Goal: "g"})
	approve(t, s, p)
	h.writes = nil
	r := publish(t, h, s)

	if keys(r.Updated) != "t1 t3" || keys(r.Edited) != "e2 t2" || keys(r.Closed) != "e1" || keys(r.Created) != "t5" {
		t.Errorf("updated %q, edited %q, closed %q, created %q", keys(r.Updated), keys(r.Edited), keys(r.Closed), keys(r.Created))
	}
	if after := []github.Issue{*t2, *e2, *e1}; !reflect.DeepEqual(after, before) {
		t.Errorf("issues that must stay were changed: %+v", after)
	}
	if !strings.Contains(t1.Body, "new goal") || !strings.Contains(h.issue(number["t3"]).Body, "new goal") {
		t.Error("the open issues have the old text")
	}
	if len(h.subIssues[number["e1"]]) != 2 {
		t.Errorf("the closed epic has the sub-issues %v", h.subIssues[number["e1"]])
	}
	if len(h.issues) != 6 || get(t, s).Stage != session.StagePublished {
		t.Errorf("%d issues, stage %s", len(h.issues), get(t, s).Stage)
	}

	// t2 leaves the plan, t5 goes to another epic, and somebody deleted t1.
	e1.State = "open"
	h.subIssues[number["e1"]] = append(h.subIssues[number["e1"]], h.issues[5].ID)
	h.issues = slices.DeleteFunc(h.issues, func(i *github.Issue) bool { return i == t1 })
	p.Tickets = []plan.Ticket{p.Tickets[2], p.Tickets[3]}
	p.Tickets[1].Epic = "e2"
	approve(t, s, p)
	r = publish(t, h, s)
	if keys(r.Dropped) != "t3 t2" && keys(r.Dropped) != "t2 t3" || keys(r.Missing) != "t1" || len(r.Created) != 0 {
		t.Errorf("dropped %q, missing %q, created %q", keys(r.Dropped), keys(r.Missing), keys(r.Created))
	}
	if len(r.NotLinked) != 1 || r.NotLinked[0].To != "t5" || !strings.Contains(r.NotLinked[0].Reason, "e1") {
		t.Errorf("not linked: %+v", r.NotLinked)
	}
	if len(h.issues) != 5 {
		t.Errorf("%d issues", len(h.issues))
	}
}

// A person edits an issue after Publish read the list.
func TestPublishSeesEditDuringRun(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	publish(t, h, s)
	p := testPlan()
	p.Epics[1].Goal = "new goal"
	approve(t, s, p)
	h.before = func(call string) {
		if call == "get 2" {
			h.issue(2).Body = "mine"
		}
	}
	if r := publish(t, h, s); keys(r.Edited) != "e2" || len(r.Updated) != 0 || h.issue(2).Body != "mine" {
		t.Errorf("got %+v, body %q", r, h.issue(2).Body)
	}
}

func TestPublishSetsNoFactoryLabel(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	publish(t, h, s)
	p := testPlan()
	p.Tickets[0].Title = "factory after:t1"
	approve(t, s, p)
	publish(t, h, s)
	names := slices.Clone(h.labels)
	for _, issue := range h.issues {
		if len(issue.Labels) != 1 {
			t.Errorf("issue %d has the labels %v", issue.Number, issue.Labels)
		}
		for _, label := range issue.Labels {
			names = append(names, label.Name)
		}
	}
	for _, name := range names {
		if name != "ideamill-epic" && name != "ideamill-ticket" {
			t.Errorf("the label %q was set", name)
		}
	}
}

func TestPublishDryRunWritesNothing(t *testing.T) {
	h := newHub(t)
	s, data := newSession(t)
	file := filepath.Join(data, "sessions", s.ID+".json")
	check := func(step string) {
		t.Helper()
		before, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		h.writes = nil
		dry, err := Publish(t.Context(), h, s, true)
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if len(h.writes) != 0 || string(after) != string(before) {
			t.Errorf("%s: the dry run wrote %v, or changed the session", step, h.writes)
		}

		real := publish(t, h, s)
		if !dry.DryRun || real.DryRun {
			t.Errorf("%s: the results do not say which is the dry run", step)
		}
		real.DryRun = true
		for i := range real.Created {
			real.Created[i].Number = 0
		}
		if !reflect.DeepEqual(dry, real) {
			t.Errorf("%s:\ndry  %+v\nreal %+v", step, dry, real)
		}
	}
	check("new")
	if len(h.issues) != 5 {
		t.Fatalf("%d issues", len(h.issues))
	}
	h.issue(3).Body = "mine"
	h.issue(4).State = "closed"
	p := testPlan()
	p.Epics[0].Title = "New title"
	p.Tickets[0].After = append(p.Tickets[0].After, "t4")
	p.Tickets = append(p.Tickets, plan.Ticket{Key: "t4", Epic: "e2", Title: "Ticket t4", Goal: "g"})
	approve(t, s, p)
	check("changed")

	// The answer of a creation was lost: a dry run finds the issue and does not store its number.
	s, data = newSession(t)
	file = filepath.Join(data, "sessions", s.ID+".json")
	h = newHub(t)
	h.breakAt, h.lost = 5, true
	if _, err := Publish(t.Context(), h, s, false); !errors.Is(err, errBreak) || len(h.issues) != 1 {
		t.Fatalf("got %v and %d issues", err, len(h.issues))
	}
	check("resumed")
}

func TestPublishIgnoresMarkersOfOthers(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	h.add(stranger, "trap", "text\n\n"+marker(s.ID, "e1"))
	h.add(github.User{}, "account is gone", marker(s.ID, "t1"))
	h.add(owner, "other session", marker("fedcba9876543210", "t2"))
	h.add(owner, "talks about it", marker(s.ID, "t3")+"\nis the hidden line")
	mine := h.add(owner, "mine", "my text\n\n"+marker(s.ID, "e2"))
	r := publish(t, h, s)
	if keys(r.Created) != "e1 t1 t2 t3" || keys(r.Edited) != "e2" {
		t.Errorf("created %q, edited %q", keys(r.Created), keys(r.Edited))
	}
	if got := get(t, s).Issues["e2"].Number; got != mine.Number || !strings.HasPrefix(mine.Body, "my text") {
		t.Errorf("e2 is issue %d with the body %q", got, mine.Body)
	}
	for _, issue := range h.issues[:4] {
		if len(h.subIssues[issue.Number])+len(h.blockedBy[issue.Number]) != 0 {
			t.Errorf("issue %d of somebody else has links", issue.Number)
		}
	}
}

func TestPublishOnceAtATime(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	tried := false
	h.before = func(string) {
		if tried {
			return
		}
		tried = true
		if _, err := Publish(t.Context(), newHub(t), s, false); !errors.Is(err, ErrBusy) {
			t.Errorf("got %v, want ErrBusy", err)
		}
		// Others can use the session during a call.
		update(t, s, func(x *session.Session) { x.Title = "New name" })
	}
	publish(t, h, s)
	checkPublished(t, h, s, testPlan())
	if got := get(t, s).Title; got != "New name" {
		t.Errorf("the title is %q", got)
	}
}

func TestPublishPlanChangedDuringRun(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	h.before = func(call string) {
		if call == "create Ticket t3" {
			update(t, s, func(x *session.Session) { x.Stage, x.Plan.Summary = session.StagePlanned, "new" })
		}
	}
	if _, err := Publish(t.Context(), h, s, false); !errors.Is(err, ErrChanged) {
		t.Errorf("got %v, want ErrChanged", err)
	}
	if got := get(t, s); got.Stage != session.StagePlanned || len(got.Issues) != 5 {
		t.Errorf("stage %s, %d issues stored", got.Stage, len(got.Issues))
	}
}

func TestPublishOlderSessionFile(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	update(t, s, func(x *session.Session) { x.Issues = nil })
	publish(t, h, s)
	checkPublished(t, h, s, testPlan())
}

// refusing says no to every new issue, and certainly did not create it.
type refusing struct{ *hub }

func (refusing) CreateIssue(context.Context, string, github.NewIssue) (github.Issue, error) {
	return github.Issue{}, &github.Error{Status: 410, Message: "issues are disabled"}
}

func TestPublishRefusedIssueDoesNotBindRepo(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	if _, err := Publish(t.Context(), refusing{h}, s, false); err == nil {
		t.Fatal("no error")
	}
	if got := get(t, s).Issues; len(got) != 0 {
		t.Errorf("stored %+v", got)
	}
}
