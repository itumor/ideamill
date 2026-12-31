package github

import (
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestViewerAndAuthor(t *testing.T) {
	c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); r.Method != http.MethodGet || got != "Bearer "+testToken {
			t.Errorf("%s with the authorization %q", r.Method, got)
		}
		switch r.URL.Path {
		case "/user":
			io.WriteString(w, `{"id":5,"login":"octocat","type":"User"}`)
		case "/repos/octo/demo/issues":
			io.WriteString(w, `[{"id":1001,"number":1,"user":{"id":5,"login":"octocat"}},{"id":1002,"number":2,"user":null}]`)
		case "/repos/octo/demo/issues/1":
			io.WriteString(w, `{"id":1001,"number":1,"user":{"id":5,"login":"octocat"}}`)
		case "/repos/octo/demo/issues/3": // moved to another repo
			io.WriteString(w, `{"id":1003,"number":77}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	want := User{ID: 5, Login: "octocat"}
	if got, err := c.Viewer(t.Context()); err != nil || got != want {
		t.Errorf("viewer: got %+v, %v", got, err)
	}
	issues, err := c.ListIssues(t.Context(), testRepo)
	if err != nil || len(issues) != 2 {
		t.Fatalf("got %+v, %v", issues, err)
	}
	if issues[0].User != want || issues[1].User != (User{}) {
		t.Errorf("authors: got %+v and %+v", issues[0].User, issues[1].User)
	}
	if got, err := c.GetIssue(t.Context(), testRepo, 1); err != nil || got.ID != 1001 || got.User != want {
		t.Errorf("one issue: got %+v, %v", got, err)
	}
	if _, err := c.GetIssue(t.Context(), testRepo, 3); err == nil {
		t.Error("an issue with another number has no error")
	}
	if _, err := c.GetIssue(t.Context(), testRepo, 0); err == nil {
		t.Error("issue 0 has no error")
	}
}

func TestViewerWithoutAccount(t *testing.T) {
	c, _ := start(t, answerWith(200, `{}`))
	if got, err := c.Viewer(t.Context()); err == nil {
		t.Errorf("an answer without an id gives %+v", got)
	}
	c, _ = start(t, answerWith(401, `{"message":"Bad credentials"}`))
	if _, err := c.Viewer(t.Context()); !errors.Is(err, ErrToken) {
		t.Errorf("got %v, want ErrToken", err)
	}
}
