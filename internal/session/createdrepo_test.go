package session

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCreatedReposNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.CreatedRepos == nil {
		t.Error("nil after create")
	}

	// A file of an older version has no such field.
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["created_repos"]) != "{}" {
		t.Errorf("a new file has %s", fields["created_repos"])
	}
	delete(fields, "created_repos")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.CreatedRepos == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.CreatedRepos = nil; return nil }); err != nil || got.CreatedRepos == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestRepoIsNew(t *testing.T) {
	const repo = "octo/shop"
	wrote := []string{"README.md", "docs/roadmap.md", "LICENSE"}
	readme := func(text string, cut bool) []RepoFile { return []RepoFile{{Path: "README.md", Text: text, Cut: cut}} }
	for name, test := range map[string]struct {
		change func(*Session)
		want   bool
	}{
		"just created":              {func(*Session) {}, true},
		"no repo":                   {func(s *Session) { s.Repo = "" }, false},
		"another repo":              {func(s *Session) { s.Repo = "octo/old" }, false},
		"in other letters":          {func(s *Session) { s.Repo = "Octo/Shop" }, true},
		"read, and nothing changed": {func(s *Session) { s.Repos[repo] = RepoContent{Names: wrote, Files: readme("# Shop\n", false)} }, true},
		"a file of somebody else":   {func(s *Session) { s.Repos[repo] = RepoContent{Names: append([]string{"main.go"}, wrote...)} }, false},
		"another README":            {func(s *Session) { s.Repos[repo] = RepoContent{Names: wrote, Files: readme("# Mine\n", false)} }, false},
		"a part of a README":        {func(s *Session) { s.Repos[repo] = RepoContent{Names: wrote, Files: readme("# Shop\n", true)} }, false},
		"read in other letters":     {func(s *Session) { s.Repos["Octo/Shop"] = RepoContent{Names: []string{"main.go"}} }, false},
		"code at the same commit":   {func(s *Session) { s.Code[repo] = Code{Commit: "c1"} }, true},
		"code at another commit":    {func(s *Session) { s.Code[repo] = Code{Commit: "c2"} }, false},
		"code that is not allowed":  {func(s *Session) { s.Code[repo] = Code{Private: true} }, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := &Session{
				Repo: repo, Code: map[string]Code{}, Repos: map[string]RepoContent{repo: {Names: wrote}},
				CreatedRepos: map[string]CreatedRepo{repo: NewCreatedRepo("c1", wrote, "# Shop\n")},
			}
			test.change(s)
			if got := s.RepoIsNew(); got != test.want {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
