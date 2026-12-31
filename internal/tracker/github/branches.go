package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// ErrEmptyRepo means that the repo has no commit yet.
var ErrEmptyRepo = errors.New("the repo has no commit yet")

// Commit is a commit without its text.
type Commit struct {
	SHA  string `json:"sha"`
	Tree struct {
		SHA string `json:"sha"`
	} `json:"tree"`
}

// NewFile is a text file to put into a tree.
type NewFile struct{ Path, Text string }

// Pull is a pull request.
type Pull struct {
	Number int    `json:"number"`
	State  string `json:"state"` // open or closed; a merged one is closed
	Title  string `json:"title"`
	Body   string `json:"body"`
	URL    string `json:"html_url"`
	Head   struct {
		Ref  string `json:"ref"` // name of the branch
		Repo *struct {
			Name string `json:"full_name"`
		} `json:"repo"` // nil when the repo is gone
	} `json:"head"`
}

// From reports whether the pull request comes from this branch of this repo, and not from a fork.
func (p Pull) From(repo, branch string) bool {
	return p.Head.Ref == branch && p.Head.Repo != nil && strings.EqualFold(p.Head.Repo.Name, repo)
}

// NewPull is a pull request to open. Head and Base are names of branches of the same repo.
type NewPull struct {
	Title string `json:"title"`
	Head  string `json:"head"`
	Base  string `json:"base"`
	Body  string `json:"body"`
}

// PullText is a new title and body.
type PullText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

var (
	goodSHA    = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
	goodBranch = regexp.MustCompile(`^[^\s\\~^:?*\[\x00-\x1f\x7f]+$`)
)

// DefaultBranch returns the name of the default branch.
func (c *Client) DefaultBranch(ctx context.Context, repo string) (string, error) {
	r := request{what: "read the default branch of " + repo, method: http.MethodGet}
	var answer struct {
		Branch string `json:"default_branch"`
	}
	err := c.below(ctx, r, repo, "", &answer)
	if hasStatus(err, http.StatusNotFound) {
		return "", c.fail(r.what, http.StatusNotFound, "the name is wrong, or the token may not read the repo", ErrNoRepo)
	}
	if err != nil {
		return "", err
	}
	if answer.Branch == "" {
		return "", c.fail(r.what, 0, "the answer of GitHub names no default branch")
	}
	return answer.Branch, nil
}

// BranchTip returns the newest commit of a branch, or "" if there is no such branch.
func (c *Client) BranchTip(ctx context.Context, repo, branch string) (string, error) {
	r := request{what: fmt.Sprintf("read the branch %q of %s", branch, repo), method: http.MethodGet}
	name, err := branchPath(branch)
	if err != nil {
		return "", c.fail(r.what, 0, err.Error())
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err = c.below(ctx, r, repo, "/git/ref/heads/"+name, &ref)
	switch {
	case hasStatus(err, http.StatusNotFound):
		return "", nil
	case hasStatus(err, http.StatusConflict):
		return "", c.fail(r.what, http.StatusConflict, ErrEmptyRepo.Error(), ErrEmptyRepo)
	case err != nil:
		return "", err
	}
	return c.checkSHA(r, ref.Object.SHA)
}

// GetCommit returns a commit with its tree.
func (c *Client) GetCommit(ctx context.Context, repo, sha string) (Commit, error) {
	r := request{what: fmt.Sprintf("read the commit %s of %s", sha, repo), method: http.MethodGet}
	if !goodSHA.MatchString(sha) {
		return Commit{}, c.fail(r.what, 0, "this is not the SHA of a commit")
	}
	var commit Commit
	if err := c.below(ctx, r, repo, "/git/commits/"+sha, &commit); err != nil {
		return Commit{}, err
	}
	_, err := c.checkSHA(r, commit.Tree.SHA)
	return commit, err
}

// CreateTree makes a tree that is the tree base with these files added or replaced. No branch changes.
func (c *Client) CreateTree(ctx context.Context, repo, base string, files []NewFile) (string, error) {
	type entry struct {
		Path    string `json:"path"`
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	body := struct {
		Base string  `json:"base_tree"`
		Tree []entry `json:"tree"`
	}{Base: base}
	r := request{what: "write the files for " + repo, method: http.MethodPost}
	if !goodSHA.MatchString(base) || len(files) == 0 { // without a base every other file would be gone
		return "", c.fail(r.what, 0, "a tree needs the SHA of its base and at least one file")
	}
	for _, f := range files {
		body.Tree = append(body.Tree, entry{f.Path, "100644", "blob", f.Text})
	}
	r.body = body
	return c.makeObject(ctx, r, repo, "/git/trees")
}

// CreateCommit makes a commit with one parent. No branch changes.
func (c *Client) CreateCommit(ctx context.Context, repo, message, tree, parent string) (string, error) {
	r := request{what: "make a commit in " + repo, method: http.MethodPost, body: struct {
		Message string   `json:"message"`
		Tree    string   `json:"tree"`
		Parents []string `json:"parents"`
	}{message, tree, []string{parent}}}
	if !goodSHA.MatchString(tree) || !goodSHA.MatchString(parent) {
		return "", c.fail(r.what, 0, "a commit needs the SHA of its tree and of its parent")
	}
	return c.makeObject(ctx, r, repo, "/git/commits")
}

func (c *Client) makeObject(ctx context.Context, r request, repo, path string) (string, error) {
	var made struct {
		SHA string `json:"sha"`
	}
	if err := c.below(ctx, r, repo, path, &made); err != nil {
		return "", err
	}
	return c.checkSHA(r, made.SHA)
}

// CreateBranch makes a new branch at a commit. A branch that is there already is an error.
func (c *Client) CreateBranch(ctx context.Context, repo, branch, sha string) error {
	r := request{what: fmt.Sprintf("create the branch %q in %s", branch, repo), method: http.MethodPost,
		body: map[string]string{"ref": "refs/heads/" + branch, "sha": sha}}
	if _, err := branchPath(branch); err != nil {
		return c.fail(r.what, 0, err.Error())
	}
	return c.below(ctx, r, repo, "/git/refs", nil)
}

// ReplaceBranch puts a branch at a commit, whatever was there. Look at BranchTip right before.
func (c *Client) ReplaceBranch(ctx context.Context, repo, branch, sha string) error {
	r := request{what: fmt.Sprintf("update the branch %q in %s", branch, repo), method: http.MethodPatch,
		body: map[string]any{"sha": sha, "force": true}}
	name, err := branchPath(branch)
	if err != nil {
		return c.fail(r.what, 0, err.Error())
	}
	return c.below(ctx, r, repo, "/git/refs/heads/"+name, nil)
}

// ListOpenPulls returns the open pull requests from a branch of the repo itself.
func (c *Client) ListOpenPulls(ctx context.Context, repo, branch string) ([]Pull, error) {
	owner, _, _ := strings.Cut(repo, "/")
	query := url.Values{"state": {"open"}, "head": {owner + ":" + branch}}
	pulls, err := list[Pull](ctx, c, "list the pull requests of "+repo, repo, "/pulls?"+query.Encode()+"&")
	if err != nil {
		return nil, err
	}
	var own []Pull // GitHub also returns those of a fork of the same owner
	for _, p := range pulls {
		if p.From(repo, branch) {
			own = append(own, p)
		}
	}
	return own, nil
}

// GetPull returns one pull request as it is now.
func (c *Client) GetPull(ctx context.Context, repo string, number int) (Pull, error) {
	r := request{what: fmt.Sprintf("read pull request %d of %s", number, repo), method: http.MethodGet}
	return c.pull(ctx, r, repo, number)
}

// CreatePull opens a pull request.
func (c *Client) CreatePull(ctx context.Context, repo string, pull NewPull) (Pull, error) {
	r := request{what: "open a pull request in " + repo, method: http.MethodPost, body: pull}
	var made Pull
	if err := c.below(ctx, r, repo, "/pulls", &made); err != nil {
		return Pull{}, err
	}
	if made.Number <= 0 {
		return Pull{}, c.fail(r.what, 0, "the answer of GitHub has no number", ErrOutcomeUnknown)
	}
	return made, nil
}

// EditPull changes title and body of a pull request.
func (c *Client) EditPull(ctx context.Context, repo string, number int, text PullText) (Pull, error) {
	r := request{what: fmt.Sprintf("change pull request %d of %s", number, repo), method: http.MethodPatch, body: text}
	return c.pull(ctx, r, repo, number)
}

func (c *Client) pull(ctx context.Context, r request, repo string, number int) (Pull, error) {
	if number <= 0 {
		return Pull{}, c.fail(r.what, 0, "the number of a pull request is more than 0")
	}
	var pull Pull
	if err := c.below(ctx, r, repo, fmt.Sprintf("/pulls/%d", number), &pull); err != nil {
		return Pull{}, err
	}
	if pull.Number != number {
		return Pull{}, c.fail(r.what, 0, "GitHub answered with another pull request")
	}
	return pull, nil
}

// below sends a request whose path is below the repo.
func (c *Client) below(ctx context.Context, r request, repo, path string, result any) error {
	var err error
	if r.path, err = repoPath(repo, path); err != nil {
		return c.fail(r.what, 0, err.Error())
	}
	return c.do(ctx, r, result)
}

func (c *Client) checkSHA(r request, sha string) (string, error) {
	if !goodSHA.MatchString(sha) {
		return "", c.fail(r.what, 0, "the answer of GitHub has no SHA")
	}
	return sha, nil
}

// branchPath escapes the name of a branch and keeps its slashes, as the calls below /git/ref want it.
func branchPath(branch string) (string, error) {
	parts := strings.Split(branch, "/")
	for i, part := range parts {
		if part == "" || strings.HasPrefix(part, ".") || strings.Contains(part, "..") || !goodBranch.MatchString(part) {
			return "", errors.New("this is not the name of a branch")
		}
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/"), nil
}
