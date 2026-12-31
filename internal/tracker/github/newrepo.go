package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

var (
	// ErrRepoExists means that the owner has a repo with that name already. Nothing was created.
	ErrRepoExists = errors.New("the owner has a repo with this name already")
	// ErrNotInitial means that a commit is not the first one of its repo.
	ErrNotInitial = errors.New("the commit is not the first one of the repo")
)

// Repo is a repo as GitHub describes it.
type Repo struct {
	ID            int64  `json:"id"`
	Name          string `json:"full_name"` // owner/name
	Description   string `json:"description"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
}

// NewRepo is a repo to create.
type NewRepo struct {
	Owner        string
	Name         string
	Description  string
	Private      bool
	License      string // the key of a licence, such as mit; empty for none
	Organisation bool   // the owner is an organisation, and not the owner of the token
}

// FindRepo returns the repo that GitHub shows for a name, and false if it shows none. For a repo that got a new
// name GitHub can answer with that one, so look at Name.
func (c *Client) FindRepo(ctx context.Context, repo string) (Repo, bool, error) {
	r := request{what: "look for the repo " + repo, method: http.MethodGet}
	var err error
	if r.path, err = repoPath(repo, ""); err != nil {
		return Repo{}, false, c.fail(r.what, 0, err.Error())
	}
	found, err := c.repo(ctx, r)
	if hasStatus(err, http.StatusNotFound) {
		return Repo{}, false, nil
	}
	return found, err == nil, err
}

// CreateRepo creates a repo with a first commit, which has a README and the licence. A name that is taken is ErrRepoExists.
func (c *Client) CreateRepo(ctx context.Context, repo NewRepo) (Repo, error) {
	name := repo.Owner + "/" + repo.Name
	r := request{what: "create the repo " + name, method: http.MethodPost, path: "/user/repos", body: struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Private     bool   `json:"private"`
		AutoInit    bool   `json:"auto_init"`
		License     string `json:"license_template,omitempty"`
	}{repo.Name, repo.Description, repo.Private, true, repo.License}}
	if _, err := repoPath(name, ""); err != nil {
		return Repo{}, c.fail(r.what, 0, err.Error())
	}
	if repo.Organisation {
		r.path = "/orgs/" + url.PathEscape(repo.Owner) + "/repos"
	}
	made, err := c.repo(ctx, r)
	var refused *Error
	if errors.As(err, &refused) && refused.Status == http.StatusUnprocessableEntity &&
		(refused.Exists || strings.Contains(strings.ToLower(refused.Message), "name already exists")) {
		return Repo{}, c.fail(r.what, refused.Status, ErrRepoExists.Error(), ErrRepoExists)
	}
	if err == nil && !strings.EqualFold(made.Name, name) {
		return Repo{}, c.fail(r.what, 0, "GitHub answered with another repo", ErrOutcomeUnknown)
	}
	return made, err
}

// repo sends a request whose answer is a repo. An answer that leaves something out is an error.
func (c *Client) repo(ctx context.Context, r request) (Repo, error) {
	var answer struct {
		Repo
		Private *bool `json:"private"`
	}
	if err := c.do(ctx, r, &answer); err != nil {
		return Repo{}, err
	}
	if _, err := repoPath(answer.Name, ""); err != nil || answer.ID == 0 || answer.DefaultBranch == "" || answer.Private == nil {
		var kinds []error
		if r.writes() {
			kinds = append(kinds, ErrOutcomeUnknown)
		}
		return Repo{}, c.fail(r.what, 0, "the answer of GitHub does not describe the repo", kinds...)
	}
	answer.Repo.Private = *answer.Private
	return answer.Repo, nil
}

// InitialTree returns the tree of the first commit of a repo. A commit that has a parent is ErrNotInitial.
func (c *Client) InitialTree(ctx context.Context, repo, sha string) (string, error) {
	r := request{what: fmt.Sprintf("read the first commit %s of %s", sha, repo), method: http.MethodGet}
	if !goodSHA.MatchString(sha) {
		return "", c.fail(r.what, 0, "this is not the SHA of a commit")
	}
	var commit struct {
		Commit
		Parents *[]struct{} `json:"parents"`
	}
	if err := c.below(ctx, r, repo, "/git/commits/"+sha, &commit); err != nil {
		return "", err
	}
	if commit.Parents == nil {
		return "", c.fail(r.what, 0, "the answer of GitHub does not name the parents")
	}
	if len(*commit.Parents) > 0 {
		return "", c.fail(r.what, 0, ErrNotInitial.Error(), ErrNotInitial)
	}
	return c.checkSHA(r, commit.Tree.SHA)
}

// AdvanceBranch moves a branch to a commit that is on top of it. If the branch has another commit by now, GitHub refuses.
func (c *Client) AdvanceBranch(ctx context.Context, repo, branch, sha string) error {
	r := request{what: fmt.Sprintf("add a commit to the branch %q of %s", branch, repo), method: http.MethodPatch,
		body: map[string]any{"sha": sha, "force": false}}
	name, err := branchPath(branch)
	if err != nil {
		return c.fail(r.what, 0, err.Error())
	}
	return c.below(ctx, r, repo, "/git/refs/heads/"+name, nil)
}
