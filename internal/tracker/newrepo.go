package tracker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

var (
	// ErrHasRepo means that the session has a repo, so it needs no new one.
	ErrHasRepo = errors.New("the session has a repo already")
	// ErrStarted means that another new repo of the session is not finished. GitHub was not called.
	ErrStarted = errors.New("another new repo of this session is not finished")
	// ErrNameTaken means that there is a repo with that name, and that this session did not create it. It was not changed.
	ErrNameTaken = errors.New("there is a repo with this name already")
	// ErrRepoGone means that GitHub does not show the repo any more that the session created. The session forgot it.
	ErrRepoGone = errors.New("the new repo is gone")
	// ErrPublic means that everybody can read a repo that has to be private. No file was written.
	ErrPublic = errors.New("the new repo is public, and it has to be private")
	// ErrForeignCommit means that the new repo has a commit of somebody else. It was not changed.
	ErrForeignCommit = errors.New("the new repo has a commit that is not from this session")
)

// NewRepoClient is what CreateRepo needs of GitHub. *github.Client has it.
type NewRepoClient interface {
	Viewer(ctx context.Context) (github.User, error)
	FindRepo(ctx context.Context, repo string) (github.Repo, bool, error)
	CreateRepo(ctx context.Context, repo github.NewRepo) (github.Repo, error)
	BranchTip(ctx context.Context, repo, branch string) (string, error)
	GetCommit(ctx context.Context, repo, sha string) (github.Commit, error)
	InitialTree(ctx context.Context, repo, sha string) (string, error)
	CreateTree(ctx context.Context, repo, base string, files []github.NewFile) (string, error)
	CreateCommit(ctx context.Context, repo, message, tree, parent string) (string, error)
	AdvanceBranch(ctx context.Context, repo, branch, sha string) error
}

var _ NewRepoClient = (*github.Client)(nil)

// NewRepoRequest is what a person confirmed: a repo for exactly this plan.
type NewRepoRequest struct {
	Hash    string // of the plan
	Repo    string // owner/name
	Private bool
	License string           // the key of a licence on GitHub, empty for none
	Files   []github.NewFile // the OpenSpec files, all below SpecificationFolder
}

// NewRepoResult is the finished repo.
type NewRepoResult struct {
	Repo    string `json:"repo"` // as GitHub writes it
	Private bool   `json:"private"`
	Commit  string `json:"commit"` // the one with the files
}

// CheckNewRepo refuses everything but the approved plan of a session without a repo. It needs no call to GitHub.
func CheckNewRepo(sess *session.Session, r NewRepoRequest) error {
	if sess.Plan == nil {
		return fmt.Errorf("%w: there is no plan", ErrNotApproved)
	}
	hash := plan.Hash(*sess.Plan)
	if hash != r.Hash {
		return ErrNotShown
	}
	if err := approved(sess, hash); err != nil {
		return err
	}
	if sess.Repo != "" {
		return ErrHasRepo
	}
	if len(sess.Issues) > 0 {
		return ErrOtherRepo
	}
	if name, n, ok := sess.NewRepo(); ok && (name != r.Repo || n.Private != r.Private || n.License != r.License) {
		return fmt.Errorf("%w: %s", ErrStarted, name)
	}
	return nil
}

// CreateRepo creates a repo, adds one commit with the brief, the plan and the OpenSpec files, and makes it the repo of
// the session, which then knows the names of these files and that nothing else is there. Each step is stored, so after an
// error it can be called again: it goes on with the same repo.
func CreateRepo(ctx context.Context, client NewRepoClient, s Session, r NewRepoRequest) (NewRepoResult, error) {
	c := &repoCreator{client: client, handle: s, name: r.Repo}
	result, err := c.create(ctx, r)
	if err != nil {
		return result, fmt.Errorf("create the repo %s for session %s: %w", r.Repo, s.ID, err)
	}
	return result, nil
}

type repoCreator struct {
	client NewRepoClient
	handle Session
	name   string           // that the person confirmed
	stored *session.NewRepo // of the session, kept up to date; nil before the first call
}

func (c *repoCreator) create(ctx context.Context, r NewRepoRequest) (NewRepoResult, error) {
	if _, busy := running.LoadOrStore(c.handle, true); busy {
		return NewRepoResult{}, ErrBusy
	}
	defer running.Delete(c.handle)

	sess, err := c.handle.Store.Get(c.handle.ID)
	if err != nil {
		return NewRepoResult{}, err
	}
	if err := CheckNewRepo(sess, r); err != nil {
		return NewRepoResult{}, err
	}
	if err := checkFiles(sess.ID, r.Files); err != nil {
		return NewRepoResult{}, err
	}
	if _, stored, ok := sess.NewRepo(); ok {
		c.stored = &stored
	}

	repo, err := c.repo(ctx, sess, r)
	if err != nil {
		return NewRepoResult{}, err
	}
	result := NewRepoResult{Repo: repo.Name, Private: repo.Private}
	if r.Private && !repo.Private { // the texts must not go there
		return result, ErrPublic
	}
	files := append([]github.NewFile{
		{Path: "README.md", Text: readme(sess)}, {Path: "docs/roadmap.md", Text: roadmap(*sess.Plan)},
	}, r.Files...)
	if result.Commit, err = c.commit(ctx, repo, files); err != nil {
		return result, err
	}
	_, err = c.handle.Store.Update(c.handle.ID, func(v *session.Session) error {
		if v.Repo != "" && !strings.EqualFold(v.Repo, repo.Name) { // a person picked one meanwhile
			return ErrHasRepo
		}
		v.Repo, v.NewRepos = repo.Name, nil
		noteCreated(v, result.Commit, r.License, files)
		return nil
	})
	return result, err
}

// noteCreated stores what stands in the new repo of the session: the names of the files and no text of them.
func noteCreated(v *session.Session, commit, license string, files []github.NewFile) {
	paths, readme := []string{}, ""
	for _, f := range files {
		paths = append(paths, f.Path)
		if f.Path == "README.md" {
			readme = f.Text
		}
	}
	if license != "" {
		paths = append(paths, "LICENSE") // GitHub wrote it into the first commit
	}
	if v.Repos == nil { // a file of an older version
		v.Repos = map[string]session.RepoContent{}
	}
	v.Repos[v.Repo] = session.RepoContent{
		Read: time.Now().UTC().Round(0), Languages: []string{}, Files: []session.RepoFile{}, Names: paths,
		Issues: []session.RepoIssue{}, Facts: []session.Fact{},
	}
	if v.CreatedRepos == nil {
		v.CreatedRepos = map[string]session.CreatedRepo{}
	}
	v.CreatedRepos[v.Repo] = session.NewCreatedRepo(commit, slices.Clone(paths), readme)
}

// repo returns the repo of the session: the one that it created before, or a new one.
func (c *repoCreator) repo(ctx context.Context, sess *session.Session, r NewRepoRequest) (github.Repo, error) {
	found, there, err := c.client.FindRepo(ctx, r.Repo)
	if err != nil {
		return github.Repo{}, err
	}
	switch {
	case c.stored != nil && c.stored.ID != 0:
		if !there || found.ID != c.stored.ID {
			return github.Repo{}, c.forget(ErrRepoGone)
		}
		return found, nil // also with a new name that a person gave it
	case c.stored != nil && there:
		return c.adopt(found, sess.ID)
	case there:
		return github.Repo{}, ErrNameTaken
	}

	earlier := c.stored // a call before this one that got no answer, or nil
	viewer, err := c.client.Viewer(ctx)
	if err != nil {
		return github.Repo{}, err
	}
	// Stored before the call, because its answer can be lost.
	if err := c.store(&session.NewRepo{Private: r.Private, License: r.License}); err != nil {
		return github.Repo{}, err
	}
	owner, name, _ := strings.Cut(r.Repo, "/")
	made, err := c.client.CreateRepo(ctx, github.NewRepo{
		Owner: owner, Name: name, Description: "Made with Ideamill" + repoMark(sess.ID),
		Private: r.Private, License: r.License, Organisation: !strings.EqualFold(owner, viewer.Login),
	})
	switch {
	case errors.Is(err, github.ErrOutcomeUnknown):
		return github.Repo{}, err // the next call looks for it
	case errors.Is(err, github.ErrRepoExists):
		// An earlier call can have created it, and GitHub did not show it at once.
		found, there, err := c.client.FindRepo(ctx, r.Repo)
		if err != nil {
			return github.Repo{}, err
		}
		if !there {
			return github.Repo{}, c.forget(ErrNameTaken)
		}
		return c.adopt(found, sess.ID)
	case err != nil && earlier != nil && (ctx.Err() != nil || errors.Is(err, github.ErrLimit)):
		return github.Repo{}, err // GitHub did not decide about this call, and the earlier one stays open
	case err != nil:
		return github.Repo{}, c.forget(err) // nothing was created
	}
	return made, c.know(made)
}

// repoMark ends the description of a repo that a session creates. After a lost answer it proves whose repo it is.
func repoMark(sessionID string) string { return " (session " + sessionID + ")" }

// adopt takes a repo that was created without an answer. A repo without the mark belongs to somebody else.
func (c *repoCreator) adopt(found github.Repo, sessionID string) (github.Repo, error) {
	if !strings.EqualFold(found.Name, c.name) || !strings.HasSuffix(found.Description, repoMark(sessionID)) {
		return github.Repo{}, c.forget(ErrNameTaken)
	}
	return found, c.know(found)
}

func (c *repoCreator) know(repo github.Repo) error {
	next := *c.stored
	next.ID = repo.ID
	return c.store(&next)
}

// forget takes the new repo out of the session, so that a person can choose another name, and returns why.
func (c *repoCreator) forget(why error) error {
	return errors.Join(why, c.store(nil))
}

func (c *repoCreator) store(next *session.NewRepo) error {
	_, err := c.handle.Store.Update(c.handle.ID, func(v *session.Session) error {
		v.NewRepos = map[string]session.NewRepo{}
		if next != nil {
			v.NewRepos[c.name] = *next
		}
		return nil
	})
	if err == nil {
		c.stored = next
	}
	return err
}

// commit puts the files on the default branch, as one commit on top of the first one, which GitHub made. If the branch
// has exactly these files, it adds nothing.
func (c *repoCreator) commit(ctx context.Context, repo github.Repo, files []github.NewFile) (string, error) {
	tip, err := c.client.BranchTip(ctx, repo.Name, repo.DefaultBranch)
	if err != nil {
		return "", err
	}
	if tip == "" {
		return "", fmt.Errorf("%w: there is no branch %s", github.ErrEmptyRepo, repo.DefaultBranch)
	}
	next := *c.stored
	var top, base string // the trees of the tip and of the first commit
	if tip == next.Commit || tip == next.Sending {
		commit, err := c.client.GetCommit(ctx, repo.Name, tip)
		if err != nil {
			return "", err
		}
		first, err := c.client.GetCommit(ctx, repo.Name, next.Base)
		if err != nil {
			return "", err
		}
		top, base, next.Commit = commit.Tree.SHA, first.Tree.SHA, tip
	} else {
		top, err = c.client.InitialTree(ctx, repo.Name, tip)
		if errors.Is(err, github.ErrNotInitial) {
			err = fmt.Errorf("%w: %s is at %s", ErrForeignCommit, repo.DefaultBranch, tip)
			if next.Commit != "" { // it is not the newest any more, so the session must not take the repo for new
				next.Commit = ""
				err = errors.Join(err, c.store(&next))
			}
			return "", err
		}
		if err != nil {
			return "", err
		}
		base, next.Base, next.Commit = top, tip, ""
	}
	tree, err := c.client.CreateTree(ctx, repo.Name, base, files)
	if err != nil {
		return "", err
	}
	if tree == top {
		return tip, nil // an answer was lost, and the files are there
	}
	made, err := c.client.CreateCommit(ctx, repo.Name, "Add the brief, the roadmap and the OpenSpec files", tree, tip)
	if err != nil {
		return "", err
	}
	next.Sending = made
	if err := c.store(&next); err != nil {
		return "", err
	}
	return made, c.client.AdvanceBranch(ctx, repo.Name, repo.DefaultBranch, made)
}

// fileLine makes one line of Markdown that shows the text of a model as it is. Files notify nobody, so nothing in it
// has to be broken as in an issue.
func fileLine(s string) string {
	return startsBlock.ReplaceAllString(gitHub.escapes.Replace(oneLine(s)), `$1\$2`)
}

func fileLines(items []string) []string {
	var out []string
	for _, item := range items {
		if item = fileLine(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// joined puts two lines together and leaves out what is empty.
func joined(first, between, second string) string {
	if first == "" || second == "" {
		return first + second
	}
	return first + between + second
}

// readme is the README of a new repo, made from the brief.
func readme(sess *session.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", fileLine(sess.Title))
	section := func(heading, text string) {
		if text = fileLine(text); text != "" {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", heading, text)
		}
	}
	brief := sess.Brief
	section("Problem", brief.Problem)
	section("Users", brief.Users)
	section("Outcome", brief.Outcome)
	list(&b, "In scope", "- ", fileLines(brief.InScope))
	list(&b, "Out of scope", "- ", fileLines(brief.OutOfScope))
	list(&b, "Constraints", "- ", fileLines(brief.Constraints))
	var decisions, terms []string
	for _, d := range brief.Decisions {
		if what := fileLine(d.What); what != "" {
			decisions = append(decisions, joined(what, " Why: ", fileLine(d.Why)))
		}
	}
	for _, t := range brief.Terms {
		if term := joined(fileLine(t.Name), ": ", fileLine(t.Meaning)); term != "" {
			terms = append(terms, term)
		}
	}
	list(&b, "Decisions", "- ", decisions)
	list(&b, "Assumptions", "- ", fileLines(brief.Assumptions))
	list(&b, "Risks", "- ", fileLines(brief.Risks))
	list(&b, "Terms", "- ", terms)
	list(&b, "More", "- ", []string{
		"[Roadmap](docs/roadmap.md)",
		"[Specification](" + SpecificationFolder(sess.ID) + "proposal.md)",
	})
	return strings.TrimSpace(b.String()) + "\n"
}

// roadmap is docs/roadmap.md of a new repo: the milestones, epics and tickets of the plan, in their order.
func roadmap(p plan.Plan) string {
	var b strings.Builder
	b.WriteString("# Roadmap\n\n")
	paragraph := func(text string) {
		if text = fileLine(text); text != "" {
			b.WriteString(text + "\n\n")
		}
	}
	titles := map[string]string{}
	for _, t := range p.Tickets {
		titles[t.Key] = fileLine(t.Title)
	}
	paragraph(p.Summary)
	for _, m := range p.Milestones {
		fmt.Fprintf(&b, "## %s\n\n", fileLine(m.Title))
		paragraph(m.Goal)
		for _, e := range p.Epics {
			if e.Milestone != m.Key {
				continue
			}
			fmt.Fprintf(&b, "### %s\n\n", fileLine(e.Title))
			paragraph(e.Goal)
			tickets := false
			for _, t := range p.Tickets {
				if t.Epic != e.Key {
					continue
				}
				tickets = true
				b.WriteString("- " + joined(titles[t.Key], ": ", fileLine(t.Goal)))
				var after []string
				for _, key := range unique(t.After) {
					after = append(after, titles[key])
				}
				if len(after) > 0 {
					b.WriteString(" (after: " + strings.Join(after, "; ") + ")")
				}
				b.WriteString("\n")
			}
			if tickets {
				b.WriteString("\n")
			}
		}
	}
	return strings.TrimSpace(b.String()) + "\n"
}
