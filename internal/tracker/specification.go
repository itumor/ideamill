package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

var (
	// ErrBadFile means that a file lies outside the folder of the session. GitHub was not called.
	ErrBadFile = errors.New("the file is not in the folder of this session")
	// ErrDefaultBranch means that the default branch has the name of the branch of the session. Nothing was written.
	ErrDefaultBranch = errors.New("the default branch has the name of the branch for the specification")
	// ErrForeignBranch means that the branch has a commit that Ideamill did not store. Nothing on it was changed.
	ErrForeignBranch = errors.New("the branch has a commit that is not from this session")
	// ErrNothingNew means that the default branch has exactly these files already. No branch was changed.
	ErrNothingNew = errors.New("the default branch has these files already")
)

// SpecificationClient is what Specify needs of GitHub. *github.Client has it.
type SpecificationClient interface {
	DefaultBranch(ctx context.Context, repo string) (string, error)
	BranchTip(ctx context.Context, repo, branch string) (string, error) // "" without such a branch
	GetCommit(ctx context.Context, repo, sha string) (github.Commit, error)
	CreateTree(ctx context.Context, repo, base string, files []github.NewFile) (string, error)
	CreateCommit(ctx context.Context, repo, message, tree, parent string) (string, error)
	CreateBranch(ctx context.Context, repo, branch, sha string) error
	ReplaceBranch(ctx context.Context, repo, branch, sha string) error
	ListOpenPulls(ctx context.Context, repo, branch string) ([]github.Pull, error)
	GetPull(ctx context.Context, repo string, number int) (github.Pull, error)
	CreatePull(ctx context.Context, repo string, pull github.NewPull) (github.Pull, error)
	EditPull(ctx context.Context, repo string, number int, text github.PullText) (github.Pull, error)
}

var _ SpecificationClient = (*github.Client)(nil)

// SpecificationRequest is what a person asked for: the files of exactly this plan in this repo.
type SpecificationRequest struct {
	Hash  string // of the plan
	Repo  string
	Files []github.NewFile // all below SpecificationFolder
}

// SpecificationResult is the pull request that a person can merge now.
type SpecificationResult struct {
	Number  int    `json:"number"`
	Branch  string `json:"branch"`
	Commit  string `json:"commit"`
	Created bool   `json:"created"` // false if an open one was updated
	Edited  bool   `json:"edited"`  // title and body were left alone, because a person changed them
}

// SpecificationBranch is the only branch that Specify writes to.
func SpecificationBranch(sessionID string) string { return "ideamill/" + sessionID }

// SpecificationFolder is the only folder in which Specify changes files.
func SpecificationFolder(sessionID string) string {
	return "openspec/changes/ideamill-" + sessionID + "/"
}

// CheckSpecification refuses everything but the approved plan that is published in this repo. It needs no call to GitHub.
func CheckSpecification(sess *session.Session, hash, repo string) error {
	return CheckRelease(sess, ReleaseRequest{Hash: hash, Repo: repo}) // the same rules, without tickets
}

// Specify puts the files on the branch of the session, as one commit on top of the default branch, and opens a pull
// request or updates the open one. It merges nothing. After an error it can be called again.
func Specify(ctx context.Context, client SpecificationClient, s Session, r SpecificationRequest) (SpecificationResult, error) {
	sp := &specifier{client: client, handle: s, repo: r.Repo, branch: SpecificationBranch(s.ID)}
	result, err := sp.specify(ctx, r)
	if err != nil {
		return result, fmt.Errorf("bring the specification of session %s into the repo: %w", s.ID, err)
	}
	return result, nil
}

type specifier struct {
	client SpecificationClient
	handle Session
	repo   string
	branch string
	key    string                // of stored in session.Specifications
	stored session.Specification // kept up to date
}

func (p *specifier) specify(ctx context.Context, r SpecificationRequest) (SpecificationResult, error) {
	result := SpecificationResult{Branch: p.branch}
	if _, busy := running.LoadOrStore(p.handle, true); busy {
		return result, ErrBusy
	}
	defer running.Delete(p.handle)

	sess, err := p.handle.Store.Get(p.handle.ID)
	if err != nil {
		return result, err
	}
	if err := CheckSpecification(sess, r.Hash, r.Repo); err != nil {
		return result, err
	}
	if err := checkFiles(sess.ID, r.Files); err != nil {
		return result, err
	}
	p.key = p.repo
	for repo, stored := range sess.Specifications {
		if strings.EqualFold(repo, p.repo) { // GitHub takes both as the same repo
			p.key, p.stored = repo, stored
		}
	}

	// Everything that can refuse the call is read before the first write.
	base, err := p.client.DefaultBranch(ctx, p.repo)
	if err != nil {
		return result, err
	}
	if base == p.branch {
		return result, fmt.Errorf("%w: %s", ErrDefaultBranch, base)
	}
	if _, err := p.tip(ctx); err != nil {
		return result, err
	}
	parent, err := p.client.BranchTip(ctx, p.repo, base)
	if err != nil {
		return result, err
	}
	if parent == "" {
		return result, fmt.Errorf("%w: there is no branch %s", github.ErrEmptyRepo, base)
	}
	top, err := p.client.GetCommit(ctx, p.repo, parent)
	if err != nil {
		return result, err
	}
	pull, err := p.open(ctx)
	if err != nil {
		return result, err
	}

	subject := title("Specification: " + sess.Title)
	tree, err := p.client.CreateTree(ctx, p.repo, top.Tree.SHA, r.Files)
	if err != nil {
		return result, err
	}
	if tree == top.Tree.SHA {
		return result, ErrNothingNew
	}
	if result.Commit, err = p.client.CreateCommit(ctx, p.repo, subject, tree, parent); err != nil {
		return result, err
	}
	if err := p.put(ctx, result.Commit); err != nil {
		return result, err
	}

	text := github.PullText{Title: subject, Body: specificationBody(subject, sess)}
	switch {
	case pull == nil:
		made, err := p.client.CreatePull(ctx, p.repo, github.NewPull{Title: text.Title, Head: p.branch, Base: base, Body: text.Body})
		if err != nil {
			return result, err
		}
		pull, result.Created = &made, true
	case !unedited(sess.ID, *pull):
		result.Edited = true
	case textHash(pull.Title, pull.Body) != textHash(text.Title, text.Body):
		if _, err := p.client.EditPull(ctx, p.repo, pull.Number, text); err != nil {
			return result, err
		}
	}
	result.Number = pull.Number
	p.stored.Number = pull.Number
	return result, p.store()
}

// checkFiles refuses every path that is not a file below the folder of the session.
func checkFiles(sessionID string, files []github.NewFile) error {
	if len(files) == 0 {
		return errors.New("there are no files for the specification")
	}
	folder, used := SpecificationFolder(sessionID), map[string]bool{}
	for _, f := range files {
		// ValidPath refuses "..", empty parts and a slash at either end.
		if !strings.HasPrefix(f.Path, folder) || !fs.ValidPath(f.Path) || strings.ContainsAny(f.Path, "\\\x00\r\n") {
			return fmt.Errorf("%w: %q", ErrBadFile, f.Path)
		}
		if used[f.Path] {
			return fmt.Errorf("the file %q is there twice", f.Path)
		}
		used[f.Path] = true
	}
	return nil
}

// tip returns the commit of the branch, or "" without the branch. It refuses one that Ideamill did not store.
func (p *specifier) tip(ctx context.Context) (string, error) {
	tip, err := p.client.BranchTip(ctx, p.repo, p.branch)
	if err != nil {
		return "", err
	}
	if tip != "" && tip != p.stored.Commit && tip != p.stored.Sending {
		return "", fmt.Errorf("%w: %s is at %s", ErrForeignBranch, p.branch, tip)
	}
	return tip, nil
}

// open returns the open pull request of the branch, or nil. The stored number counts first.
func (p *specifier) open(ctx context.Context) (*github.Pull, error) {
	if p.stored.Number != 0 {
		pull, err := p.client.GetPull(ctx, p.repo, p.stored.Number)
		var refused *github.Error
		gone := errors.As(err, &refused) && refused.Status == http.StatusNotFound
		if err != nil && !gone {
			return nil, err
		}
		if err == nil && pull.State == "open" && pull.From(p.repo, p.branch) {
			return &pull, nil
		}
	}
	// The number can be lost with an answer of GitHub.
	pulls, err := p.client.ListOpenPulls(ctx, p.repo, p.branch)
	if err != nil || len(pulls) == 0 {
		return nil, err
	}
	return &pulls[0], nil
}

// put brings the branch to the commit. Another commit of a person is found right before the write.
func (p *specifier) put(ctx context.Context, commit string) error {
	tip, err := p.tip(ctx)
	if err != nil {
		return err
	}
	p.stored.Commit, p.stored.Sending = tip, commit
	if err := p.store(); err != nil {
		return err
	}
	if tip == "" {
		err = p.client.CreateBranch(ctx, p.repo, p.branch, commit)
	} else {
		err = p.client.ReplaceBranch(ctx, p.repo, p.branch, commit)
	}
	if err != nil {
		return err
	}
	p.stored.Commit, p.stored.Sending = commit, ""
	return p.store()
}

func (p *specifier) store() error {
	_, err := p.handle.Store.Update(p.handle.ID, func(sess *session.Session) error {
		sess.Specifications[p.key] = p.stored // never nil after reading
		return nil
	})
	return err
}

// specificationBody is the text of the pull request. It links the epics with words that close nothing. Its hidden last
// line has a hash of the rest, so that a text that a person changed is recognized.
func specificationBody(title string, sess *session.Session) string {
	var b strings.Builder
	b.WriteString("The OpenSpec files of a plan that was made with Ideamill, below `" + SpecificationFolder(sess.ID) + "`.\n\n")
	var epics []string
	for _, e := range sess.Plan.Epics {
		line := markdown(e.Title)
		if n := sess.Issues[e.Key].Number; n > 0 {
			line = strings.TrimSpace(fmt.Sprintf("#%d %s", n, line))
		}
		epics = append(epics, line)
	}
	list(&b, "Epics", "- ", epics)
	text := b.String()
	return text + specificationMarker(sess.ID, title, text)
}

func specificationMarker(sessionID, title, text string) string {
	sum := sha256.Sum256([]byte(title + "\x00" + strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))))
	return markerPrefix(sessionID) + "specification:" + hex.EncodeToString(sum[:]) + " -->"
}

// unedited reports whether title and body are still a text that Ideamill wrote.
func unedited(sessionID string, pull github.Pull) bool {
	body := strings.TrimSpace(pull.Body)
	at := strings.LastIndex(body, markerPrefix(sessionID))
	return at >= 0 && body[at:] == specificationMarker(sessionID, pull.Title, body[:at])
}
