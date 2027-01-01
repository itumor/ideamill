package quality

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const shop = "octo/shop"

// created returns a good session whose repo Ideamill has just created, so the evidence of its design is gone.
func created() *session.Session {
	s := good()
	paths := []string{"README.md", "docs/roadmap.md"}
	s.Code, s.DesignCode = nil, nil
	s.Repos = map[string]session.RepoContent{shop: {Names: paths}}
	s.CreatedRepos = map[string]session.CreatedRepo{shop: session.NewCreatedRepo("c1", paths, "# Plants\n")}
	return s
}

func inRepository(r Report) []Finding {
	return slices.DeleteFunc(slices.Clone(r.Findings), func(f Finding) bool { return f.Category != Repository })
}

// sameAsWithout wants the score that the session has without a repo.
func sameAsWithout(t *testing.T, s *session.Session) {
	t.Helper()
	got := check(t, s)
	repo := s.Repo
	s.Repo = ""
	want := check(t, s)
	s.Repo = repo
	if got.Score != want.Score || len(got.Findings) != len(want.Findings) {
		t.Errorf("score %d with %+v, without a repo %d with %+v", got.Score, got.Findings, want.Score, want.Findings)
	}
	if c := category(t, got, Repository); c.Counted || c.Of != 0 || len(inRepository(got)) != 0 {
		t.Errorf("the category of the repo is %+v with %+v", c, inRepository(got))
	}
}

func TestCreatedRepoCountsLikeNone(t *testing.T) {
	s := created()
	sameAsWithout(t, s) // the design names evidence that does not exist, which is about the design here
	if !slices.ContainsFunc(check(t, s).Findings, func(f Finding) bool { return f.Category == Design && strings.Contains(f.Wrong, "E1") }) {
		t.Error("nothing says that the evidence does not exist")
	}
	// Its code was read, and there was only what Ideamill wrote.
	s.Code = map[string]session.Code{shop: {Commit: "c1", Files: []session.CodeFile{{Path: "README.md"}}}}
	sameAsWithout(t, s)
}

func TestCreatedRepoWithForeignFilesNeedsCode(t *testing.T) {
	s := created()
	s.Repos[shop] = session.RepoContent{Names: []string{"README.md", "docs/roadmap.md", "list.go"}}
	unread := func(f Finding) bool { return strings.Contains(f.Wrong, "The code was not read") && f.Lost > 0 }
	report := check(t, s)
	if c := category(t, report, Repository); !c.Counted || c.Of != 10 {
		t.Errorf("the category of the repo is %+v", c)
	}
	if !slices.ContainsFunc(inRepository(report), unread) {
		t.Errorf("nothing says that the code was not read: %+v", report.Findings)
	}

	read := good()
	s.Code, s.DesignCode = read.Code, read.DesignCode
	report = check(t, s)
	if c := category(t, report, Repository); !c.Counted || c.Points != 10 || report.Score != 100 {
		t.Errorf("after the code was read: score %d with %+v", report.Score, report.Findings)
	}
}

func TestExistingRepoNotReadStaysBlocker(t *testing.T) {
	for name, change := range map[string]func(*session.Session){
		"nothing was created": func(*session.Session) {},
		"another repo was created": func(s *session.Session) {
			s.CreatedRepos = map[string]session.CreatedRepo{"octo/other": session.NewCreatedRepo("c1", nil, "")}
		},
		"another repo is not finished": func(s *session.Session) {
			s.NewRepos = map[string]session.NewRepo{"octo/other": {ID: 7, Base: "c0", Commit: "c1"}}
		},
		"nobody knows whether it was created": func(s *session.Session) {
			s.NewRepos = map[string]session.NewRepo{shop: {}}
		},
		"it was created, and nothing was written": func(s *session.Session) {
			s.NewRepos = map[string]session.NewRepo{shop: {ID: 7}}
		},
		"nobody knows whether the files arrived": func(s *session.Session) {
			s.NewRepos = map[string]session.NewRepo{shop: {ID: 7, Base: "c0", Sending: "c1"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := good()
			s.Repos, s.Code = nil, nil
			change(s)
			report := check(t, s)
			found := inRepository(report)
			if len(found) == 0 || found[0].Severity != Blocker || found[0].Lost != 10 || found[0].Wrong != "The idea names a repo that was not read." {
				t.Errorf("found %+v", found)
			}
			if c := category(t, report, Repository); !c.Counted || c.Points != 0 {
				t.Errorf("the category of the repo is %+v", c)
			}
		})
	}
}

// An older session knows its work while NewRepos has the commit that was seen in the repo. A test of the package tracker
// shows that a creation leaves this state behind.
func TestOlderSessionKnowsCreatedRepo(t *testing.T) {
	s := created()
	s.Repos, s.CreatedRepos = nil, nil
	s.NewRepos = map[string]session.NewRepo{shop: {ID: 70, Base: "c0", Commit: "c1", Sending: "c2"}}
	sameAsWithout(t, s)
	if len(s.CreatedRepos) != 0 || len(s.Repos) != 0 {
		t.Error("the answer was stored")
	}
	// What was read there counts, because nobody knows what Ideamill wrote.
	s.Repos = map[string]session.RepoContent{shop: {Names: []string{"README.md"}}}
	if c := category(t, check(t, s), Repository); !c.Counted {
		t.Errorf("after the repo was read: %+v", c)
	}
}

// A finished creation of an older version left only the name of the repo, so the repo has to be read, which closes the gap.
func TestOlderSessionWithFinishedRepoHasToRead(t *testing.T) {
	s := created()
	s.Repos, s.CreatedRepos = nil, nil
	if c := category(t, check(t, s), Repository); !c.Counted || c.Points != 0 {
		t.Errorf("before the repo was read: %+v", c)
	}
	s.Repos = map[string]session.RepoContent{shop: {Names: []string{"README.md"}}}
	read := good()
	s.Code, s.DesignCode = read.Code, read.DesignCode
	if c := category(t, check(t, s), Repository); !c.Counted || c.Points != 10 {
		t.Errorf("after it was read: %+v", c)
	}
}
