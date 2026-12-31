package tracker

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// labelHub is the hub that can also add labels.
type labelHub struct{ *hub }

func (h labelHub) AddLabels(ctx context.Context, repo string, number int, labels []string) error {
	return h.call(ctx, repo, fmt.Sprintf("add %d %s", number, strings.Join(labels, " ")), true, func() error {
		issue := h.issue(number)
		for _, name := range labels {
			if !slices.Contains(h.labels, name) {
				h.t.Errorf("the label %s was not created first", name)
			}
			if !slices.Contains(labelsOf(*issue), name) {
				issue.Labels = append(issue.Labels, github.Label{Name: name})
			}
		}
		return nil
	})
}

func labelsOf(issue github.Issue) []string {
	var names []string
	for _, label := range issue.Labels {
		names = append(names, label.Name)
	}
	return names
}

// onGitHub returns a session whose test plan is published: e1 and e2 are the issues 1 and 2, t1 to t3 are 3 to 5.
func onGitHub(t *testing.T) (labelHub, Session) {
	t.Helper()
	h := newHub(t)
	s, _ := newSession(t)
	publish(t, h, s)
	h.writes, h.calls = nil, 0
	return labelHub{h}, s
}

func asked(keys ...string) ReleaseRequest {
	return ReleaseRequest{Hash: plan.Hash(testPlan()), Repo: testRepo, Keys: keys, Ready: map[string]bool{"t1": true, "t2": true, "t3": true}}
}

func release(t *testing.T, h labelHub, s Session, keys ...string) ReleaseResult {
	t.Helper()
	result, err := Release(t.Context(), h, s, asked(keys...))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// checkUnlabelled fails if one of the issues has more than the label of its publishing.
func checkUnlabelled(t *testing.T, h labelHub, numbers ...int) {
	t.Helper()
	for _, n := range numbers {
		if got := labelsOf(*h.issue(n)); len(got) != 1 {
			t.Errorf("issue %d has the labels %v", n, got)
		}
	}
}

func TestReleaseKey(t *testing.T) {
	long := "some-organisation/a-very-long-name-of-a-repo-that-goes-on-and-on"
	for _, test := range []struct {
		repo   string
		number int
		want   string
	}{
		{"itumor/ideamill", 12, "itumor-ideamill-12"},
		{"acme/web_app", 12, "acme-web-app-6a0903ef-12"},
		{"acme/site.io", 7, "acme-site-io-e4ee24f7-7"},
		{long, 3, "me-of-a-repo-that-goes-on-and-on-230455ea-3"},
		{"Acme/Shop", 1, "Acme-Shop-1"},
		{"Acme/Web_App", 12, "Acme-Web-App-6a0903ef-12"},                                 // the hash is of the name in small letters
		{"acme/" + strings.Repeat("a", 35), 1, "acme-" + strings.Repeat("a", 35) + "-1"}, // exactly 40
	} {
		if got := Key(test.repo, test.number); got != test.want {
			t.Errorf("%s %d: got %q, want %q", test.repo, test.number, got, test.want)
		}
	}
}

func TestReleaseFactoryIsLastWrite(t *testing.T) {
	h, s := onGitHub(t)
	r := release(t, h, s, "t3", "t2", "t1")
	if keys(r.Released) != "t1 t2 t3" || len(r.Already)+len(r.NotReleased) != 0 {
		t.Errorf("got %+v", r)
	}
	want := []string{
		"label factory", "add 3 factory",
		"label after:octo-demo-3", "add 4 after:octo-demo-3", "add 4 factory",
		"label after:octo-demo-4", "add 5 after:octo-demo-3 after:octo-demo-4", "add 5 factory",
	}
	if !reflect.DeepEqual(h.writes, want) {
		t.Errorf("writes\n%q, want\n%q", h.writes, want)
	}
	checkUnlabelled(t, h, 1, 2)

	// Once more writes nothing.
	h.writes = nil
	if r := release(t, h, s, "t1", "t2", "t3"); keys(r.Already) != "t1 t2 t3" || len(h.writes) != 0 {
		t.Errorf("again: %+v, writes %v", r, h.writes)
	}
}

func TestReleaseBreakStartsNothing(t *testing.T) {
	h, s := onGitHub(t)
	release(t, h, s, "t1", "t2", "t3")
	total := h.calls
	for _, lost := range []bool{false, true} {
		for n := 1; n <= total; n++ {
			h, s := onGitHub(t)
			h.breakAt, h.lost = n, lost
			r, err := Release(t.Context(), h, s, asked("t1", "t2", "t3"))
			if !errors.Is(err, errBreak) || h.calls != n {
				t.Fatalf("lost=%v, call %d: got %v after %d calls", lost, n, err, h.calls)
			}
			after := map[int]int{3: 0, 4: 1, 5: 2}
			factories := 0
			for number, waits := range after {
				if got := labelsOf(*h.issue(number)); slices.Contains(got, "factory") {
					factories++
					if len(got) != 2+waits { // the one of the publishing and factory
						t.Errorf("lost=%v, call %d: issue %d started with %v", lost, n, number, got)
					}
				}
			}
			last := lost && len(h.writes) > 0 && strings.HasSuffix(h.writes[len(h.writes)-1], " factory") && strings.HasPrefix(h.writes[len(h.writes)-1], "add ")
			if want := len(r.Released); factories != want && !(last && factories == want+1) {
				t.Errorf("lost=%v, call %d: %d tickets started, reported %d", lost, n, factories, want)
			}

			// The next try goes on and starts nothing twice.
			h.breakAt = 0
			release(t, h, s, "t1", "t2", "t3")
			for number, waits := range after {
				if got := labelsOf(*h.issue(number)); len(got) != 2+waits || !slices.Contains(got, "factory") {
					t.Errorf("lost=%v, call %d: issue %d has %v at the end", lost, n, number, got)
				}
				starts := 0
				for _, write := range h.writes {
					if write == fmt.Sprintf("add %d factory", number) {
						starts++
					}
				}
				if starts != 1 {
					t.Errorf("lost=%v, call %d: issue %d was started %d times", lost, n, number, starts)
				}
			}
		}
	}
}

func TestReleaseWaitsForBlocker(t *testing.T) {
	h, s := onGitHub(t)
	r := release(t, h, s, "t2", "t3")
	if len(r.Released)+len(r.Already) != 0 || len(r.NotReleased) != 2 || len(h.writes) != 0 {
		t.Fatalf("got %+v, writes %v", r, h.writes)
	}
	if a, b := r.NotReleased[0], r.NotReleased[1]; a.Key != "t2" || a.Number != 4 || !slices.Equal(a.Blockers, []string{"t1"}) ||
		b.Key != "t3" || !slices.Equal(b.Blockers, []string{"t1", "t2"}) {
		t.Errorf("not released: %+v", r.NotReleased)
	}
	checkUnlabelled(t, h, 3, 4, 5)

	// Through t2, although t1 is done.
	h.issue(3).State = "closed"
	r = release(t, h, s, "t1", "t3")
	if keys(r.Already) != "t1" || len(r.NotReleased) != 1 || !slices.Equal(r.NotReleased[0].Blockers, []string{"t2"}) || len(h.writes) != 0 {
		t.Errorf("got %+v, writes %v", r, h.writes)
	}

	// Each of these states of the blocker is enough, and the blocker itself stays as it is.
	for _, set := range []func(*github.Issue){
		func(i *github.Issue) { i.State = "closed" },
		func(i *github.Issue) { i.Labels = append(i.Labels, github.Label{Name: "Factory"}) },
		func(i *github.Issue) { i.Labels = append(i.Labels, github.Label{Name: "proofmill-review"}) },
		func(i *github.Issue) { i.Labels = append(i.Labels, github.Label{Name: "proofmill-done"}) },
	} {
		h, s := onGitHub(t)
		set(h.issue(3))
		before := labelsOf(*h.issue(3))
		if r := release(t, h, s, "t1", "t2"); keys(r.Already) != "t1" || keys(r.Released) != "t2" {
			t.Errorf("%v: got %+v", before, r)
		}
		if got := labelsOf(*h.issue(3)); !slices.Equal(got, before) {
			t.Errorf("the blocker has %v, had %v", got, before)
		}
	}

	// A blocker whose issue somebody deleted.
	h, s = onGitHub(t)
	h.issues = slices.DeleteFunc(h.issues, func(i *github.Issue) bool { return i.Number == 3 })
	r = release(t, h, s, "t1", "t2")
	if len(r.NotReleased) != 2 || !strings.Contains(r.NotReleased[0].Reason, "no longer in the repo") || !slices.Equal(r.NotReleased[1].Blockers, []string{"t1"}) || len(h.writes) != 0 {
		t.Errorf("got %+v, writes %v", r, h.writes)
	}
}

// Somebody else releases the ticket after the list was read.
func TestReleaseSeesChangeDuringRun(t *testing.T) {
	h, s := onGitHub(t)
	h.before = func(call string) {
		if call == "get 3" {
			h.issue(3).Labels = append(h.issue(3).Labels, github.Label{Name: "proofmill-review"})
		}
	}
	if r := release(t, h, s, "t1"); keys(r.Already) != "t1" || len(h.writes) != 0 {
		t.Errorf("got %+v, writes %v", r, h.writes)
	}
}

// longHub is a repo with a long name and large numbers of issues.
type longHub struct {
	issues []github.Issue
	writes []string
}

func (h *longHub) ListIssues(context.Context, string) ([]github.Issue, error) { return h.issues, nil }

func (h *longHub) GetIssue(_ context.Context, _ string, number int) (github.Issue, error) {
	i := slices.IndexFunc(h.issues, func(i github.Issue) bool { return i.Number == number })
	return h.issues[i], nil
}

func (h *longHub) CreateLabel(_ context.Context, _ string, label github.Label) error {
	h.writes = append(h.writes, "label "+label.Name)
	return nil
}

func (h *longHub) AddLabels(_ context.Context, _ string, number int, labels []string) error {
	h.writes = append(h.writes, fmt.Sprintf("add %d %s", number, strings.Join(labels, " ")))
	return nil
}

func TestReleaseLabelTooLong(t *testing.T) {
	repo := "some-organisation/" + strings.Repeat("x", 40)
	for _, test := range []struct {
		first    int
		released string
	}{{97, "t1 t2 t3"}, {998, "t1"}} { // the label has 50 characters with two digits
		s, _ := newSession(t)
		h := &longHub{}
		update(t, s, func(x *session.Session) {
			x.Repo, x.Stage, x.Issues = repo, session.StagePublished, map[string]session.Issue{}
			for i, key := range []string{"t1", "t2", "t3"} {
				x.Issues[key] = session.Issue{Repo: repo, Number: test.first + i, ID: int64(i + 1)}
				h.issues = append(h.issues, github.Issue{ID: github.IssueID(i + 1), Number: test.first + i, State: "open"})
			}
		})
		in := asked("t1", "t2", "t3")
		in.Repo = repo
		r, err := Release(t.Context(), h, s, in)
		if err != nil || keys(r.Released) != test.released {
			t.Errorf("from %d: released %q, not %+v, error %v", test.first, keys(r.Released), r.NotReleased, err)
		}
		if test.first == 97 {
			continue
		}
		if len(r.NotReleased) != 2 || !strings.Contains(r.NotReleased[0].Reason, "after:"+Key(repo, 998)+" with 51 characters") ||
			len(r.NotReleased[0].Blockers) != 0 || !slices.Equal(r.NotReleased[1].Blockers, []string{"t2"}) {
			t.Errorf("not released: %+v", r.NotReleased)
		}
		if want := []string{"label factory", "add 998 factory"}; !slices.Equal(h.writes, want) {
			t.Errorf("writes %q, want %q", h.writes, want)
		}
	}
}

func TestReleaseRefusedBeforeAnyCall(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*session.Session)
		keys   []string
		want   error // nil for a NotReleasable
	}{
		{"no plan", func(x *session.Session) { x.Plan = nil }, []string{"t1"}, ErrNotPublished},
		{"only approved", func(x *session.Session) { x.Stage = session.StageApproved }, []string{"t1"}, ErrNotPublished},
		{"no approval", func(x *session.Session) { x.Approvals = nil }, []string{"t1"}, ErrNotApproved},
		{"other plan", func(x *session.Session) { x.Plan.Summary = "new" }, []string{"t1"}, ErrNotShown},
		{"other repo", func(x *session.Session) { x.Repo = "octo/other" }, []string{"t1"}, ErrNotShown},
		{"issues elsewhere", func(x *session.Session) {
			x.Issues = map[string]session.Issue{"t1": {Repo: "octo/old", Number: 1}}
		}, []string{"t1"}, ErrOtherRepo},
		{"epic", func(*session.Session) {}, []string{"t1", "e1"}, nil},
		{"unknown", func(*session.Session) {}, []string{"t1", "t9"}, nil},
		{"not ready", func(*session.Session) {}, []string{"t1", "t2"}, nil},
	} {
		h, s := onGitHub(t)
		update(t, s, test.change)
		in := asked(test.keys...)
		in.Ready = map[string]bool{"t1": true, "e1": true, "t9": true}
		_, err := Release(t.Context(), h, s, in)
		var key *NotReleasable
		if test.want == nil && (!errors.As(err, &key) || key.Key != test.keys[1]) || test.want != nil && !errors.Is(err, test.want) {
			t.Errorf("%s: got %v", test.name, err)
		}
		if h.calls != 0 {
			t.Errorf("%s: %d calls", test.name, h.calls)
		}
	}
}

func TestReleaseNotWhilePublishing(t *testing.T) {
	h, s := onGitHub(t)
	tried := false
	h.before = func(string) {
		if tried {
			return
		}
		tried = true
		if _, err := Release(t.Context(), labelHub{newHub(t)}, s, asked("t1")); !errors.Is(err, ErrBusy) {
			t.Errorf("got %v, want ErrBusy", err)
		}
	}
	publish(t, h.hub, s)
}
