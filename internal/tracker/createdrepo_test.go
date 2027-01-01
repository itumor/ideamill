package tracker

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

func TestCreatedRepoEntryNamesItsFiles(t *testing.T) {
	for _, license := range []string{"mit", ""} {
		h := newRepoHub(t)
		s, _ := repoSession(t)
		r := repoRequest(s)
		r.License = license
		result, err := CreateRepo(t.Context(), h, s, r)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"README.md", "docs/roadmap.md", SpecificationFolder(s.ID) + "proposal.md"}
		if license != "" {
			want = append(want, "LICENSE")
		}
		sess := get(t, s)
		created := sess.CreatedRepos[testRepo]
		if created.Commit != result.Commit || !slices.Equal(created.Paths, want) || !slices.Equal(sess.Repos[testRepo].Names, want) {
			t.Errorf("licence %q: created %+v, read %+v, want the files %q", license, created, sess.Repos[testRepo], want)
		}
		if !sess.RepoIsNew() {
			t.Errorf("licence %q: the repo is not new", license)
		}
		// A later reading finds the README that was written.
		update(t, s, func(x *session.Session) {
			x.Repos[testRepo] = session.RepoContent{Names: want, Files: []session.RepoFile{{Path: "README.md", Text: h.files("main")["README.md"]}}}
		})
		if !get(t, s).RepoIsNew() {
			t.Errorf("licence %q: the repo is not new after it was read", license)
		}
	}
}

func TestCreatedRepoHasNoEntryAfterBreak(t *testing.T) {
	for _, lost := range []bool{false, true} { // the call did not arrive, or its answer got lost
		n := 1
		for ; ; n++ {
			h := newRepoHub(t)
			s, _ := repoSession(t)
			h.breakAt, h.lost = n, lost
			_, err := CreateRepo(t.Context(), h, s, repoRequest(s))
			if err == nil {
				break // there is no call n
			}
			if !errors.Is(err, errBreak) {
				t.Fatalf("lost=%v, call %d: %v", lost, n, err)
			}
			if sess := get(t, s); len(sess.Repos) != 0 || len(sess.CreatedRepos) != 0 {
				t.Errorf("lost=%v, call %d: the session has %+v and %+v", lost, n, sess.Repos, sess.CreatedRepos)
			}
			h.breakAt = 0
			if _, err := CreateRepo(t.Context(), h, s, repoRequest(s)); err != nil {
				t.Fatalf("lost=%v, after a break at call %d: %v", lost, n, err)
			}
			if sess := get(t, s); !sess.RepoIsNew() || sess.CreatedRepos[testRepo].Commit != h.branches["main"] {
				t.Errorf("lost=%v, after a break at call %d: the session has %+v", lost, n, sess.CreatedRepos)
			}
		}
		if n < 9 {
			t.Errorf("only %d calls were broken", n-1)
		}
	}
}

func TestCreatedRepoEntryHasNoPrivateText(t *testing.T) {
	const token = "fake"
	t.Setenv(github.TokenVariable, token)
	h := newRepoHub(t)
	s, _ := repoSession(t)
	private := []string{token, "Titleword", "Problemword", "Decisionword", "Summaryword", "Proposalword"}
	p := testPlan()
	p.Summary = "Summaryword"
	approve(t, s, p)
	update(t, s, func(x *session.Session) {
		x.Title, x.Brief.Problem = "Titleword", "Problemword"
		x.Brief.Decisions = []session.Decision{{What: "Decisionword"}}
	})
	r := repoRequest(s)
	r.Hash = plan.Hash(p)
	r.Files[0].Text = "Proposalword"
	if _, err := CreateRepo(t.Context(), h, s, r); err != nil {
		t.Fatal(err)
	}
	written := strings.Join(slices.Collect(maps.Values(h.files("main"))), "\n")
	sess := get(t, s)
	content, created := sess.Repos[testRepo], sess.CreatedRepos[testRepo]
	entries, err := json.Marshal([]any{content, created})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range private {
		if text != token && !strings.Contains(written, text) {
			t.Errorf("%q was not written, so the test proves nothing", text)
		}
		if strings.Contains(string(entries), text) {
			t.Errorf("%q stands in %s", text, entries)
		}
	}
	if len(content.Names) == 0 || len(content.Files) != 0 || len(content.Facts) != 0 || len(content.Issues) != 0 {
		t.Errorf("the entry has more than names: %+v", content)
	}
	// The page goes through these lists.
	if content.Files == nil || content.Languages == nil || content.Issues == nil || content.Facts == nil {
		t.Errorf("a list is missing: %+v", content)
	}
}

// What an unfinished creation leaves behind, when a person then makes the repo the one of the session without reading it.
func TestUnfinishedRepoIsNewOnlyWithItsFiles(t *testing.T) {
	// stopAt runs a creation whose call gets no answer.
	stopAt := func(t *testing.T, h *repoHub, s Session, r NewRepoRequest, call string, lost bool) {
		t.Helper()
		h.before = func(one string) {
			if one == call {
				h.breakAt, h.lost = h.calls, lost
			}
		}
		if _, err := CreateRepo(t.Context(), h, s, r); !errors.Is(err, errBreak) {
			t.Fatalf("got %v", err)
		}
		h.before, h.breakAt = nil, 0
	}
	foreign := func(t *testing.T, h *repoHub, s Session, r NewRepoRequest) {
		t.Helper()
		h.branches["main"] = h.commit(h.branches["main"], map[string]string{"main.go": "theirs"})
		if _, err := CreateRepo(t.Context(), h, s, r); !errors.Is(err, ErrForeignCommit) {
			t.Fatalf("got %v", err)
		}
	}
	// arrived leaves the files of the first plan in the repo, and those of the second one on their way.
	arrived := func(t *testing.T, h *repoHub, s Session) NewRepoRequest {
		t.Helper()
		stopAt(t, h, s, repoRequest(s), "advance", true)
		p := testPlan()
		p.Summary = "Another summary"
		approve(t, s, p)
		r := repoRequest(s)
		r.Hash = plan.Hash(p)
		stopAt(t, h, s, r, "advance", false)
		return r
	}
	for name, test := range map[string]struct {
		leave func(*testing.T, *repoHub, Session)
		want  bool
	}{
		"before the files": {func(t *testing.T, h *repoHub, s Session) { stopAt(t, h, s, repoRequest(s), "tree", false) }, false},
		"somebody else was faster": {func(t *testing.T, h *repoHub, s Session) {
			stopAt(t, h, s, repoRequest(s), "tree", false)
			foreign(t, h, s, repoRequest(s))
		}, false},
		"the files are there": {func(t *testing.T, h *repoHub, s Session) { arrived(t, h, s) }, true},
		"somebody else wrote after the files": {func(t *testing.T, h *repoHub, s Session) {
			foreign(t, h, s, arrived(t, h, s))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRepoHub(t)
			s, _ := repoSession(t)
			test.leave(t, h, s)
			update(t, s, func(x *session.Session) { x.Repo = testRepo })
			sess := get(t, s)
			if stored := sess.NewRepos[testRepo]; stored.ID == 0 {
				t.Errorf("the creation left %+v, so the test proves nothing", stored)
			}
			if got := sess.RepoIsNew(); got != test.want {
				t.Errorf("new: %v, want %v, with %+v", got, test.want, sess.NewRepos)
			}
		})
	}
}
