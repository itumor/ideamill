package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// The labels of Proofmill, see docs/reference/proofmill.md. Only Release sets one of them.
const (
	labelFactory = "factory" // starts the work
	labelReview  = "proofmill-review"
	labelDone    = "proofmill-done"
	labelAfter   = "after:" // and the KEY of the ticket to wait for

	maxLabel = 50 // characters that GitHub accepts in the name of a label
)

var (
	// ErrNotPublished means that the present plan is not published. GitHub was not called.
	ErrNotPublished = errors.New("the present plan is not published")
	// ErrNotShown means that the session has another plan or repo than the release names. GitHub was not called.
	ErrNotShown = errors.New("the session has another plan or another repo")
	// ErrNoProofmill means that the repo is on GitLab or in Jira. Proofmill knows only GitHub. No tracker was called.
	ErrNoProofmill = errors.New("Proofmill works only with GitHub")
)

// NotReleasable is a key that cannot be released. GitHub was not called.
type NotReleasable struct {
	Key    string
	Reason string
}

func (e *NotReleasable) Error() string {
	return fmt.Sprintf("%q cannot be released: %s", e.Key, e.Reason)
}

// ReleaseClient is what Release needs of GitHub. *github.Client has it.
type ReleaseClient interface {
	ListIssues(ctx context.Context, repo string) ([]github.Issue, error)
	GetIssue(ctx context.Context, repo string, number int) (github.Issue, error)
	CreateLabel(ctx context.Context, repo string, label github.Label) error
	AddLabels(ctx context.Context, repo string, number int, labels []string) error
}

var _ ReleaseClient = (*github.Client)(nil)

// ReleaseRequest is what a person approved: these tickets of exactly this plan in this repo.
type ReleaseRequest struct {
	Hash  string // of the plan
	Repo  string
	Keys  []string
	Ready map[string]bool // keys of the tickets whose readiness has the result ready

	// Check can refuse the session for a reason that this package does not know. It is asked for the approved plan before
	// the keys are looked at, each time that the session is read. Nil refuses nothing.
	Check func(*session.Session) error
}

// Held is a ticket that was not released. It got no label.
type Held struct {
	Item
	Blockers []string `json:"blockers"`         // keys of the tickets in `after` that are not released
	Reason   string   `json:"reason,omitempty"` // another reason, if there are no blockers
}

// ReleaseResult says what became of each chosen ticket, in the order of the work.
type ReleaseResult struct {
	Released    []Item `json:"released"`     // got the label factory now
	Already     []Item `json:"already"`      // left alone, because they were released before or are closed
	NotReleased []Held `json:"not_released"` // got no label
}

var notInSlug = regexp.MustCompile(`[^A-Za-z0-9]+`)

// Key returns the KEY by which Proofmill knows the issue with that number. A repo is written owner/name.
func Key(repo string, number int) string {
	slug := strings.Trim(notInSlug.ReplaceAllString(repo, "-"), "-")
	if len(slug) > 40 || slug != strings.Replace(repo, "/", "-", 1) || strings.Count(slug, "-") > 1 {
		sum := sha256.Sum256([]byte(strings.ToLower(repo)))
		slug = strings.Trim(slug[max(0, len(slug)-32):], "-") + "-" + hex.EncodeToString(sum[:])[:8]
	}
	return slug + "-" + strconv.Itoa(number)
}

// CheckRelease refuses everything that must not start a factory. It needs no call to GitHub.
func CheckRelease(sess *session.Session, r ReleaseRequest) error {
	switch {
	case sess.Plan == nil:
		return fmt.Errorf("%w: there is no plan", ErrNotPublished)
	case issue.IsGitLab(sess.Repo), issue.IsJira(sess.Repo):
		return ErrNoProofmill
	case plan.Hash(*sess.Plan) != r.Hash, sess.Repo == "", sess.Repo != r.Repo:
		return ErrNotShown
	case sess.Stage != session.StagePublished:
		return fmt.Errorf("%w: the stage is %q", ErrNotPublished, sess.Stage)
	}
	if err := approved(sess, r.Hash); err != nil {
		return err
	}
	for key, issue := range sess.Issues {
		if !strings.EqualFold(issue.Repo, sess.Repo) {
			return fmt.Errorf("%w: %s is in %s, and the session names %s", ErrOtherRepo, key, issue.Repo, sess.Repo)
		}
	}
	if r.Check != nil {
		if err := r.Check(sess); err != nil {
			return err
		}
	}
	for _, key := range r.Keys {
		switch {
		case slices.ContainsFunc(sess.Plan.Epics, func(e plan.Epic) bool { return e.Key == key }):
			return &NotReleasable{key, "it is an epic, and only tickets are built"}
		case !slices.ContainsFunc(sess.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == key }):
			return &NotReleasable{key, "it is not a ticket of the plan"}
		case !r.Ready[key]:
			return &NotReleasable{key, "it is not ready"}
		}
	}
	return nil
}

// Release gives the chosen tickets of a published plan to Proofmill, in the waves of plan.Order. The label factory
// is the last write for each ticket, so a break before it starts nothing. After an error Release can be called again.
// The ReleaseResult also holds what was done before an error.
func Release(ctx context.Context, client ReleaseClient, s Session, r ReleaseRequest) (ReleaseResult, error) {
	rel := &releaser{
		client: client, repo: r.Repo, issues: map[string]github.Issue{}, started: map[string]bool{}, labels: map[string]bool{},
		result: ReleaseResult{Released: []Item{}, Already: []Item{}, NotReleased: []Held{}},
	}
	if err := rel.release(ctx, s, r); err != nil {
		return rel.result, fmt.Errorf("release tickets of session %s: %w", s.ID, err)
	}
	return rel.result, nil
}

type releaser struct {
	client  ReleaseClient
	repo    string
	issues  map[string]github.Issue // by the key of the ticket; only those that are in the repo
	started map[string]bool         // keys of tickets that Proofmill has or had, or that are closed
	labels  map[string]bool         // created in this run
	result  ReleaseResult
}

func (r *releaser) release(ctx context.Context, s Session, in ReleaseRequest) error {
	if _, busy := running.LoadOrStore(s, true); busy {
		return ErrBusy
	}
	defer running.Delete(s)

	sess, err := s.Store.Get(s.ID)
	if err != nil {
		return err
	}
	if err := CheckRelease(sess, in); err != nil {
		return err
	}
	waves, err := plan.Order(*sess.Plan)
	if err != nil {
		return err
	}
	list, err := r.client.ListIssues(ctx, r.repo)
	if err != nil {
		return err
	}
	byNumber := map[int]github.Issue{}
	for _, issue := range list {
		byNumber[issue.Number] = issue
	}
	for _, t := range sess.Plan.Tickets {
		if issue, ok := byNumber[sess.Issues[t.Key].Number]; ok {
			r.issues[t.Key] = issue
			r.started[t.Key] = started(issue)
		}
	}
	for _, wave := range waves {
		for _, t := range wave {
			if !slices.Contains(in.Keys, t.Key) {
				continue
			}
			if err := r.ticket(ctx, t); err != nil {
				return err
			}
		}
	}
	return nil
}

// started reports whether an issue must not get the label factory (again), and ends the wait of others.
func started(issue github.Issue) bool {
	return issue.State == "closed" || slices.ContainsFunc(issue.Labels, func(l github.Label) bool {
		// GitHub takes labels that differ only in capital letters as the same.
		return slices.ContainsFunc([]string{labelFactory, labelReview, labelDone}, func(name string) bool {
			return strings.EqualFold(l.Name, name)
		})
	})
}

// ticket releases one ticket, or says why not. Everything that can hold it back is found before the first write.
func (r *releaser) ticket(ctx context.Context, t plan.Ticket) error {
	const gone = "its issue is no longer in the repo"
	issue, ok := r.issues[t.Key]
	it := item(t.Key, title(t.Title), issue)
	hold := func(blockers []string, reason string) {
		r.result.NotReleased = append(r.result.NotReleased, Held{Item: it, Blockers: blockers, Reason: reason})
	}
	if !ok {
		hold([]string{}, gone)
		return nil
	}
	if r.started[t.Key] {
		r.result.Already = append(r.result.Already, it)
		return nil
	}
	blockers, after := []string{}, []string{}
	for _, key := range unique(t.After) {
		if !r.started[key] {
			blockers = append(blockers, key)
			continue
		}
		after = append(after, labelAfter+Key(r.repo, r.issues[key].Number))
	}
	if len(blockers) > 0 {
		hold(blockers, "")
		return nil
	}
	for _, name := range after {
		if n := utf8.RuneCountInString(name); n > maxLabel {
			hold(blockers, fmt.Sprintf("it needs the label %s with %d characters, and GitHub allows %d", name, n, maxLabel))
			return nil
		}
	}

	// The list was read a while ago. A person may have released or closed the issue since then.
	now, err := r.client.GetIssue(ctx, r.repo, issue.Number)
	var refused *github.Error
	if errors.As(err, &refused) && (refused.Status == http.StatusNotFound || refused.Status == http.StatusGone) {
		hold(blockers, gone)
		return nil
	}
	if err != nil {
		return err
	}
	if started(now) {
		r.started[t.Key] = true
		r.result.Already = append(r.result.Already, it)
		return nil
	}

	for _, name := range after {
		if err := r.label(ctx, github.Label{Name: name, Color: "c5def5", Description: "Proofmill waits for this ticket"}); err != nil {
			return err
		}
	}
	if err := r.label(ctx, github.Label{Name: labelFactory, Color: "fbca04", Description: "Proofmill builds this ticket"}); err != nil {
		return err
	}
	if len(after) > 0 {
		if err := r.client.AddLabels(ctx, r.repo, issue.Number, after); err != nil {
			return err
		}
	}
	if err := r.client.AddLabels(ctx, r.repo, issue.Number, []string{labelFactory}); err != nil {
		return err
	}
	r.started[t.Key] = true
	r.result.Released = append(r.result.Released, it)
	return nil
}

// label creates a label in the repo, once in a run.
func (r *releaser) label(ctx context.Context, label github.Label) error {
	if r.labels[label.Name] {
		return nil
	}
	if err := r.client.CreateLabel(ctx, r.repo, label); err != nil {
		return err
	}
	r.labels[label.Name] = true
	return nil
}
