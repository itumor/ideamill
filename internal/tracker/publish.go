// Package tracker turns the approved plan of a session into issues that are linked to each other.
package tracker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// The labels of published issues. None of them starts a factory: that is a second approval.
const (
	LabelEpic   = "ideamill-epic"
	LabelTicket = "ideamill-ticket"
)

var labels = []github.Label{
	{Name: LabelEpic, Color: "5319e7", Description: "Epic of a plan made with Ideamill"},
	{Name: LabelTicket, Color: "0e8a16", Description: "Ticket of a plan made with Ideamill"},
}

var (
	// ErrNotApproved means that nobody approved the present plan. GitHub was not called.
	ErrNotApproved = errors.New("the present plan is not approved")
	// ErrBusy means that the same session is being published already. GitHub was not called.
	ErrBusy = errors.New("this session is being published already")
	// ErrOtherRepo means that issues of the session are in another repo. GitHub was not called.
	ErrOtherRepo = errors.New("issues of this session are in another repo")
	// ErrChanged means that all issues were written, but that the session changed in the meantime.
	ErrChanged = errors.New("the plan or the repo was changed while it was published: approve it and publish again")
)

// Client is what Publish needs of GitHub. *github.Client has it.
type Client interface {
	Viewer(ctx context.Context) (github.User, error)
	ListIssues(ctx context.Context, repo string) ([]github.Issue, error)
	GetIssue(ctx context.Context, repo string, number int) (github.Issue, error)
	CreateLabel(ctx context.Context, repo string, label github.Label) error
	CreateIssue(ctx context.Context, repo string, issue github.NewIssue) (github.Issue, error)
	EditIssue(ctx context.Context, repo string, number int, change github.IssueChange) (github.Issue, error)
	ListSubIssues(ctx context.Context, repo string, number int) ([]github.Issue, error)
	AddSubIssue(ctx context.Context, repo string, parent int, child github.IssueID) error
	ListBlockedBy(ctx context.Context, repo string, number int) ([]github.Issue, error)
	AddBlockedBy(ctx context.Context, repo string, number int, blocker github.IssueID) error
}

var _ Client = (*github.Client)(nil)

// Session is a handle on a stored session. Publish stores the number of each issue through it at once.
type Session struct {
	Store *session.Store
	ID    string
}

// Item is an epic or a ticket in a Result.
type Item struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Number int    `json:"number"` // 0 in a dry run if the issue does not exist
	URL    string `json:"url"`
}

// Link is a link between two issues, by their keys.
type Link struct {
	From   string `json:"from"`             // the epic, or the ticket that waits
	To     string `json:"to"`               // its ticket, or the ticket that must be done first; "#12" is an old issue in place of one that was left out
	Reason string `json:"reason,omitempty"` // why it was not added
}

// Result says what Publish did, or what it would do in a dry run. Issues that needed no change are not in it.
type Result struct {
	DryRun    bool     `json:"dry_run"`
	Labels    []string `json:"labels"`     // created, unless they were there
	Created   []Item   `json:"created"`    // new issues
	Updated   []Item   `json:"updated"`    // issues with a new text
	Edited    []Item   `json:"edited"`     // left alone, because a person changed the title or the body
	Closed    []Item   `json:"closed"`     // left alone, because they are closed
	Missing   []Item   `json:"missing"`    // deleted or moved by a person, and not created again
	Dropped   []Item   `json:"dropped"`    // issues of keys that are no longer in the plan
	SubIssues []Link   `json:"sub_issues"` // added
	BlockedBy []Link   `json:"blocked_by"` // added
	NotLinked []Link   `json:"not_linked"` // links that GitHub does not accept
	Doubles   []Double `json:"doubles"`    // tickets without an issue that look like an old one, with the choice of the person
}

// running holds the Sessions that are being published.
var running sync.Map

var goodKey = regexp.MustCompile(`^[a-z0-9-]+$`)

// Publish creates or updates the issues of the approved plan and links them. After an error it can be called again:
// it finds what is there already and adds only what is missing. The Result also holds what was done before an error.
func Publish(ctx context.Context, client Client, s Session, dryRun bool) (Result, error) {
	p := &publisher{
		client: client, handle: s, dryRun: dryRun,
		found: map[string]*found{}, leftOut: map[string]*found{},
		result: Result{
			DryRun: dryRun, Labels: []string{}, Created: []Item{}, Updated: []Item{}, Edited: []Item{}, Closed: []Item{},
			Missing: []Item{}, Dropped: []Item{}, SubIssues: []Link{}, BlockedBy: []Link{}, NotLinked: []Link{},
			Doubles: []Double{},
		},
	}
	if err := p.publish(ctx); err != nil {
		return p.result, fmt.Errorf("publish session %s: %w", s.ID, err)
	}
	return p.result, nil
}

type publisher struct {
	client Client
	handle Session
	dryRun bool

	session *session.Session // as it was at the start
	plan    plan.Plan
	hash    string
	waves   [][]plan.Ticket
	stored  map[string]session.Issue // session.Issues, kept up to date

	found   map[string]*found // by key; only issues that exist, or that a dry run would create
	others  []github.Issue    // the issues of the repo that are not of this session, open and closed
	leftOut map[string]*found // key of a ticket that a person left out -> the old issue
	result  Result
}

// found is the issue of a key.
type found struct {
	github.Issue
	missing bool // it has a number, but it is no longer in the repo
	fresh   bool // created in this run
}

// linkable reports whether links of the issue may be changed.
func (f *found) linkable() bool { return !f.missing && f.State != "closed" }

func (p *publisher) publish(ctx context.Context) error {
	if _, busy := running.LoadOrStore(p.handle, true); busy {
		return ErrBusy
	}
	defer running.Delete(p.handle)

	if err := p.load(); err != nil {
		return err
	}
	if err := p.find(ctx); err != nil {
		return err
	}
	p.compare()
	if err := p.labels(ctx); err != nil {
		return err
	}
	for _, e := range p.plan.Epics {
		body := epicBody(p.session.ID, e, p.plan.Milestones)
		if err := p.issue(ctx, e.Key, title(e.Title), body, LabelEpic); err != nil {
			return err
		}
	}
	for _, wave := range p.waves {
		for _, t := range wave {
			if p.leftOut[t.Key] != nil {
				continue
			}
			if err := p.issue(ctx, t.Key, title(t.Title), p.body(t), LabelTicket); err != nil {
				return err
			}
		}
	}
	if err := p.subIssues(ctx); err != nil {
		return err
	}
	if err := p.blockedBy(ctx); err != nil {
		return err
	}
	return p.finish()
}

// load reads the session and refuses everything that must not reach GitHub.
func (p *publisher) load() error {
	sess, err := p.handle.Store.Get(p.handle.ID)
	if err != nil {
		return err
	}
	if sess.Plan == nil {
		return fmt.Errorf("%w: there is no plan", ErrNotApproved)
	}
	p.session, p.plan, p.hash = sess, *sess.Plan, plan.Hash(*sess.Plan)
	if err := approved(sess, p.hash); err != nil {
		return err
	}
	if sess.Repo == "" {
		return errors.New("the session has no repo: choose one first")
	}
	p.stored = sess.Issues
	if p.stored == nil {
		p.stored = map[string]session.Issue{}
	}
	for key, issue := range p.stored {
		if !strings.EqualFold(issue.Repo, sess.Repo) {
			return fmt.Errorf("%w: %s is in %s, and the session names %s", ErrOtherRepo, key, issue.Repo, sess.Repo)
		}
	}
	return p.check()
}

func approved(sess *session.Session, hash string) error {
	if sess.Stage != session.StageApproved && sess.Stage != session.StagePublished {
		return fmt.Errorf("%w: the stage is %q", ErrNotApproved, sess.Stage)
	}
	if _, ok := sess.Approvals[hash]; !ok {
		return ErrNotApproved
	}
	return nil
}

// check finds what would make Publish stop in the middle. Epics and tickets share the keys of the session.
func (p *publisher) check() error {
	used := map[string]bool{}
	check := func(kind, key, text, body string) error {
		switch {
		case !goodKey.MatchString(key):
			return fmt.Errorf("the %s key %q may only have small letters, digits and hyphens", kind, key)
		case used[key]:
			return fmt.Errorf("the key %q is used twice", key)
		case title(text) == "":
			return fmt.Errorf("the %s %s has no title", kind, key)
		case utf8.RuneCountInString(body) > maxBody:
			return fmt.Errorf("the text of the %s %s is longer than GitHub allows", kind, key)
		}
		used[key] = true
		return nil
	}
	for _, e := range p.plan.Epics {
		if err := check("epic", e.Key, e.Title, epicBody(p.session.ID, e, p.plan.Milestones)); err != nil {
			return err
		}
	}
	for _, t := range p.plan.Tickets {
		if !slices.ContainsFunc(p.plan.Epics, func(e plan.Epic) bool { return e.Key == t.Epic }) {
			return fmt.Errorf("the ticket %s names the epic %q, which does not exist", t.Key, t.Epic)
		}
		if err := check("ticket", t.Key, t.Title, p.body(t)); err != nil {
			return err
		}
	}
	if len(used) == 0 {
		return errors.New("the plan has no epics and no tickets")
	}
	var err error
	p.waves, err = plan.Order(p.plan)
	return err
}

// find looks up the issues of all keys: first by the stored number, then by the hidden line.
func (p *publisher) find(ctx context.Context) error {
	viewer, err := p.client.Viewer(ctx)
	if err != nil {
		return err
	}
	issues, err := p.client.ListIssues(ctx, p.session.Repo)
	if err != nil {
		return err
	}
	byNumber, byKey, own := map[int]github.Issue{}, map[string]github.Issue{}, map[int]bool{}
	for _, issue := range issues {
		byNumber[issue.Number] = issue
		if issue.User.ID != viewer.ID {
			continue // everybody can write the hidden line
		}
		key := markedKey(p.session.ID, issue.Body)
		own[issue.Number] = key != ""
		if first, ok := byKey[key]; key != "" && (!ok || issue.Number < first.Number) {
			byKey[key] = issue
		}
	}
	for key, issue := range byKey {
		p.found[key] = &found{Issue: issue}
	}
	for key, s := range p.stored {
		if s.Number == 0 {
			continue
		}
		own[s.Number] = true
		if issue, ok := byNumber[s.Number]; ok {
			p.found[key] = &found{Issue: issue}
		} else if p.found[key] == nil {
			p.found[key] = &found{Issue: github.Issue{Number: s.Number, ID: github.IssueID(s.ID)}, missing: true}
		}
	}
	for _, issue := range issues {
		if !own[issue.Number] {
			p.others = append(p.others, issue)
		}
	}

	inPlan := map[string]bool{}
	for _, e := range p.plan.Epics {
		inPlan[e.Key] = true
	}
	for _, t := range p.plan.Tickets {
		inPlan[t.Key] = true
	}
	for key, f := range p.found {
		// What was lost with an answer of GitHub is stored now: the number, and that the text arrived.
		if !f.missing {
			before := p.stored[key]
			s := before
			s.Repo, s.Number, s.ID = p.session.Repo, f.Number, int64(f.ID)
			if s.Sending != "" && s.Sending == textHash(f.Title, f.Body) {
				s.Hash, s.Sending = s.Sending, ""
			}
			if s != before {
				if err := p.store(key, s); err != nil {
					return err
				}
			}
		}
		if !inPlan[key] {
			p.result.Dropped = append(p.result.Dropped, item(key, f.Title, f.Issue))
		}
	}
	slices.SortFunc(p.result.Dropped, func(a, b Item) int { return a.Number - b.Number })
	return nil
}

// labels creates the labels that new issues need.
func (p *publisher) labels(ctx context.Context) error {
	needed := map[string]bool{}
	for _, e := range p.plan.Epics {
		needed[LabelEpic] = needed[LabelEpic] || p.found[e.Key] == nil
	}
	for _, t := range p.plan.Tickets {
		needed[LabelTicket] = needed[LabelTicket] || p.found[t.Key] == nil && p.leftOut[t.Key] == nil
	}
	for _, label := range labels {
		if !needed[label.Name] {
			continue
		}
		if !p.dryRun {
			if err := p.client.CreateLabel(ctx, p.session.Repo, label); err != nil {
				return err
			}
		}
		p.result.Labels = append(p.result.Labels, label.Name)
	}
	return nil
}

// issue brings one issue to the text of the plan.
func (p *publisher) issue(ctx context.Context, key, title, body, label string) error {
	f, hash := p.found[key], textHash(title, body)
	if f == nil {
		return p.create(ctx, key, github.NewIssue{Title: title, Body: body, Labels: []string{label}}, hash)
	}
	if f.missing {
		p.result.Missing = append(p.result.Missing, item(key, title, f.Issue))
		return nil
	}
	if p.leave(key, f, hash) {
		return nil
	}
	if !p.dryRun {
		// The list was read a while ago. A person may have edited or closed the issue since then.
		now, err := p.client.GetIssue(ctx, p.session.Repo, f.Number)
		if err != nil {
			return err
		}
		f.Issue = now
		if p.leave(key, f, hash) {
			return nil
		}
		s := p.stored[key]
		s.Hash, s.Sending = textHash(f.Title, f.Body), hash
		if err := p.store(key, s); err != nil {
			return err
		}
		if _, err := p.client.EditIssue(ctx, p.session.Repo, f.Number, github.IssueChange{Title: &title, Body: &body}); err != nil {
			return err
		}
		s.Hash, s.Sending = hash, ""
		if err := p.store(key, s); err != nil {
			return err
		}
	}
	p.result.Updated = append(p.result.Updated, item(key, title, f.Issue))
	return nil
}

// leave reports whether an issue keeps its text, and names it if there is a reason that a person should know.
func (p *publisher) leave(key string, f *found, hash string) bool {
	s, present := p.stored[key], textHash(f.Title, f.Body)
	switch {
	case f.State == "closed":
		p.result.Closed = append(p.result.Closed, item(key, f.Title, f.Issue))
	case present == hash:
	case present != s.Hash && present != s.Sending:
		p.result.Edited = append(p.result.Edited, item(key, f.Title, f.Issue))
	default:
		return false
	}
	return true
}

func (p *publisher) create(ctx context.Context, key string, issue github.NewIssue, hash string) error {
	if p.dryRun {
		p.found[key] = &found{fresh: true}
		p.result.Created = append(p.result.Created, item(key, issue.Title, github.Issue{}))
		return nil
	}
	s := session.Issue{Repo: p.session.Repo, Sending: hash}
	if err := p.store(key, s); err != nil {
		return err
	}
	made, err := p.client.CreateIssue(ctx, p.session.Repo, issue)
	if err != nil {
		var refused *github.Error
		if errors.As(err, &refused) && !errors.Is(err, github.ErrOutcomeUnknown) {
			// Certainly not created, so the session is not bound to this repo.
			return errors.Join(err, p.forget(key))
		}
		return err
	}
	s.Number, s.ID, s.Hash, s.Sending = made.Number, int64(made.ID), hash, ""
	if err := p.store(key, s); err != nil {
		return err
	}
	p.found[key] = &found{Issue: made, fresh: true}
	p.result.Created = append(p.result.Created, item(key, issue.Title, made))
	return nil
}

// waits returns the references to the tickets that t waits for.
func (p *publisher) waits(t plan.Ticket) []string {
	var refs []string
	for _, key := range unique(t.After) {
		if f := p.blocker(key); f != nil && f.Number != 0 {
			refs = append(refs, fmt.Sprintf("#%d", f.Number))
		} else {
			refs = append(refs, markdown(key)) // only before the first call and in a dry run
		}
	}
	return unique(refs) // two tickets can be left out for the same issue
}

// blocker returns the issue that stands for the key where others wait for it: the old one if the ticket was left out.
func (p *publisher) blocker(key string) *found {
	if old := p.leftOut[key]; old != nil {
		return old
	}
	return p.found[key]
}

func (p *publisher) subIssues(ctx context.Context) error {
	// An issue has one parent at most, so all epics are read before anything is added.
	parents := map[github.IssueID]string{}
	for _, e := range p.plan.Epics {
		f := p.found[e.Key]
		if f.missing || f.fresh {
			continue
		}
		children, err := p.client.ListSubIssues(ctx, p.session.Repo, f.Number)
		if err != nil {
			return err
		}
		for _, child := range children {
			parents[child.ID] = e.Key
		}
	}
	for _, t := range p.plan.Tickets {
		if p.leftOut[t.Key] != nil {
			continue
		}
		epic, child, link := p.found[t.Epic], p.found[t.Key], Link{From: t.Epic, To: t.Key}
		if !epic.linkable() || !child.linkable() {
			continue
		}
		if parent := parents[child.ID]; child.ID != 0 && parent != "" {
			if parent != t.Epic {
				link.Reason = "it is a sub-issue of the epic " + parent + ": move it on GitHub"
				p.result.NotLinked = append(p.result.NotLinked, link)
			}
			continue
		}
		err := p.link(&p.result.SubIssues, link, func() error {
			return p.client.AddSubIssue(ctx, p.session.Repo, epic.Number, child.ID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *publisher) blockedBy(ctx context.Context) error {
	for _, t := range p.plan.Tickets {
		f := p.found[t.Key]
		if len(t.After) == 0 || p.leftOut[t.Key] != nil || !f.linkable() {
			continue
		}
		var present []github.Issue
		if !f.fresh {
			var err error
			if present, err = p.client.ListBlockedBy(ctx, p.session.Repo, f.Number); err != nil {
				return err
			}
		}
		for _, key := range unique(t.After) {
			blocker, link := p.blocker(key), Link{From: t.Key, To: key}
			there := slices.ContainsFunc(present, func(i github.Issue) bool { return i.ID == blocker.ID })
			if there || !blocker.linkable() {
				continue
			}
			if p.leftOut[key] != nil {
				link.To = fmt.Sprintf("#%d", blocker.Number)
				present = append(present, blocker.Issue) // another ticket can be left out for the same issue
			}
			err := p.link(&p.result.BlockedBy, link, func() error {
				return p.client.AddBlockedBy(ctx, p.session.Repo, f.Number, blocker.ID)
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// link adds one link. A link that GitHub refuses for good, such as one to a second parent, is named and does not stop the rest.
func (p *publisher) link(added *[]Link, link Link, add func() error) error {
	if !p.dryRun {
		if err := add(); err != nil {
			var refused *github.Error
			if !errors.As(err, &refused) || refused.Status != http.StatusUnprocessableEntity {
				return err
			}
			link.Reason = refused.Message
			p.result.NotLinked = append(p.result.NotLinked, link)
			return nil
		}
	}
	*added = append(*added, link)
	return nil
}

// finish sets the stage, if the session still has the plan and the repo that were published.
func (p *publisher) finish() error {
	if p.dryRun {
		return nil
	}
	_, err := p.handle.Store.Update(p.handle.ID, func(sess *session.Session) error {
		if sess.Plan == nil || plan.Hash(*sess.Plan) != p.hash || sess.Repo != p.session.Repo || approved(sess, p.hash) != nil {
			return ErrChanged
		}
		sess.Stage = session.StagePublished
		return nil
	})
	return err
}

// store writes what is known about an issue to the disk. A dry run writes nothing.
func (p *publisher) store(key string, issue session.Issue) error {
	if p.dryRun {
		return nil
	}
	p.stored[key] = issue
	_, err := p.handle.Store.Update(p.handle.ID, func(sess *session.Session) error {
		if sess.Issues == nil {
			sess.Issues = map[string]session.Issue{}
		}
		sess.Issues[key] = issue
		return nil
	})
	return err
}

func (p *publisher) forget(key string) error {
	delete(p.stored, key)
	_, err := p.handle.Store.Update(p.handle.ID, func(sess *session.Session) error {
		delete(sess.Issues, key)
		return nil
	})
	return err
}

func item(key, title string, issue github.Issue) Item {
	return Item{Key: key, Title: title, Number: issue.Number, URL: issue.URL}
}

// unique removes repeated keys and keeps the order.
func unique(keys []string) []string {
	var out []string
	for _, key := range keys {
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}
