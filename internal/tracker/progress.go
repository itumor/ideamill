package tracker

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	labelProofmill = "proofmill-" // the labels that only Proofmill sets start with it
	maxReason      = 2000         // characters that are kept of a comment
)

// ErrMoved means that the session got another repo or other issues while GitHub was read. Nothing was stored.
var ErrMoved = errors.New("the repo or the issues of the session were changed meanwhile")

// ErrNotOnGitHub means that the session is on GitLab or in Jira, where Look cannot read. No tracker was called.
var ErrNotOnGitHub = errors.New("the progress can be read only from GitHub")

// ProgressClient is what Look needs of GitHub. *github.Reader has it, and that one cannot write.
type ProgressClient interface {
	IssuesAndPulls(ctx context.Context, repo string) ([]github.Issue, error)
	FindIssue(ctx context.Context, repo string, number int, id github.IssueID) (issue github.Issue, found bool, err error)
	Timeline(ctx context.Context, repo string, number int) ([]github.Event, error)
}

var _ ProgressClient = (*github.Reader)(nil)

// Published returns the issues of the epics and tickets of the present plan that have a number, by their keys.
func Published(sess *session.Session) map[string]session.Issue {
	found := map[string]session.Issue{}
	if sess.Plan == nil {
		return found
	}
	add := func(key string) {
		if issue := sess.Issues[key]; issue.Number > 0 {
			found[key] = issue
		}
	}
	for _, e := range sess.Plan.Epics {
		add(e.Key)
	}
	for _, t := range sess.Plan.Tickets {
		add(t.Key)
	}
	return found
}

// Look reads from GitHub what became of the published issues and stores it in the session, which it
// returns. It writes nothing to GitHub. After an error the session is as it was. Without a published
// issue there is no call.
func Look(ctx context.Context, client ProgressClient, s Session) (*session.Session, error) {
	sess, err := look(ctx, client, s)
	if err != nil {
		return nil, fmt.Errorf("look at the issues of session %s: %w", s.ID, err)
	}
	return sess, nil
}

func look(ctx context.Context, client ProgressClient, s Session) (*session.Session, error) {
	sess, err := s.Store.Get(s.ID)
	if err != nil {
		return nil, err
	}
	issues := Published(sess)
	if len(issues) == 0 {
		return sess, nil
	}
	if issue.IsGitLab(sess.Repo) || issue.IsJira(sess.Repo) {
		return nil, ErrNotOnGitHub
	}
	for key, issue := range issues {
		if !strings.EqualFold(issue.Repo, sess.Repo) {
			return nil, fmt.Errorf("%w: %s is in %s, and the session names %q", ErrOtherRepo, key, issue.Repo, sess.Repo)
		}
	}
	progress, err := readProgress(ctx, client, sess.Repo, issues, time.Now().UTC().Round(0))
	if err != nil {
		return nil, err
	}
	return s.Store.Update(s.ID, func(v *session.Session) error {
		if v.Repo != sess.Repo {
			return ErrMoved
		}
		for key, issue := range issues {
			if now := v.Issues[key]; now.Repo != issue.Repo || now.Number != issue.Number {
				return ErrMoved
			}
		}
		for key, p := range progress {
			v.Progress[key] = newest(v.Progress[key], p)
		}
		return nil
	})
}

// newest returns the later of what is stored and what was just read, because a later look can be faster. It keeps in mind
// that the earlier one was stuck.
func newest(stored, read session.Progress) session.Progress {
	earlier, later := stored, read
	if stored.Read.After(read.Read) {
		earlier, later = read, stored
	}
	if later.StuckBefore == "" {
		later.StuckBefore = earlier.StuckBefore
	}
	if earlier.State == session.ProgressStuck {
		later.StuckBefore = earlier.Cause
	}
	return later
}

// progressReader has everything that was read, so that the rules need no call.
type progressReader struct {
	repo      string
	byNumber  map[int]github.Issue // issues and pull requests of the repo
	histories map[int]history      // of the published issues, by number
	finished  map[string]bool      // KEY in small letters -> nobody waits for that ticket any more
	factories map[int64]bool       // ids of the accounts that set a label of Proofmill
}

func readProgress(ctx context.Context, client ProgressClient, repo string, issues map[string]session.Issue, now time.Time) (map[string]session.Progress, error) {
	all, err := client.IssuesAndPulls(ctx, repo)
	if err != nil {
		return nil, err
	}
	r := &progressReader{
		repo: repo, byNumber: map[int]github.Issue{}, histories: map[int]history{},
		finished: map[string]bool{}, factories: map[int64]bool{},
	}
	for _, issue := range all {
		r.byNumber[issue.Number] = issue
	}

	timelines := map[int][]github.Event{}
	for _, stored := range issues {
		n, id := stored.Number, github.IssueID(stored.ID)
		if listed, ok := r.byNumber[n]; !ok || id != 0 && listed.ID != id {
			issue, found, err := client.FindIssue(ctx, repo, n, id)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			r.byNumber[n] = issue
		}
		if timelines[n], err = client.Timeline(ctx, repo, n); err != nil {
			return nil, err
		}
		for _, e := range timelines[n] {
			if e.Event == "labeled" && e.Actor.ID != 0 && hasPrefixFold(e.Label.Name, labelProofmill) {
				r.factories[e.Actor.ID] = true
			}
		}
	}
	for _, issue := range r.byNumber {
		if issue.PullRequest == nil && issue.State == "closed" {
			r.finished[r.key(issue.Number)] = true
		}
	}
	for n, events := range timelines {
		h := r.history(n, events)
		r.histories[n] = h
		if h.merged != nil {
			r.finished[r.key(n)] = true
		}
	}

	progress := map[string]session.Progress{}
	for key, stored := range issues {
		p := session.Progress{State: session.ProgressStuck, Cause: session.CauseGone}
		if h, ok := r.histories[stored.Number]; ok {
			p = r.judge(r.byNumber[stored.Number], h)
		}
		p.Read = now
		progress[key] = p
	}
	return progress, nil
}

func (r *progressReader) key(number int) string { return strings.ToLower(Key(r.repo, number)) }

// history is what the timeline of an issue says. After the issue was opened again only what came later counts.
type history struct {
	open     *github.Issue        // the newest linked pull request that is open, also one from before the issue was opened again
	merged   *github.Issue        // the one that was merged last
	refused  *github.Issue        // the one that was closed without a merge last
	labelled map[string]time.Time // name of a label in small letters -> when it was set last
	reopened bool
	gaveUp   bool // the factory took its label away and left a comment
	reason   string
	author   string
}

func (r *progressReader) history(number int, events []github.Event) history {
	h := history{labelled: map[string]time.Time{}}
	var since time.Time // when the issue was opened again
	linked := []github.Issue{}
	for _, e := range events {
		switch e.Event {
		case "reopened":
			h = history{labelled: map[string]time.Time{}, reopened: true}
			since = e.Created
		case "labeled":
			name := strings.ToLower(e.Label.Name)
			h.labelled[name] = e.Created
			if name == labelFactory { // a new start, so an old reason is over
				h.gaveUp, h.reason, h.author = false, "", ""
			}
		case "unlabeled":
			if strings.EqualFold(e.Label.Name, labelFactory) {
				h.gaveUp = r.isFactory(e.Actor)
			}
		case "commented":
			if text := reasonText(e.Body); text != "" && r.isFactory(e.Actor) {
				h.reason, h.author = text, e.Actor.Login
			}
		case "cross-referenced":
			if e.Source == nil || e.Source.Issue == nil {
				continue
			}
			// The list has only pull requests of this repo, and an id belongs to one repo alone.
			pull, ok := r.byNumber[e.Source.Issue.Number]
			if ok && pull.PullRequest != nil && pull.ID == e.Source.Issue.ID && r.isFor(pull, number) {
				linked = append(linked, pull)
			}
		}
	}
	h.gaveUp = h.gaveUp && h.reason != ""
	for i := range linked {
		pull := &linked[i]
		switch merged := pull.PullRequest.Merged; {
		case merged != nil:
			if !merged.Before(since) && (h.merged == nil || merged.After(*h.merged.PullRequest.Merged)) {
				h.merged = pull
			}
		case pull.State == "open":
			if h.open == nil || pull.Number > h.open.Number {
				h.open = pull
			}
		case pull.Closed != nil:
			if !pull.Closed.Before(since) && (h.refused == nil || pull.Closed.After(*h.refused.Closed)) {
				h.refused = pull
			}
		}
	}
	return h
}

func (r *progressReader) isFactory(who github.Actor) bool {
	return who.Type == "Bot" || who.ID != 0 && r.factories[who.ID]
}

// closing finds the words with which a pull request says what it closes.
var closing = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?\s+(?:https://github\.com/([\w-]+/[\w.-]+)/issues/|([\w-]+/[\w.-]+)?#)([0-9]+)`)

// isFor reports whether a pull request that names the issue is meant for it. One that says that it
// closes other issues only mentions this one, such as its epic or a ticket that had to come first.
func (r *progressReader) isFor(pull github.Issue, number int) bool {
	closes := closing.FindAllStringSubmatch(pull.Title+"\n"+pull.Body, -1)
	return len(closes) == 0 || slices.ContainsFunc(closes, func(m []string) bool {
		repo := m[1] + m[2]
		return m[3] == strconv.Itoa(number) && (repo == "" || strings.EqualFold(repo, r.repo))
	})
}

// judge says what became of an issue that is in the repo.
func (r *progressReader) judge(issue github.Issue, h history) session.Progress {
	has := func(name string) bool {
		return slices.ContainsFunc(issue.Labels, func(l github.Label) bool { return strings.EqualFold(l.Name, name) })
	}
	// A result that stands on the issue since before it was opened again says nothing.
	fresh := func(name string) bool {
		_, set := h.labelled[name]
		return has(name) && (set || !h.reopened)
	}
	result := func(state, cause string, pull *github.Issue) session.Progress {
		p := session.Progress{State: state, Cause: cause, Reason: h.reason, Author: h.author}
		if pull != nil {
			p.Pull = pull.Number
		}
		return p
	}

	if issue.State == "closed" {
		if h.merged != nil || fresh(labelDone) {
			return result(session.ProgressMerged, "", h.merged)
		}
		return result(session.ProgressStuck, session.CauseClosed, h.refused)
	}
	if h.open != nil {
		return result(session.ProgressReview, "", h.open)
	}
	if h.refused != nil && (h.merged == nil || h.refused.Closed.After(*h.merged.PullRequest.Merged)) {
		again := func(name string) bool { return has(name) && h.labelled[name].After(*h.refused.Closed) }
		if !again(labelFactory) && !again(labelReview) {
			return result(session.ProgressStuck, session.CauseRefused, h.refused)
		}
	}
	switch {
	case fresh(labelReview):
		return result(session.ProgressReview, "", nil)
	case has(labelFactory) && !r.waits(issue):
		return result(session.ProgressBuilding, "", nil)
	case !has(labelFactory) && h.gaveUp:
		return result(session.ProgressStuck, session.CauseGivenUp, nil)
	}
	return result(session.ProgressWaiting, "", nil)
}

// waits reports whether a label after:KEY names a ticket that is not finished, or one that nobody knows.
func (r *progressReader) waits(issue github.Issue) bool {
	return slices.ContainsFunc(issue.Labels, func(l github.Label) bool {
		return hasPrefixFold(l.Name, labelAfter) && !r.finished[strings.ToLower(l.Name[len(labelAfter):])]
	})
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

var hidden = regexp.MustCompile(`(?s)<!--.*?-->`)

// reasonText is what a person sees of a comment, at most maxReason characters. It stays data: the page shows it as text.
func reasonText(body string) string {
	text := strings.TrimSpace(hidden.ReplaceAllString(strings.ToValidUTF8(body, "\uFFFD"), ""))
	if runes := []rune(text); len(runes) > maxReason {
		return strings.TrimSpace(string(runes[:maxReason-1])) + "…"
	}
	return text
}
