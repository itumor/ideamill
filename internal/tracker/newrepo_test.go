package tracker

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// repoHub is a GitHub in memory in which testRepo can be created. The branches and commits are those of specHub.
type repoHub struct {
	*specHub
	repo    *github.Repo // nil while there is none
	hidden  bool         // GitHub does not show it yet
	created []github.NewRepo
	refuse  error // the answer to a creation
}

func newRepoHub(t *testing.T) *repoHub {
	h := &repoHub{specHub: newSpecHub(t)}
	h.branches = map[string]string{}
	return h
}

func (h *repoHub) Viewer(context.Context) (user github.User, err error) {
	err = h.call(testRepo, "viewer", false, func() error { user = github.User{ID: 5, Login: "Octo"}; return nil })
	return user, err
}

func (h *repoHub) FindRepo(_ context.Context, repo string) (found github.Repo, there bool, err error) {
	err = h.call(repo, "find", false, func() error {
		if there = h.repo != nil && !h.hidden; there {
			found = *h.repo
		}
		return nil
	})
	return found, there && err == nil, err
}

func (h *repoHub) CreateRepo(_ context.Context, in github.NewRepo) (made github.Repo, err error) {
	name := in.Owner + "/" + in.Name
	reached := false
	err = h.call(name, "create repo", true, func() error {
		reached = true
		if h.refuse != nil {
			return h.refuse
		}
		if h.repo != nil {
			return github.ErrRepoExists
		}
		h.created = append(h.created, in)
		h.repo = &github.Repo{ID: 70, Name: name, Description: in.Description, DefaultBranch: "main", Private: in.Private}
		h.branches["main"] = h.commit("", map[string]string{"README.md": "# demo", "LICENSE": "licence"})
		made = *h.repo
		return nil
	})
	if reached && errors.Is(err, errBreak) {
		err = errors.Join(err, github.ErrOutcomeUnknown)
	}
	return made, err
}

func (h *repoHub) InitialTree(_ context.Context, repo, sha string) (tree string, err error) {
	err = h.call(repo, "initial", false, func() error {
		if h.commits[sha].parent != "" {
			return github.ErrNotInitial
		}
		tree = h.commits[sha].tree
		return nil
	})
	return tree, err
}

func (h *repoHub) AdvanceBranch(_ context.Context, repo, branch, sha string) error {
	return h.call(repo, "advance", true, func() error {
		if branch != "main" || h.commits[sha].parent != h.branches[branch] {
			return refused("Update is not a fast forward")
		}
		h.branches[branch] = sha
		return nil
	})
}

func repoSession(t *testing.T) (s Session, data string) {
	t.Helper()
	s, data = newSession(t)
	update(t, s, func(x *session.Session) { x.Repo = "" })
	return s, data
}

func repoRequest(s Session) NewRepoRequest {
	return NewRepoRequest{
		Hash: plan.Hash(testPlan()), Repo: testRepo, Private: true, License: "mit",
		Files: []github.NewFile{{Path: SpecificationFolder(s.ID) + "proposal.md", Text: "proposal"}},
	}
}

// checkNewRepo wants one repo with exactly one commit on top of the first one, and a session that has it.
func checkNewRepo(t *testing.T, h *repoHub, s Session) {
	t.Helper()
	if len(h.created) != 1 {
		t.Fatalf("%d repos were created", len(h.created))
	}
	tip := h.commits[h.branches["main"]]
	if tip.parent == "" || h.commits[tip.parent].parent != "" {
		t.Error("there is not exactly one commit on top of the first one")
	}
	files := h.files("main")
	for path, want := range map[string]string{
		"README.md": "# Ideas\n", "LICENSE": "licence", "docs/roadmap.md": "Epic e1", SpecificationFolder(s.ID) + "proposal.md": "proposal",
	} {
		if !strings.Contains(files[path], want) {
			t.Errorf("%s is %q, want %q in it", path, files[path], want)
		}
	}
	if sess := get(t, s); sess.Repo != testRepo || len(sess.NewRepos) != 0 || sess.Stage != session.StageApproved {
		t.Errorf("session with the repo %q, the new repo %+v and the stage %s", sess.Repo, sess.NewRepos, sess.Stage)
	}
}

func TestNewRepoGoesOnAfterEveryBreak(t *testing.T) {
	for _, lost := range []bool{false, true} { // the call did not arrive, or its answer got lost
		n := 1
		for ; ; n++ {
			h := newRepoHub(t)
			s, data := repoSession(t)
			h.breakAt, h.lost = n, lost
			_, err := CreateRepo(t.Context(), h, s, repoRequest(s))
			if err == nil {
				break // there is no call n
			}
			if !errors.Is(err, errBreak) {
				t.Fatalf("lost=%v, call %d: %v", lost, n, err)
			}
			if get(t, s).Repo != "" {
				t.Errorf("lost=%v, call %d: the session has an unfinished repo", lost, n)
			}
			h.breakAt = 0
			s = reopen(t, s, data)
			got, err := CreateRepo(t.Context(), h, s, repoRequest(s))
			if err != nil {
				t.Fatalf("lost=%v, after a break at call %d: %v", lost, n, err)
			}
			if got.Repo != testRepo || !got.Private || got.Commit != h.branches["main"] {
				t.Errorf("got %+v", got)
			}
			checkNewRepo(t, h, s)
		}
		if n < 9 {
			t.Errorf("only %d calls were broken", n-1)
		}
	}
}

// The plan changed after the commit arrived and its answer got lost: the files of the new plan follow.
func TestNewRepoGoesOnWithNewPlan(t *testing.T) {
	h := newRepoHub(t)
	s, _ := repoSession(t)
	h.before = func(call string) {
		if call == "advance" {
			h.breakAt, h.lost = h.calls, true
		}
	}
	if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); !errors.Is(err, errBreak) {
		t.Fatalf("got %v", err)
	}
	first := h.branches["main"]
	p := testPlan()
	p.Summary = "Another summary"
	approve(t, s, p)
	r := repoRequest(s)
	r.Hash = plan.Hash(p)
	h.before = nil
	if _, err := CreateRepo(t.Context(), h, s, r); err != nil {
		t.Fatal(err)
	}
	if h.commits[h.branches["main"]].parent != first || !strings.Contains(h.files("main")["docs/roadmap.md"], "Another summary") {
		t.Errorf("the roadmap is %q", h.files("main")["docs/roadmap.md"])
	}
}

func TestNewRepoLostAnswerCreatesOnce(t *testing.T) {
	for _, hidden := range []bool{false, true} { // GitHub can need a moment until it shows the repo
		h := newRepoHub(t)
		s, _ := repoSession(t)
		h.before = func(call string) {
			if call == "create repo" {
				h.breakAt, h.lost = h.calls, true
			}
		}
		if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); !errors.Is(err, github.ErrOutcomeUnknown) {
			t.Fatalf("got %v", err)
		}
		if stored, ok := get(t, s).NewRepos[testRepo]; !ok || stored.ID != 0 {
			t.Fatalf("stored %+v", stored)
		}
		other := repoRequest(s)
		other.Repo = "octo/second"
		calls := h.calls
		if _, err := CreateRepo(t.Context(), h, s, other); !errors.Is(err, ErrStarted) || h.calls != calls {
			t.Errorf("a second repo: got %v after %d calls", err, h.calls-calls)
		}
		h.hidden = hidden
		h.before = func(call string) {
			if call == "create repo" {
				h.hidden = false
			}
		}
		if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); err != nil {
			t.Fatalf("hidden=%v: %v", hidden, err)
		}
		checkNewRepo(t, h, s)
	}
}

func TestNewRepoNeverAdoptsForeignRepo(t *testing.T) {
	foreign := github.Repo{ID: 9, Name: testRepo, Description: "Made with Ideamill (session 0000000000000000)", DefaultBranch: "main"}
	for name, test := range map[string]struct {
		stored *session.NewRepo
		hidden bool
		want   error
	}{
		"before the first call":                {nil, false, ErrNameTaken},
		"that the token cannot see":            {nil, true, ErrNameTaken},
		"after an answer got lost":             {&session.NewRepo{Private: true, License: "mit"}, false, ErrNameTaken},
		"in place of the one that was created": {&session.NewRepo{Private: true, License: "mit", ID: 70}, false, ErrRepoGone},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRepoHub(t)
			s, _ := repoSession(t)
			if test.stored != nil {
				update(t, s, func(x *session.Session) { x.NewRepos[testRepo] = *test.stored })
			}
			copied := foreign
			h.repo, h.hidden = &copied, test.hidden
			mine := h.commit("", map[string]string{"README.md": "mine"})
			h.branches["main"] = mine
			_, err := CreateRepo(t.Context(), h, s, repoRequest(s))
			if !errors.Is(err, test.want) {
				t.Errorf("got %v", err)
			}
			if len(h.created) != 0 || h.branches["main"] != mine || *h.repo != foreign {
				t.Error("the repo of somebody else was changed")
			}
			if sess := get(t, s); sess.Repo != "" || len(sess.NewRepos) != 0 {
				t.Errorf("the session has %q and %+v", sess.Repo, sess.NewRepos)
			}
		})
	}
}

func TestNewRepoKeepsForeignCommitAndPrivacy(t *testing.T) {
	stop := func(t *testing.T) (*repoHub, Session) {
		h := newRepoHub(t)
		s, _ := repoSession(t)
		h.before = func(call string) {
			if call == "tree" {
				h.breakAt = h.calls
				h.lost = true
			}
		}
		if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); !errors.Is(err, errBreak) {
			t.Fatalf("got %v", err)
		}
		h.before, h.writes = nil, 0
		return h, s
	}
	h, s := stop(t)
	mine := h.commit(h.branches["main"], map[string]string{"README.md": "mine"})
	h.branches["main"] = mine
	if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); !errors.Is(err, ErrForeignCommit) || h.writes != 0 || h.branches["main"] != mine {
		t.Errorf("a commit of a person: got %v after %d writes", err, h.writes)
	}

	h, s = stop(t)
	h.repo.Private = false
	if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); !errors.Is(err, ErrPublic) || h.writes != 0 {
		t.Errorf("a repo that became public: got %v after %d writes", err, h.writes)
	}
	h.repo.Private = true
	if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); err != nil {
		t.Error(err)
	}
	checkNewRepo(t, h, s)
}

func TestNewRepoRefusedCreationIsForgotten(t *testing.T) {
	h := newRepoHub(t)
	s, _ := repoSession(t)
	h.refuse = &github.Error{Status: 403}
	var failed *github.Error
	if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); !errors.As(err, &failed) {
		t.Errorf("got %v", err)
	}
	if stored := get(t, s).NewRepos; len(stored) != 0 {
		t.Errorf("stored %+v", stored)
	}
	h.refuse = nil
	r := repoRequest(s)
	r.License = "" // the person can choose anew
	if _, err := CreateRepo(t.Context(), h, s, r); err != nil {
		t.Error(err)
	}
}

func TestNewRepoRefusedBeforeAnyCall(t *testing.T) {
	h := newRepoHub(t)
	for name, test := range map[string]struct {
		want   error
		change func(*session.Session, *NewRepoRequest)
	}{
		"another plan": {ErrNotShown, func(_ *session.Session, r *NewRepoRequest) { r.Hash = "0" }},
		"not approved": {ErrNotApproved, func(x *session.Session, _ *NewRepoRequest) { x.Stage = session.StagePlanned }},
		"no plan":      {ErrNotApproved, func(x *session.Session, _ *NewRepoRequest) { x.Plan = nil }},
		"has a repo":   {ErrHasRepo, func(x *session.Session, _ *NewRepoRequest) { x.Repo = "octo/shop" }},
		"has issues": {ErrOtherRepo, func(x *session.Session, _ *NewRepoRequest) {
			x.Issues["t1"] = session.Issue{Repo: "octo/shop", Number: 1}
		}},
		"a bad file": {ErrBadFile, func(_ *session.Session, r *NewRepoRequest) {
			r.Files = []github.NewFile{{Path: ".github/workflows/x.yml", Text: "x"}}
		}},
	} {
		s, _ := repoSession(t)
		r := repoRequest(s)
		update(t, s, func(x *session.Session) { test.change(x, &r) })
		if _, err := CreateRepo(t.Context(), h, s, r); !errors.Is(err, test.want) {
			t.Errorf("%s: got %v, want %v", name, err, test.want)
		}
	}
	if h.calls != 0 {
		t.Errorf("GitHub was called %d times", h.calls)
	}
}

func TestNewRepoFirstCommitFiles(t *testing.T) {
	h := newRepoHub(t)
	s, _ := repoSession(t)
	update(t, s, func(x *session.Session) {
		x.Title = "Plants <b>& more</b>"
		x.Brief.Problem = "# Plants\ndry out"
		x.Brief.InScope = []string{"Remind the team", " "}
		x.Brief.Decisions = []session.Decision{{What: "Mail", Why: "Everybody has it"}, {What: "One team"}}
		x.Brief.Terms = []session.Term{{Name: "Team", Meaning: "Who waters"}}
	})
	if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); err != nil {
		t.Fatal(err)
	}
	if in := h.created[0]; in.Organisation || !in.Private || in.License != "mit" {
		t.Errorf("created %+v", in)
	}
	files := h.files("main")
	want := `# Plants &lt;b&gt;&amp; more&lt;/b&gt;

## Problem

\# Plants dry out

## In scope

- Remind the team

## Decisions

- Mail Why: Everybody has it
- One team

## Assumptions

- one user

## Terms

- Team: Who waters

## More

- [Roadmap](docs/roadmap.md)
- [Specification](` + SpecificationFolder(s.ID) + `proposal.md)
`
	if files["README.md"] != want {
		t.Errorf("README.md is\n%s\nwant\n%s", files["README.md"], want)
	}
	want = `# Roadmap

## First

it runs

### Epic e1

goal

- Ticket t2: goal of t2 (after: Ticket t1)
- Ticket t1: goal of t1

### Epic e2

goal

- Ticket t3: goal of t3 (after: Ticket t1; Ticket t2)
`
	if files["docs/roadmap.md"] != want {
		t.Errorf("docs/roadmap.md is\n%s\nwant\n%s", files["docs/roadmap.md"], want)
	}
	if files[SpecificationFolder(s.ID)+"proposal.md"] != "proposal" || files["LICENSE"] != "licence" || len(files) != 4 {
		t.Errorf("files %v", files)
	}
}
