package tracker

import (
	"context"
	"strings"

	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// Client is what Publish needs of a tracker. A tracker without sub-issues or without "blocked by" adds a link
// of the kind that it has, and the text of a ticket says what it waits for. A link that is refused for good is
// an *issue.Error with the status 422.
type Client interface {
	Viewer(ctx context.Context) (issue.User, error)
	ListIssues(ctx context.Context, repo string) ([]issue.Issue, error)
	GetIssue(ctx context.Context, repo string, number int) (issue.Issue, error)
	CreateLabel(ctx context.Context, repo string, label issue.Label) error
	CreateIssue(ctx context.Context, repo string, issue issue.New) (issue.Issue, error)
	EditIssue(ctx context.Context, repo string, number int, change issue.Change) (issue.Issue, error)
	ListSubIssues(ctx context.Context, repo string, number int) ([]issue.Issue, error)
	AddSubIssue(ctx context.Context, repo string, parent int, child issue.ID) error
	ListBlockedBy(ctx context.Context, repo string, number int) ([]issue.Issue, error)
	AddBlockedBy(ctx context.Context, repo string, number int, blocker issue.ID) error
}

var (
	_ Client = (*github.Client)(nil)
	_ Client = (*gitlab.Client)(nil)
)

// kind is how the texts and links of one tracker differ from those of another.
type kind struct {
	name      string // for messages
	maxTitle  int    // characters that it accepts in a title
	maxBody   int    // characters that it accepts in a body
	labelEpic string
	// oneParent: an issue is below one epic at most. Otherwise it can be linked to several.
	oneParent bool
	defuse    func(string) string // breaks what is more than text, and looks the same
	escapes   *strings.Replacer   // for Markdown
}

var (
	gitHub = &kind{
		name: "GitHub", maxTitle: maxTitle, maxBody: maxBody, labelEpic: LabelEpic, oneParent: true,
		defuse: defuse, escapes: strings.NewReplacer(escaped...),
	}
	gitLab = &kind{
		name: "GitLab", maxTitle: 255, maxBody: 1 << 20, labelEpic: labelEpicGitLab,
		defuse: defuseGitLab, escapes: strings.NewReplacer(append([]string{"$", `\$`}, escaped...)...), // $ begins a formula
	}
)

// kindOf returns the kind of the tracker that has the repo. The name tells: see issue.IsGitLab.
func kindOf(repo string) *kind {
	if issue.IsGitLab(repo) {
		return gitLab
	}
	return gitHub
}

// labels returns the labels of new issues.
func (k *kind) labels() []issue.Label {
	return []issue.Label{
		{Name: k.labelEpic, Color: "5319e7", Description: "Epic of a plan made with Ideamill"},
		{Name: LabelTicket, Color: "0e8a16", Description: "Ticket of a plan made with Ideamill"},
	}
}
