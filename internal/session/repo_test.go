package session

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestReopenKeepsRepoContent(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	want, err := s.Update(made.ID, func(x *Session) error {
		x.Repo = "octo/demo"
		x.Repos[x.Repo] = RepoContent{
			Read: now(), Languages: []string{"Go"},
			Files:  []RepoFile{{Path: "README.md", Text: "A <b>shop</b>", Cut: true}},
			Names:  []string{"README.md", "go.mod"},
			Issues: []RepoIssue{{Number: 3, Title: "Pay", Text: "By card", Cut: true}}, OpenIssues: 1,
			MoreIssues: true, LeftOut: true,
			Facts: []Fact{{What: "It is a shop", File: "README.md"}},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireFilled(t, "Repos", reflect.ValueOf(want.Repos["octo/demo"]))
	got, err := open(t, data).Get(made.ID)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
}

func TestOlderFileWithoutRepoContent(t *testing.T) {
	s := open(t, t.TempDir())
	id := create(t, s, "old").ID
	file, err := os.ReadFile(s.path(id))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(fields["repos"])) != "{}" {
		t.Errorf("a new session has repos %s, want an empty object", fields["repos"])
	}
	delete(fields, "repos")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(id), file, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(id, func(x *Session) error { x.Title = "new"; return nil })
	if err != nil || got.Title != "new" || len(got.Repos) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}
