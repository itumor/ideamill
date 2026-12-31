package tracker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

type specCommit struct {
	parent, tree, message string
}

// specHub is a GitHub in memory with branches, commits, trees and pull requests.
type specHub struct {
	t        *testing.T
	base     string            // name of the default branch
	branches map[string]string // name -> commit
	commits  map[string]specCommit
	trees    map[string]map[string]string // tree -> path -> text
	pulls    []*github.Pull

	made    int // objects
	calls   int
	writes  int
	breakAt int // number of the call that fails, 0 for none
	lost    bool
	before  func(call string)
}

func newSpecHub(t *testing.T) *specHub {
	h := &specHub{t: t, base: "main", branches: map[string]string{}, commits: map[string]specCommit{}, trees: map[string]map[string]string{}}
	h.branches["main"] = h.commit("", map[string]string{"README.md": "readme", "openspec/changes/other/tasks.md": "other"})
	return h
}

func (h *specHub) sha() string { h.made++; return fmt.Sprintf("%040x", h.made) }

func (h *specHub) commit(parent string, files map[string]string) string {
	tree, commit := h.sha(), h.sha()
	h.trees[tree] = files
	h.commits[commit] = specCommit{parent: parent, tree: tree}
	return commit
}

func (h *specHub) files(branch string) map[string]string {
	return h.trees[h.commits[h.branches[branch]].tree]
}

func (h *specHub) call(repo, name string, write bool, effect func() error) error {
	if repo != testRepo {
		h.t.Errorf("%s goes to the repo %q", name, repo)
	}
	h.calls++
	if h.calls == h.breakAt && !h.lost {
		return errBreak
	}
	if h.before != nil {
		h.before(name)
	}
	if write {
		h.writes++
	}
	if err := effect(); err != nil {
		return err
	}
	if h.calls == h.breakAt {
		return errBreak
	}
	return nil
}

func (h *specHub) DefaultBranch(_ context.Context, repo string) (string, error) {
	return h.base, h.call(repo, "default", false, func() error { return nil })
}

func (h *specHub) BranchTip(_ context.Context, repo, branch string) (sha string, err error) {
	err = h.call(repo, "tip "+branch, false, func() error { sha = h.branches[branch]; return nil })
	return sha, err
}

func (h *specHub) GetCommit(_ context.Context, repo, sha string) (c github.Commit, err error) {
	err = h.call(repo, "commit", false, func() error { c.SHA, c.Tree.SHA = sha, h.commits[sha].tree; return nil })
	return c, err
}

func (h *specHub) CreateTree(_ context.Context, repo, base string, files []github.NewFile) (sha string, err error) {
	err = h.call(repo, "tree", true, func() error {
		old, ok := h.trees[base]
		if !ok {
			h.t.Errorf("the base %q is no tree", base)
		}
		tree := maps.Clone(old)
		for _, f := range files {
			tree[f.Path] = f.Text
		}
		for name, other := range h.trees {
			if maps.Equal(other, tree) { // equal trees have the same name in git
				sha = name
				return nil
			}
		}
		sha = h.sha()
		h.trees[sha] = tree
		return nil
	})
	return sha, err
}

func (h *specHub) CreateCommit(_ context.Context, repo, message, tree, parent string) (sha string, err error) {
	err = h.call(repo, "make commit", true, func() error {
		sha = h.sha()
		h.commits[sha] = specCommit{parent, tree, message}
		return nil
	})
	return sha, err
}

func (h *specHub) CreateBranch(_ context.Context, repo, branch, sha string) error {
	return h.call(repo, "create "+branch, true, func() error {
		if h.branches[branch] != "" {
			return refused("Reference already exists")
		}
		h.put(branch, sha)
		return nil
	})
}

func (h *specHub) ReplaceBranch(_ context.Context, repo, branch, sha string) error {
	return h.call(repo, "replace "+branch, true, func() error {
		if h.branches[branch] == "" {
			return refused("Reference does not exist")
		}
		h.put(branch, sha)
		return nil
	})
}

func (h *specHub) put(branch, sha string) {
	if branch == h.base {
		h.t.Errorf("the default branch %s was written", branch)
	}
	h.branches[branch] = sha
}

func (h *specHub) ListOpenPulls(_ context.Context, repo, branch string) (out []github.Pull, err error) {
	err = h.call(repo, "list pulls", false, func() error {
		for _, p := range h.pulls {
			if p.State == "open" && p.From(repo, branch) {
				out = append(out, *p)
			}
		}
		return nil
	})
	return out, err
}

func (h *specHub) GetPull(_ context.Context, repo string, number int) (out github.Pull, err error) {
	err = h.call(repo, "get pull", false, func() error {
		if number > len(h.pulls) {
			return &github.Error{Status: 404}
		}
		out = *h.pulls[number-1]
		return nil
	})
	return out, err
}

func (h *specHub) CreatePull(_ context.Context, repo string, in github.NewPull) (out github.Pull, err error) {
	err = h.call(repo, "create pull", true, func() error {
		if in.Base != h.base || h.branches[in.Head] == "" {
			h.t.Errorf("a pull request from %q to %q", in.Head, in.Base)
		}
		p := &github.Pull{Number: len(h.pulls) + 1, State: "open", Title: in.Title, Body: in.Body}
		p.Head.Ref = in.Head
		p.Head.Repo = &struct {
			Name string `json:"full_name"`
		}{repo}
		h.pulls = append(h.pulls, p)
		out = *p
		return nil
	})
	if err != nil {
		return github.Pull{}, err
	}
	return out, nil
}

func (h *specHub) EditPull(_ context.Context, repo string, number int, text github.PullText) (out github.Pull, err error) {
	err = h.call(repo, "edit pull", true, func() error {
		p := h.pulls[number-1]
		p.Title, p.Body = text.Title, text.Body
		out = *p
		return nil
	})
	return out, err
}

// specSession returns a session whose plan is published: the epics e1 and e2 are the issues 1 and 2.
func specSession(t *testing.T) Session {
	t.Helper()
	s, _ := newSession(t)
	publish(t, newHub(t), s)
	return s
}

func specRequest(s Session, text string) SpecificationRequest {
	folder := SpecificationFolder(s.ID)
	return SpecificationRequest{Hash: plan.Hash(testPlan()), Repo: testRepo, Files: []github.NewFile{
		{Path: folder + "proposal.md", Text: text}, {Path: folder + "specs/e1/spec.md", Text: "spec " + text},
	}}
}

func specify(t *testing.T, h *specHub, s Session, text string) SpecificationResult {
	t.Helper()
	result, err := Specify(t.Context(), h, s, specRequest(s, text))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// checkSpecification wants one commit on top of the default branch that holds the text, and says how many requests there are.
func checkSpecification(t *testing.T, h *specHub, s Session, text string, pulls int) {
	t.Helper()
	branch := SpecificationBranch(s.ID)
	tip := h.branches[branch]
	if h.commits[tip].parent != h.branches[h.base] {
		t.Error("the branch is not one commit on top of the default branch")
	}
	if got := h.files(branch)[SpecificationFolder(s.ID)+"proposal.md"]; got != text {
		t.Errorf("the branch has %q, want %q", got, text)
	}
	if len(h.pulls) != pulls {
		t.Fatalf("%d pull requests, want %d", len(h.pulls), pulls)
	}
	stored := get(t, s).Specifications[testRepo]
	if stored.Number != pulls || stored.Commit != tip || stored.Sending != "" {
		t.Errorf("stored %+v, the branch is at %s", stored, tip)
	}
}

func TestSpecificationSecondClickUpdatesSameRequest(t *testing.T) {
	h, s := newSpecHub(t), specSession(t)
	if r := specify(t, h, s, "one"); !r.Created || r.Number != 1 {
		t.Errorf("first click: %+v", r)
	}
	checkSpecification(t, h, s, "one", 1)

	// The default branch moved, and the session has a new name.
	h.branches["main"] = h.commit(h.branches["main"], map[string]string{"README.md": "newer"})
	update(t, s, func(x *session.Session) { x.Title = "Better ideas" })
	if r := specify(t, h, s, "two"); r.Created || r.Number != 1 || r.Edited {
		t.Errorf("second click: %+v", r)
	}
	checkSpecification(t, h, s, "two", 1)
	if h.files(SpecificationBranch(s.ID))["README.md"] != "newer" || !strings.Contains(h.pulls[0].Title, "Better ideas") {
		t.Errorf("not on the newest default branch, or the old title %q", h.pulls[0].Title)
	}

	// The text of a person stays, and the files are still updated.
	h.pulls[0].Body = "Please look at this.\r\n\r\n" + h.pulls[0].Body
	mine := h.pulls[0].Body
	if r := specify(t, h, s, "three"); !r.Edited || h.pulls[0].Body != mine {
		t.Errorf("a changed text: %+v, body %q", r, h.pulls[0].Body)
	}
	checkSpecification(t, h, s, "three", 1)

	// Only a merged or closed request gets a successor.
	h.pulls[0].State = "closed"
	if r := specify(t, h, s, "four"); !r.Created || r.Number != 2 {
		t.Errorf("after closing: %+v", r)
	}
	checkSpecification(t, h, s, "four", 2)
}

func TestSpecificationAfterBreak(t *testing.T) {
	for _, clicks := range []int{0, 1} { // finished clicks before the break
		for _, lost := range []bool{false, true} {
			for n := 1; ; n++ {
				h, s := newSpecHub(t), specSession(t)
				for range clicks {
					specify(t, h, s, "old")
				}
				h.calls, h.breakAt, h.lost = 0, n, lost
				_, err := Specify(t.Context(), h, s, specRequest(s, "new"))
				if err == nil {
					break // there is no call n
				}
				if !errors.Is(err, errBreak) {
					t.Fatalf("clicks=%d, lost=%v, call %d: %v", clicks, lost, n, err)
				}
				h.breakAt = 0
				specify(t, h, s, "newer")
				checkSpecification(t, h, s, "newer", 1)
			}
		}
	}
}

func TestSpecificationStaysInItsBranchAndFolder(t *testing.T) {
	h, s := newSpecHub(t), specSession(t)
	branch, folder := SpecificationBranch(s.ID), SpecificationFolder(s.ID)
	main := h.branches["main"]

	for _, path := range []string{
		"README.md", ".github/workflows/x.yml", "openspec/changes/other/tasks.md", "openspec/changes/ideamill-" + s.ID,
		folder, folder + "../x.md", folder + "a/../../x.md", folder + "/x.md", folder + `..\x.md`, "/" + folder + "x.md",
	} {
		r := specRequest(s, "text")
		r.Files = append(r.Files, github.NewFile{Path: path, Text: "bad"})
		if _, err := Specify(t.Context(), h, s, r); !errors.Is(err, ErrBadFile) {
			t.Errorf("%q: got %v", path, err)
		}
	}
	if h.calls != 0 {
		t.Errorf("%d calls for a bad file", h.calls)
	}

	specify(t, h, s, "one")
	specify(t, h, s, "two")
	if h.branches["main"] != main || len(h.branches) != 2 {
		t.Errorf("branches %v", h.branches)
	}
	before, after := h.files("main"), h.files(branch)
	for path, text := range after {
		if before[path] != text && !strings.HasPrefix(path, folder) {
			t.Errorf("%s was changed", path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			t.Errorf("%s is gone", path)
		}
	}

	// A default branch with the name of the own branch.
	h.base, h.writes = branch, 0
	if _, err := Specify(t.Context(), h, s, specRequest(s, "three")); !errors.Is(err, ErrDefaultBranch) || h.writes != 0 {
		t.Errorf("default branch: got %v after %d writes", err, h.writes)
	}
}

func TestSpecificationKeepsForeignCommit(t *testing.T) {
	h, s := newSpecHub(t), specSession(t)
	branch := SpecificationBranch(s.ID)
	foreign := h.commit(h.branches["main"], map[string]string{"mine.md": "mine"})
	h.branches[branch] = foreign
	if _, err := Specify(t.Context(), h, s, specRequest(s, "one")); !errors.Is(err, ErrForeignBranch) || h.writes != 0 {
		t.Errorf("a branch of somebody else: got %v after %d writes", err, h.writes)
	}

	delete(h.branches, branch)
	specify(t, h, s, "one")
	h.before = func(call string) { // a person pushes while the files are written
		if call == "make commit" {
			h.branches[branch] = foreign
		}
	}
	if _, err := Specify(t.Context(), h, s, specRequest(s, "two")); !errors.Is(err, ErrForeignBranch) || h.branches[branch] != foreign {
		t.Errorf("a commit during the call: got %v", err)
	}
}

func TestSpecificationNothingNewAfterMerge(t *testing.T) {
	h, s := newSpecHub(t), specSession(t)
	specify(t, h, s, "one")
	h.branches["main"], h.pulls[0].State = h.branches[SpecificationBranch(s.ID)], "closed"
	if _, err := Specify(t.Context(), h, s, specRequest(s, "one")); !errors.Is(err, ErrNothingNew) || len(h.pulls) != 1 {
		t.Errorf("got %v, %d pull requests", err, len(h.pulls))
	}
}

func TestSpecificationOneCommitAndLinkedEpics(t *testing.T) {
	h, s := newSpecHub(t), specSession(t)
	update(t, s, func(x *session.Session) { x.Title = "Fixes #7 for @octocat" })
	r := specify(t, h, s, "one")
	checkSpecification(t, h, s, "one", 1)
	if r.Branch != "ideamill/"+s.ID || h.pulls[0].Head.Ref != r.Branch {
		t.Errorf("branch %q", r.Branch)
	}
	body := h.pulls[0].Body
	for _, link := range []string{"- #1 Epic e1\n", "- #2 Epic e2\n"} {
		if !strings.Contains(body, link) {
			t.Errorf("%q is missing in %s", link, body)
		}
	}
	closing := regexp.MustCompile(`(?i)\b(close[sd]?|fix(e[sd])?|resolve[sd]?):?\s+\S*#[0-9]`)
	for _, text := range []string{body, h.pulls[0].Title, h.commits[r.Commit].message} {
		if closing.MatchString(text) || strings.Contains(text, "@octocat") {
			t.Errorf("closes an issue or notifies somebody: %q", text)
		}
	}
}

func TestSpecificationRefusedBeforeAnyCall(t *testing.T) {
	h, s := newSpecHub(t), specSession(t)
	try := func(name string, want error, change func(*SpecificationRequest)) {
		t.Helper()
		r := specRequest(s, "one")
		change(&r)
		if _, err := Specify(t.Context(), h, s, r); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
	}
	same := func(*SpecificationRequest) {}
	try("another plan", ErrNotShown, func(r *SpecificationRequest) { r.Hash = "0" })
	try("another repo", ErrNotShown, func(r *SpecificationRequest) { r.Repo = "octo/other" })
	running.Store(s, true)
	try("busy", ErrBusy, same)
	running.Delete(s)
	update(t, s, func(x *session.Session) { x.Stage = session.StageApproved })
	try("not published", ErrNotPublished, same)
	if h.calls != 0 || slices.Contains(slices.Collect(maps.Keys(h.branches)), SpecificationBranch(s.ID)) {
		t.Errorf("GitHub was called %d times", h.calls)
	}
}
