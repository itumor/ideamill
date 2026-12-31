package tracker

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

var (
	mill   = github.Actor{ID: 70, Login: "mill"} // an account of a person that Proofmill uses
	robot  = github.Actor{ID: 71, Login: "mill[bot]", Type: "Bot"}
	person = github.Actor{ID: 72, Login: "ada"}
)

func at(minute int) time.Time { return time.Date(2026, 1, 2, 3, minute, 0, 0, time.UTC) }

// past is a GitHub that can only be read.
type past struct {
	issues  []github.Issue
	events  map[int][]github.Event
	single  map[int]github.Issue // what FindIssue finds beside the list
	lookups int
	err     error
	before  func()
}

func (p *past) IssuesAndPulls(context.Context, string) ([]github.Issue, error) {
	if p.before != nil {
		p.before()
	}
	return p.issues, p.err
}

func (p *past) FindIssue(_ context.Context, _ string, number int, _ github.IssueID) (github.Issue, bool, error) {
	p.lookups++
	issue, ok := p.single[number]
	return issue, ok, nil
}

func (p *past) Timeline(_ context.Context, _ string, number int) ([]github.Event, error) {
	return p.events[number], nil
}

func numbered(number int, state string, labels ...string) github.Issue {
	i := github.Issue{ID: github.IssueID(1000 + number), Number: number, State: state}
	for _, name := range labels {
		i.Labels = append(i.Labels, github.Label{Name: name})
	}
	return i
}

func openPull(number int, body string) github.Issue {
	i := numbered(number, "open")
	i.PullRequest, i.Body = &github.PullRequest{}, body
	return i
}

func closedPull(number, minute int, merged bool) github.Issue {
	i := openPull(number, "")
	end := at(minute)
	i.State, i.Closed = "closed", &end
	if merged {
		i.PullRequest.Merged = &end
	}
	return i
}

func event(name string, minute int, who github.Actor) github.Event {
	return github.Event{Event: name, Created: at(minute), Actor: who}
}

func label(name string, minute int, who github.Actor) github.Event {
	e := event("labeled", minute, who)
	e.Label.Name = name
	return e
}

func unlabel(name string, minute int, who github.Actor) github.Event {
	e := label(name, minute, who)
	e.Event = "unlabeled"
	return e
}

func remark(body string, minute int, who github.Actor) github.Event {
	e := event("commented", minute, who)
	e.Body = body
	return e
}

func link(pull github.Issue, minute int) github.Event {
	e := event("cross-referenced", minute, mill)
	e.Source = &github.Source{Issue: &pull}
	return e
}

// released returns a session in which t1 is the issue 3 and t2 the issue 4. No other key has an issue.
func released(t *testing.T) Session {
	t.Helper()
	s, _ := newSession(t)
	update(t, s, func(x *session.Session) {
		x.Issues["t1"] = session.Issue{Repo: testRepo, Number: 3, ID: 1003}
		x.Issues["t2"] = session.Issue{Repo: testRepo, Number: 4, ID: 1004}
	})
	return s
}

func looked(t *testing.T, p *past) map[string]session.Progress {
	t.Helper()
	sess, err := Look(t.Context(), p, released(t))
	if err != nil {
		t.Fatal(err)
	}
	return sess.Progress
}

func TestProgressStates(t *testing.T) {
	type look struct {
		about  string
		issue  github.Issue // the issue 3
		others []github.Issue
		events []github.Event
		cause  string
		pull   int
	}
	foreign := closedPull(9, 5, true)
	foreign.ID = 5555 // the same number in another repo
	after := labelAfter + Key(testRepo, 4)

	for _, group := range []struct {
		name, state string
		looks       []look
	}{
		{"waiting", session.ProgressWaiting, []look{
			{about: "not released", issue: numbered(3, "open", "ideamill-ticket")},
			{about: "behind an open ticket", issue: numbered(3, "open", labelFactory, after)},
			{about: "behind an unknown ticket", issue: numbered(3, "open", labelFactory, "after:octo-other-9")},
			{about: "a person took the label away", issue: numbered(3, "open"),
				events: []github.Event{label(labelFactory, 1, person), remark("Not now", 2, person), unlabel(labelFactory, 3, person)}},
		}},
		{"building", session.ProgressBuilding, []look{
			{about: "nothing to wait for", issue: numbered(3, "open", "Factory")},
			{about: "the other ticket is closed", issue: numbered(3, "open", labelFactory, after), others: []github.Issue{numbered(4, "closed")}},
			{about: "a pull request that closes another issue", issue: numbered(3, "open", labelFactory),
				others: []github.Issue{openPull(9, "Closes #4. Part of #3.")}, events: []github.Event{link(openPull(9, ""), 2)}},
			{about: "started again after a refused pull request", issue: numbered(3, "open", labelFactory),
				others: []github.Issue{closedPull(9, 5, false)}, events: []github.Event{link(closedPull(9, 5, false), 2), label(labelFactory, 6, person)}},
		}},
		{"review", session.ProgressReview, []look{
			{about: "an open pull request", issue: numbered(3, "open", labelFactory), pull: 9,
				others: []github.Issue{openPull(9, "Fixes octo/demo#3")}, events: []github.Event{link(openPull(9, ""), 2)}},
			{about: "the label", issue: numbered(3, "open", labelReview)},
			{about: "a new pull request after a refused one", issue: numbered(3, "open"), pull: 10,
				others: []github.Issue{closedPull(9, 5, false), openPull(10, "")},
				events: []github.Event{link(closedPull(9, 5, false), 2), link(openPull(10, ""), 6)}},
		}},
		{"merged", session.ProgressMerged, []look{
			{about: "a merged pull request", issue: numbered(3, "closed"), pull: 9,
				others: []github.Issue{closedPull(9, 5, true)}, events: []github.Event{link(closedPull(9, 5, true), 2)}},
			{about: "the label", issue: numbered(3, "closed", labelDone)},
		}},
		{"stuck", session.ProgressStuck, []look{
			{about: "the pull request was refused", issue: numbered(3, "open", labelReview), cause: session.CauseRefused, pull: 9,
				others: []github.Issue{closedPull(9, 5, false)}, events: []github.Event{label(labelReview, 2, mill), link(closedPull(9, 5, false), 2)}},
			{about: "the factory gave up", issue: numbered(3, "open"), cause: session.CauseGivenUp,
				events: []github.Event{label(labelFactory, 1, person), remark("The tests fail", 2, robot), unlabel(labelFactory, 3, robot)}},
		}},
		{"closed_without_merge", session.ProgressStuck, []look{
			{about: "without a pull request", issue: numbered(3, "closed", labelFactory), cause: session.CauseClosed},
			{about: "with a refused one", issue: numbered(3, "closed"), cause: session.CauseClosed, pull: 9,
				others: []github.Issue{closedPull(9, 5, false)}, events: []github.Event{link(closedPull(9, 5, false), 2)}},
			{about: "with a merged one of another repo", issue: numbered(3, "closed"), cause: session.CauseClosed,
				others: []github.Issue{closedPull(9, 5, true)}, events: []github.Event{link(foreign, 2)}},
		}},
		{"opened_again", session.ProgressWaiting, []look{
			{about: "after a merge", issue: numbered(3, "open", labelDone), others: []github.Issue{closedPull(9, 5, true)},
				events: []github.Event{link(closedPull(9, 5, true), 2), label(labelDone, 5, mill), event("closed", 5, mill), event("reopened", 6, person)}},
			{about: "with an old label for the review", issue: numbered(3, "open", labelReview),
				events: []github.Event{label(labelReview, 2, mill), event("closed", 5, person), event("reopened", 6, person)}},
			{about: "after a refused pull request", issue: numbered(3, "open"), others: []github.Issue{closedPull(9, 5, false)},
				events: []github.Event{link(closedPull(9, 5, false), 2), event("closed", 5, person), event("reopened", 6, person)}},
		}},
	} {
		t.Run(group.name, func(t *testing.T) {
			for _, l := range group.looks {
				all := []github.Issue{l.issue}
				if len(l.others) == 0 || l.others[0].Number != 4 {
					all = append(all, numbered(4, "open"))
				}
				p := &past{issues: append(all, l.others...), events: map[int][]github.Event{3: l.events}}
				got := looked(t, p)["t1"]
				if got.State != group.state || got.Cause != l.cause || got.Pull != l.pull {
					t.Errorf("%s: got %+v", l.about, got)
				}
				if got.Read.IsZero() || p.lookups != 0 {
					t.Errorf("%s: time %v, %d single issues were read", l.about, got.Read, p.lookups)
				}
			}
		})
	}

	t.Run("gone", func(t *testing.T) {
		p := &past{issues: []github.Issue{numbered(3, "open")}}
		got := looked(t, p)
		if got["t2"].State != session.ProgressStuck || got["t2"].Cause != session.CauseGone || got["t1"].State != session.ProgressWaiting {
			t.Errorf("got %+v", got)
		}
		// An issue that only the list misses is not gone.
		p.single = map[int]github.Issue{4: numbered(4, "open", labelFactory)}
		if got := looked(t, p); got["t2"].State != session.ProgressBuilding {
			t.Errorf("got %+v", got)
		}
	})
}

func TestProgressMergedTicketEndsWait(t *testing.T) {
	merged := closedPull(9, 5, true)
	p := &past{
		issues: []github.Issue{numbered(3, "open", labelReview), numbered(4, "open", labelFactory, labelAfter+Key(testRepo, 3)), merged},
		events: map[int][]github.Event{3: {link(merged, 2)}},
	}
	if got := looked(t, p)["t2"]; got.State != session.ProgressBuilding {
		t.Errorf("got %+v", got)
	}
}

func TestProgressReason(t *testing.T) {
	long := strings.Repeat("ä", maxReason+5)
	for _, test := range []struct {
		name           string
		events         []github.Event
		reason, author string
	}{
		{"the newest of a bot", []github.Event{remark("Old", 1, robot), remark("<b>New</b>", 2, robot), remark("Thanks", 3, person)}, "<b>New</b>", robot.Login},
		{"of the account that set a label of Proofmill", []github.Event{label("proofmill-stuck", 1, mill), remark("No plan", 2, mill)}, "No plan", mill.Login},
		{"of a person", []github.Event{remark("Why?", 1, person)}, "", ""},
		{"of an account that is gone", []github.Event{remark("Why?", 1, github.Actor{})}, "", ""},
		{"only hidden text", []github.Event{remark("Seen <!-- mill:\n1 -->", 1, robot), remark("<!-- x -->", 2, robot)}, "Seen", robot.Login},
		{"before it was opened again", []github.Event{remark("Old", 1, robot), event("reopened", 2, person)}, "", ""},
		{"before a new start", []github.Event{remark("Old", 1, robot), label(labelFactory, 2, person)}, "", ""},
		{"too long", []github.Event{remark(long, 1, robot)}, long[:2*(maxReason-1)] + "…", robot.Login},
	} {
		p := &past{issues: []github.Issue{numbered(3, "open"), numbered(4, "open")}, events: map[int][]github.Event{3: test.events}}
		if got := looked(t, p)["t1"]; got.Reason != test.reason || got.Author != test.author {
			t.Errorf("%s: got %.80q by %q", test.name, got.Reason, got.Author)
		}
	}
}

func TestProgressIsStoredOnlyForTheSameIssues(t *testing.T) {
	broken := errors.New("no answer")
	for _, test := range []struct {
		name   string
		err    error
		change func(*session.Session)
		want   error
	}{
		{"another repo meanwhile", nil, func(x *session.Session) { x.Repo = "octo/other" }, ErrMoved},
		{"another number meanwhile", nil, func(x *session.Session) { x.Issues["t1"] = session.Issue{Repo: testRepo, Number: 8} }, ErrMoved},
		{"no answer", broken, func(*session.Session) {}, broken},
	} {
		s := released(t)
		old := session.Progress{State: session.ProgressBuilding, Read: at(1)}
		update(t, s, func(x *session.Session) { x.Progress["t1"] = old })
		p := &past{issues: []github.Issue{numbered(3, "closed"), numbered(4, "open")}, err: test.err, before: func() { update(t, s, test.change) }}
		if _, err := Look(t.Context(), p, s); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", test.name, err)
		}
		if got := get(t, s).Progress; len(got) != 1 || got["t1"] != old {
			t.Errorf("%s: stored %+v", test.name, got)
		}
	}

	for repo, want := range map[string]error{"octo/other": ErrOtherRepo, "gitlab.com/octo/demo": ErrNotOnGitHub} {
		s := released(t)
		update(t, s, func(x *session.Session) { x.Repo = repo })
		p := &past{before: func() { t.Errorf("GitHub was asked about %s", repo) }}
		if _, err := Look(t.Context(), p, s); !errors.Is(err, want) {
			t.Errorf("%s: %v", repo, err)
		}
	}
}
