package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	perPage  = 100
	maxPages = 1000 // a server that never ends must not fill the memory

	// linkType is the only kind of link that needs no paid plan. It has no direction.
	linkType = "relates_to"
)

// project is what GitLab says about a project.
type project struct {
	ID         int64  `json:"id"`
	Visibility string `json:"visibility"` // public, internal or private
}

type user struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// wireIssue is an issue as GitLab writes it. A field that is null stays empty.
type wireIssue struct {
	ID          int64      `json:"id"`         // on the whole server; nothing here needs it
	IID         int        `json:"iid"`        // in the project: the number that people see and that calls want
	Project     int64      `json:"project_id"` // where it is; a link can lead to another project
	Title       string     `json:"title"`
	Description string     `json:"description"`
	State       string     `json:"state"` // opened or closed
	URL         string     `json:"web_url"`
	Author      user       `json:"author"`
	Labels      []string   `json:"labels"`
	Created     time.Time  `json:"created_at"`
	Updated     time.Time  `json:"updated_at"`
	Closed      *time.Time `json:"closed_at"`
}

// issue translates. The ID is the number, because that is what a link wants.
func (w wireIssue) issue() issue.Issue {
	out := issue.Issue{
		ID: issue.ID(w.IID), Number: w.IID, Title: w.Title, Body: w.Description, State: w.State, URL: w.URL,
		User:    issue.User{ID: w.Author.ID, Login: w.Author.Username},
		Created: w.Created, Updated: w.Updated, Closed: w.Closed,
	}
	if w.State == "opened" {
		out.State = "open"
	}
	for _, name := range w.Labels {
		out.Labels = append(out.Labels, issue.Label{Name: name})
	}
	return out
}

// Viewer returns the owner of the token.
func (c *Client) Viewer(ctx context.Context) (issue.User, error) {
	r := request{what: "read the owner of the token", method: http.MethodGet, path: "/user"}
	var u user
	if _, err := c.do(ctx, r, &u); err != nil {
		return issue.User{}, err
	}
	if u.ID == 0 {
		return issue.User{}, c.fail(r.what, 0, "the answer of GitLab has no id")
	}
	return issue.User{ID: u.ID, Login: u.Username}, nil
}

// IsPublic reports whether everybody can read the project. A project that is internal, which everybody with an
// account on the server can read, is not public. An answer that does not name the visibility is an error.
func (c *Client) IsPublic(ctx context.Context, repo string) (bool, error) {
	what := "ask whether everybody can read " + repo
	p, err := c.project(ctx, what, repo)
	if err != nil {
		return false, err
	}
	switch p.Visibility {
	case "public", "internal", "private":
		return p.Visibility == "public", nil
	}
	return false, c.fail(what, 0, "the answer of GitLab does not say who can read the project")
}

func (c *Client) project(ctx context.Context, what, repo string) (project, error) {
	r, err := c.request(what, http.MethodGet, repo, "", nil)
	if err != nil {
		return project{}, err
	}
	var p project
	_, err = c.do(ctx, r, &p)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		return project{}, c.fail(what, e.Status, "the name is wrong, or the token may not read the project", ErrNoRepo)
	}
	if err != nil {
		return project{}, err
	}
	if p.ID == 0 {
		return project{}, c.fail(what, 0, "the answer of GitLab has no id")
	}
	c.projectsMu.Lock()
	defer c.projectsMu.Unlock()
	c.projects[repo] = p.ID
	return p, nil
}

// projectID asks GitLab only once for each project.
func (c *Client) projectID(ctx context.Context, repo string) (int64, error) {
	c.projectsMu.Lock()
	id := c.projects[repo]
	c.projectsMu.Unlock()
	if id != 0 {
		return id, nil
	}
	p, err := c.project(ctx, "read the project "+repo, repo)
	return p.ID, err
}

// GetIssue returns one issue as it is now.
func (c *Client) GetIssue(ctx context.Context, repo string, number int) (issue.Issue, error) {
	r, err := c.issueRequest(fmt.Sprintf("read issue %d of %s", number, repo), http.MethodGet, repo, number, "", nil)
	if err != nil {
		return issue.Issue{}, err
	}
	return c.oneIssue(ctx, r, number)
}

// ListIssues returns all issues of the project, open and closed. The oldest come first, so that an issue which
// somebody creates meanwhile does not move the others to another page.
func (c *Client) ListIssues(ctx context.Context, repo string) ([]issue.Issue, error) {
	what := "list the issues of " + repo
	var all []issue.Issue
	for page := 1; page <= maxPages; page++ {
		r, err := c.request(what, http.MethodGet, repo,
			fmt.Sprintf("/issues?scope=all&state=all&order_by=created_at&sort=asc&per_page=%d&page=%d", perPage, page), nil)
		if err != nil {
			return nil, err
		}
		var items []wireIssue
		header, err := c.do(ctx, r, &items)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			all = append(all, item.issue())
		}
		// The header is empty on the last page. A proxy can take it out; then the page with few issues is the last.
		next, named := header["X-Next-Page"]
		if named && strings.Join(next, "") == "" || !named && len(items) < perPage {
			return all, nil
		}
	}
	return nil, c.fail(what, 0, fmt.Sprintf("there are more than %d pages", maxPages))
}

// CreateIssue creates an issue and returns it with its number.
func (c *Client) CreateIssue(ctx context.Context, repo string, in issue.New) (issue.Issue, error) {
	what := "create an issue in " + repo
	if strings.TrimSpace(in.Title) == "" {
		return issue.Issue{}, c.fail(what, 0, "the title is empty")
	}
	body := map[string]string{"title": in.Title, "description": in.Body}
	if len(in.Labels) > 0 {
		body["labels"] = strings.Join(in.Labels, ",")
	}
	r, err := c.request(what, http.MethodPost, repo, "/issues", body)
	if err != nil {
		return issue.Issue{}, err
	}
	return c.oneIssue(ctx, r, 0)
}

// EditIssue changes title, body or state of an issue and returns the issue.
func (c *Client) EditIssue(ctx context.Context, repo string, number int, change issue.Change) (issue.Issue, error) {
	what := fmt.Sprintf("change issue %d of %s", number, repo)
	body := map[string]string{}
	if change.Title != nil {
		body["title"] = *change.Title
	}
	if change.Body != nil {
		body["description"] = *change.Body
	}
	if change.State != nil {
		event, ok := map[string]string{"open": "reopen", "closed": "close"}[*change.State]
		if !ok {
			return issue.Issue{}, c.fail(what, 0, "the state of an issue is open or closed")
		}
		body["state_event"] = event
	}
	if len(body) == 0 {
		return issue.Issue{}, c.fail(what, 0, "there is nothing to change")
	}
	r, err := c.issueRequest(what, http.MethodPut, repo, number, "", body)
	if err != nil {
		return issue.Issue{}, err
	}
	return c.oneIssue(ctx, r, number)
}

// oneIssue sends a request that is answered with one issue. A number of 0 accepts every issue.
func (c *Client) oneIssue(ctx context.Context, r request, number int) (issue.Issue, error) {
	var w wireIssue
	if _, err := c.do(ctx, r, &w); err != nil {
		return issue.Issue{}, err
	}
	if w.IID == 0 || number != 0 && w.IID != number {
		var kinds []error
		if r.writes() {
			kinds = append(kinds, ErrOutcomeUnknown)
		}
		return issue.Issue{}, c.fail(r.what, 0, "the answer of GitLab has no number, or that of another issue", kinds...)
	}
	return w.issue(), nil
}

// CreateLabel creates a label in the project. A label that is there already, in the project or in a group above
// it, is a success and stays as it is.
func (c *Client) CreateLabel(ctx context.Context, repo string, label issue.Label) error {
	what := fmt.Sprintf("create the label %q in %s", label.Name, repo)
	if label.Name == "" || strings.Contains(label.Name, ",") {
		return c.fail(what, 0, "the name of a label is not empty and has no comma")
	}
	r, err := c.request(what, http.MethodPost, repo, "/labels",
		map[string]string{"name": label.Name, "color": "#" + label.Color, "description": label.Description})
	if err != nil {
		return err
	}
	var made map[string]any // not needed, but a page of a proxy is no success
	_, err = c.do(ctx, r, &made)
	return unlessThere(err)
}

// AddSubIssue links the issue with the number child to its epic, the issue with the number parent.
func (c *Client) AddSubIssue(ctx context.Context, repo string, parent int, child issue.ID) error {
	return c.link(ctx, repo, parent, child)
}

// ListSubIssues returns the issues of the project that are linked to an issue. The links of GitLab that need no
// paid plan do not say what they mean, so this is the same list as that of ListBlockedBy.
func (c *Client) ListSubIssues(ctx context.Context, repo string, number int) ([]issue.Issue, error) {
	return c.linked(ctx, repo, number)
}

// AddBlockedBy links an issue to the issue with the number blocker, which must be done first. Only the text of
// the issue says which of the two waits.
func (c *Client) AddBlockedBy(ctx context.Context, repo string, number int, blocker issue.ID) error {
	return c.link(ctx, repo, number, blocker)
}

// ListBlockedBy returns the issues of the project that are linked to an issue, see ListSubIssues.
func (c *Client) ListBlockedBy(ctx context.Context, repo string, number int) ([]issue.Issue, error) {
	return c.linked(ctx, repo, number)
}

// link adds a link between two issues of a project. One that is there already is a success.
func (c *Client) link(ctx context.Context, repo string, from int, to issue.ID) error {
	what := fmt.Sprintf("link issue %d of %s to issue %d", from, repo, to)
	path, err := c.path(repo)
	if err != nil {
		return c.fail(what, 0, err.Error(), err)
	}
	r, err := c.issueRequest(what, http.MethodPost, repo, from, "/links", map[string]string{
		"target_project_id": path, // not escaped here, because it is no part of an address
		"target_issue_iid":  fmt.Sprint(to),
		"link_type":         linkType,
	})
	if err != nil {
		return err
	}
	var made map[string]any // not needed, but a page of a proxy is no success
	_, err = c.do(ctx, r, &made)
	return unlessThere(err)
}

// linked returns the linked issues that are in the same project. The number of one in another project would
// mean a wrong issue here.
func (c *Client) linked(ctx context.Context, repo string, number int) ([]issue.Issue, error) {
	r, err := c.issueRequest(fmt.Sprintf("list the links of issue %d of %s", number, repo), http.MethodGet, repo, number, "/links", nil)
	if err != nil {
		return nil, err
	}
	id, err := c.projectID(ctx, repo)
	if err != nil {
		return nil, err
	}
	var items []wireIssue
	if _, err := c.do(ctx, r, &items); err != nil {
		return nil, err
	}
	var here []issue.Issue
	for _, item := range items {
		if item.Project == id {
			here = append(here, item.issue())
		}
	}
	return here, nil
}

func unlessThere(err error) error {
	var e *Error
	if errors.As(err, &e) && e.Exists {
		return nil
	}
	return err
}

// path returns the path of a project on this server, such as group/subgroup/project.
func (c *Client) path(repo string) (string, error) {
	if !issue.IsGitLab(repo) {
		return "", errors.New("a project is written " + c.server + "/group/project")
	}
	start := len(c.server) + 1
	if len(repo) <= start || !strings.EqualFold(repo[:start], c.server+"/") || !strings.Contains(repo[start:], "/") {
		return "", fmt.Errorf("%w: its projects are written %s/group/project", ErrOtherServer, c.server)
	}
	return repo[start:], nil
}

// request makes a call about a project. below is what follows the project in the address, already escaped.
func (c *Client) request(what, method, repo, below string, body any) (request, error) {
	path, err := c.path(repo)
	if err != nil {
		return request{}, c.fail(what, 0, err.Error(), err)
	}
	// The whole path is one part of the address, however many groups it has.
	return request{what: what, method: method, path: "/projects/" + url.PathEscape(path) + below, body: body}, nil
}

func (c *Client) issueRequest(what, method, repo string, number int, below string, body any) (request, error) {
	if number <= 0 {
		return request{}, c.fail(what, 0, "the number of an issue is more than 0")
	}
	return c.request(what, method, repo, fmt.Sprintf("/issues/%d%s", number, below), body)
}
