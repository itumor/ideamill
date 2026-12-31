package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	perPage      = 100
	maxPages     = 1000 // a server that never ends must not fill the memory
	maxLabelName = 50
)

// IssueID is the field "id" of an issue. Links between issues need it. It is not the number that people see.
type IssueID int64

// User is an account on GitHub. The id stays when the login changes.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

// Issue is an issue, or a pull request where PullRequest is set.
type Issue struct {
	ID          IssueID      `json:"id"`
	Number      int          `json:"number"`
	Title       string       `json:"title"`
	Body        string       `json:"body"`
	State       string       `json:"state"`        // open or closed
	StateReason string       `json:"state_reason"` // such as completed or not_planned
	URL         string       `json:"html_url"`
	User        User         `json:"user"` // the author; empty when the account is gone
	Labels      []Label      `json:"labels"`
	Created     time.Time    `json:"created_at"`
	Updated     time.Time    `json:"updated_at"`
	Closed      *time.Time   `json:"closed_at"`
	PullRequest *PullRequest `json:"pull_request"`
}

// PullRequest is what an issue says about the pull request that it is.
type PullRequest struct {
	URL    string     `json:"html_url"`
	Merged *time.Time `json:"merged_at"`
}

// Label is a label of a repo.
type Label struct {
	Name        string `json:"name"`
	Color       string `json:"color"` // six hex digits without #
	Description string `json:"description"`
}

// NewIssue is an issue to create.
type NewIssue struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Labels []string `json:"labels,omitempty"`
}

// IssueChange is what to change in an issue. A nil field stays as it is.
type IssueChange struct {
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
	State *string `json:"state,omitempty"` // open or closed
}

// Event is one entry in the timeline of an issue.
type Event struct {
	Event   string    `json:"event"` // such as cross-referenced, labeled, reopened or commented
	Created time.Time `json:"created_at"`
	Source  *Source   `json:"source"`
	Actor   Actor     `json:"actor"` // who did it; empty when the account is gone
	Label   Label     `json:"label"` // of labeled and unlabeled
	Body    string    `json:"body"`  // of a comment
}

// Actor is the account that caused an event.
type Actor struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Type  string `json:"type"` // User, or Bot for an app
}

// Source is where a cross-reference comes from.
type Source struct {
	Issue *Issue `json:"issue"`
}

// Tree is the list of all paths of a branch.
type Tree struct {
	Entries   []TreeEntry `json:"tree"`
	Truncated bool        `json:"truncated"` // there are more paths than GitHub returns
}

// TreeEntry is a file or a folder.
type TreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"` // blob is a file, tree a folder, commit a submodule
	Size int64  `json:"size"`
}

// Viewer returns the owner of the token.
func (c *Client) Viewer(ctx context.Context) (User, error) {
	r := request{what: "read the owner of the token", method: http.MethodGet, path: "/user"}
	var user User
	if err := c.do(ctx, r, &user); err != nil {
		return User{}, err
	}
	if user.ID == 0 {
		return User{}, c.fail(r.what, 0, "the answer of GitHub has no id")
	}
	return user, nil
}

// IsPublic reports whether everybody can read the repo. An answer that does not say so is an error.
func (c *Client) IsPublic(ctx context.Context, repo string) (bool, error) {
	r := request{what: "ask whether everybody can read " + repo, method: http.MethodGet}
	var err error
	if r.path, err = repoPath(repo, ""); err != nil {
		return false, c.fail(r.what, 0, err.Error())
	}
	var answer struct {
		Private *bool `json:"private"`
	}
	err = c.do(ctx, r, &answer)
	if hasStatus(err, http.StatusNotFound) {
		return false, c.fail(r.what, http.StatusNotFound, "the name is wrong, or the token may not read the repo", ErrNoRepo)
	}
	if err != nil {
		return false, err
	}
	if answer.Private == nil {
		return false, c.fail(r.what, 0, "the answer of GitHub does not say whether the repo is private")
	}
	return !*answer.Private, nil
}

// GetIssue returns one issue as it is now. An issue that was moved to another repo is an error.
func (c *Client) GetIssue(ctx context.Context, repo string, number int) (Issue, error) {
	r := request{what: fmt.Sprintf("read issue %d of %s", number, repo), method: http.MethodGet}
	below, err := issuePath(number, "")
	if err == nil {
		r.path, err = repoPath(repo, below)
	}
	if err != nil {
		return Issue{}, c.fail(r.what, 0, err.Error())
	}
	var issue Issue
	if err := c.do(ctx, r, &issue); err != nil {
		return Issue{}, err
	}
	if issue.ID == 0 || issue.Number != number {
		return Issue{}, c.fail(r.what, 0, "GitHub answered with another issue; it may have been moved")
	}
	return issue, nil
}

// ListIssues returns all issues of the repo, open and closed, without pull requests. A repo is written owner/name.
func (c *Client) ListIssues(ctx context.Context, repo string) ([]Issue, error) {
	issues, err := list[Issue](ctx, c, "list the issues of "+repo, repo, "/issues?state=all&")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(issues, func(i Issue) bool { return i.PullRequest != nil }), nil
}

// CreateIssue creates an issue and returns it with its number and id.
func (c *Client) CreateIssue(ctx context.Context, repo string, issue NewIssue) (Issue, error) {
	r := request{what: "create an issue in " + repo, method: http.MethodPost, body: issue}
	if strings.TrimSpace(issue.Title) == "" {
		return Issue{}, c.fail(r.what, 0, "the title is empty")
	}
	return c.writeIssue(ctx, r, repo, "/issues")
}

// EditIssue changes title, body or state of an issue and returns the issue.
func (c *Client) EditIssue(ctx context.Context, repo string, number int, change IssueChange) (Issue, error) {
	r := request{what: fmt.Sprintf("change issue %d of %s", number, repo), method: http.MethodPatch, body: change}
	if change == (IssueChange{}) {
		return Issue{}, c.fail(r.what, 0, "there is nothing to change")
	}
	below, err := issuePath(number, "")
	if err != nil {
		return Issue{}, c.fail(r.what, 0, err.Error())
	}
	return c.writeIssue(ctx, r, repo, below)
}

func (c *Client) writeIssue(ctx context.Context, r request, repo, below string) (Issue, error) {
	var err error
	if r.path, err = repoPath(repo, below); err != nil {
		return Issue{}, c.fail(r.what, 0, err.Error())
	}
	var issue Issue
	if err := c.do(ctx, r, &issue); err != nil {
		return Issue{}, err
	}
	if issue.ID == 0 || issue.Number == 0 {
		return Issue{}, c.fail(r.what, 0, "the answer of GitHub has no number or no id", ErrOutcomeUnknown)
	}
	return issue, nil
}

// AddLabels adds labels to an issue and keeps those that it has.
func (c *Client) AddLabels(ctx context.Context, repo string, number int, labels []string) error {
	if len(labels) == 0 {
		return nil
	}
	return c.post(ctx, fmt.Sprintf("add labels to issue %d of %s", number, repo), repo, number, "/labels",
		map[string][]string{"labels": labels})
}

// CreateLabel creates a label in the repo. A label that is there already is a success and stays as it is.
func (c *Client) CreateLabel(ctx context.Context, repo string, label Label) error {
	r := request{what: fmt.Sprintf("create the label %q in %s", label.Name, repo), method: http.MethodPost, body: label}
	if n := utf8.RuneCountInString(label.Name); n == 0 || n > maxLabelName {
		return c.fail(r.what, 0, fmt.Sprintf("the name of a label needs 1 to %d characters", maxLabelName))
	}
	var err error
	if r.path, err = repoPath(repo, "/labels"); err != nil {
		return c.fail(r.what, 0, err.Error())
	}
	err = c.do(ctx, r, nil)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusUnprocessableEntity && e.exists {
		return nil
	}
	return err
}

// AddSubIssue makes the issue with the id child a sub-issue of the issue with the number parent.
func (c *Client) AddSubIssue(ctx context.Context, repo string, parent int, child IssueID) error {
	return c.post(ctx, fmt.Sprintf("add a sub-issue to issue %d of %s", parent, repo), repo, parent, "/sub_issues",
		map[string]IssueID{"sub_issue_id": child})
}

// ListSubIssues returns the sub-issues of an issue.
func (c *Client) ListSubIssues(ctx context.Context, repo string, number int) ([]Issue, error) {
	return listOfIssue[Issue](ctx, c, "sub-issues", repo, number, "/sub_issues")
}

// AddBlockedBy says that the issue with the id blocker must be done before the issue with the number.
func (c *Client) AddBlockedBy(ctx context.Context, repo string, number int, blocker IssueID) error {
	return c.post(ctx, fmt.Sprintf("add a blocking issue to issue %d of %s", number, repo), repo, number,
		"/dependencies/blocked_by", map[string]IssueID{"issue_id": blocker})
}

// ListBlockedBy returns the issues that must be done before this one.
func (c *Client) ListBlockedBy(ctx context.Context, repo string, number int) ([]Issue, error) {
	return listOfIssue[Issue](ctx, c, "blocking issues", repo, number, "/dependencies/blocked_by")
}

// Timeline returns all events of an issue.
func (c *Client) Timeline(ctx context.Context, repo string, number int) ([]Event, error) {
	return listOfIssue[Event](ctx, c, "events", repo, number, "/timeline")
}

// ReadFile returns a file of the default branch. The path of a folder or a submodule is an error.
func (c *Client) ReadFile(ctx context.Context, repo, path string) ([]byte, error) {
	r := request{what: fmt.Sprintf("read the file %q of %s", path, repo), method: http.MethodGet, accept: acceptRaw}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, c.fail(r.what, 0, "this is not a path inside a repo")
		}
		parts[i] = url.PathEscape(part)
	}
	var err error
	if r.path, err = repoPath(repo, "/contents/"+strings.Join(parts, "/")); err != nil {
		return nil, c.fail(r.what, 0, err.Error())
	}
	a, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	if a.bodyErr != nil {
		return nil, c.unreadable(r, a, a.bodyErr)
	}
	if notFile(path, a.body) {
		return nil, c.fail(r.what, 0, "this is a folder or a submodule, not a file")
	}
	return a.body, nil
}

// notFile recognizes the JSON with which GitHub describes a folder or a submodule instead of sending a file.
// Files can be JSON too, so the description must name exactly the path that was asked for.
func notFile(path string, body []byte) bool {
	type entry struct{ Type, Name, Path, SHA string }
	var one entry
	if json.Unmarshal(body, &one) == nil {
		return one.Type == "submodule" && one.Path == path && one.SHA != ""
	}
	var entries []entry
	if json.Unmarshal(body, &entries) != nil || len(entries) == 0 {
		return false
	}
	return !slices.ContainsFunc(entries, func(e entry) bool {
		return e.Type == "" || e.SHA == "" || e.Name == "" || e.Path != path+"/"+e.Name
	})
}

// ReadTree returns all paths of a branch. Look at Truncated before you rely on a path not being there.
func (c *Client) ReadTree(ctx context.Context, repo, branch string) (Tree, error) {
	r := request{what: fmt.Sprintf("read the tree of %q of %s", branch, repo), method: http.MethodGet}
	if branch == "" || branch == "." || strings.Contains(branch, "..") {
		return Tree{}, c.fail(r.what, 0, "this is not the name of a branch")
	}
	var err error
	if r.path, err = repoPath(repo, "/git/trees/"+url.PathEscape(branch)+"?recursive=1"); err != nil {
		return Tree{}, c.fail(r.what, 0, err.Error())
	}
	var tree Tree
	if err := c.do(ctx, r, &tree); err != nil {
		return Tree{}, err
	}
	return tree, nil
}

// post sends a write about one issue whose answer is not needed.
func (c *Client) post(ctx context.Context, what, repo string, number int, below string, body any) error {
	path, err := issuePath(number, below)
	if err == nil {
		path, err = repoPath(repo, path)
	}
	if err != nil {
		return c.fail(what, 0, err.Error())
	}
	return c.do(ctx, request{what: what, method: http.MethodPost, path: path, body: body}, nil)
}

func listOfIssue[T any](ctx context.Context, c *Client, things, repo string, number int, below string) ([]T, error) {
	what := fmt.Sprintf("list the %s of issue %d of %s", things, number, repo)
	path, err := issuePath(number, below+"?")
	if err != nil {
		return nil, c.fail(what, 0, err.Error())
	}
	return list[T](ctx, c, what, repo, path)
}

// list reads all pages. below ends where the numbers of the page are added to the query.
func list[T any](ctx context.Context, c *Client, what, repo, below string) ([]T, error) {
	path, err := repoPath(repo, below)
	if err != nil {
		return nil, c.fail(what, 0, err.Error())
	}
	var all []T
	for page := 1; page <= maxPages; page++ {
		var items []T
		r := request{what: what, method: http.MethodGet, path: fmt.Sprintf("%sper_page=%d&page=%d", path, perPage, page)}
		if err := c.do(ctx, r, &items); err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < perPage {
			return all, nil
		}
	}
	return nil, c.fail(what, 0, fmt.Sprintf("there are more than %d pages", maxPages))
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9._-]+$`)

func repoPath(repo, below string) (string, error) {
	if !repoName.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return "", errors.New("a repo is written owner/name")
	}
	return "/repos/" + repo + below, nil
}

func issuePath(number int, below string) (string, error) {
	if number <= 0 {
		return "", errors.New("the number of an issue is more than 0")
	}
	return fmt.Sprintf("/issues/%d%s", number, below), nil
}
