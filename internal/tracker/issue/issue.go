// Package issue holds what the trackers share: issues, labels, the kinds of errors and the names of repos.
// It imports nothing of Ideamill, so that the package of each tracker and package tracker can use it.
//
// The names of the fields in JSON are those of GitHub. The package of another tracker translates.
package issue

import "time"

// ID is what links between issues need. It need not be the number that people see: on GitHub it is
// the field "id", on GitLab it is the number again.
type ID int64

// User is an account. The id stays when the login changes.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

// Issue is an issue, or a pull request where PullRequest is set.
type Issue struct {
	ID          ID           `json:"id"`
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

// New is an issue to create.
type New struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Labels []string `json:"labels,omitempty"`
}

// Change is what to change in an issue. A nil field stays as it is.
type Change struct {
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
	State *string `json:"state,omitempty"` // open or closed
}
