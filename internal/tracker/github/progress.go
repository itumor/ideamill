package github

import (
	"context"
	"net/http"
)

// The calls of a Reader that show what became of issues. None of them writes.

// IssuesAndPulls returns all issues of the repo, open and closed, together with its pull requests.
// Those have PullRequest set.
func (r *Reader) IssuesAndPulls(ctx context.Context, repo string) ([]Issue, error) {
	what := "list the issues and pull requests of " + repo
	issues, err := list[Issue](ctx, r.client, what, repo, "/issues?state=all&")
	if hasStatus(err, http.StatusNotFound) {
		return nil, r.client.fail(what, http.StatusNotFound, "the name is wrong, or the repo is private and needs a token that may read it", ErrNoRepo)
	}
	return issues, err
}

// FindIssue reads one issue. found is false when it is no longer in the repo: it was deleted, or
// moved to another repo. id is the one that the issue had; 0 means that nobody knows it.
func (r *Reader) FindIssue(ctx context.Context, repo string, number int, id IssueID) (issue Issue, found bool, err error) {
	c := r.client
	req := request{what: "look for an issue of " + repo, method: http.MethodGet}
	below, err := issuePath(number, "")
	if err == nil {
		req.path, err = repoPath(repo, below)
	}
	if err != nil {
		return Issue{}, false, c.fail(req.what, 0, err.Error())
	}
	err = c.do(ctx, req, &issue)
	switch {
	case hasStatus(err, http.StatusNotFound), hasStatus(err, http.StatusGone):
		return Issue{}, false, nil
	case err != nil:
		return Issue{}, false, err
	case issue.ID == 0 || issue.Number == 0:
		return Issue{}, false, c.fail(req.what, 0, "the answer of GitHub has no number or no id")
	case issue.Number != number || id != 0 && issue.ID != id:
		return Issue{}, false, nil // the redirect of a moved issue leads to another one
	}
	return issue, true, nil
}

// Timeline returns all events of an issue, the oldest first.
func (r *Reader) Timeline(ctx context.Context, repo string, number int) ([]Event, error) {
	return r.client.Timeline(ctx, repo, number)
}
