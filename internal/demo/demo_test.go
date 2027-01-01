package demo

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

func TestPrepare(t *testing.T) {
	hub := NewGitHub()
	address, stop, err := hub.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	made, err := Prepare(t.Context(), t.TempDir(), address)
	if err != nil {
		t.Fatal(err)
	}
	store, err := session.NewStore(made.Data)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.Get(made.Session)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Messages) != 2 || sess.Messages[0].Text != strings.TrimSpace(Idea) || len(sess.Questions) != 1 || len(sess.Brief.InScope) != 2 {
		t.Errorf("messages %d, questions %d, brief %+v", len(sess.Messages), len(sess.Questions), sess.Brief)
	}
	if content := sess.Repos[Repo]; len(content.Names) != 6 || content.OpenIssues != 1 {
		t.Errorf("what was read of the repo: %+v", content)
	}
	if len(sess.Brief.Assumptions) != 0 || len(sess.MissingProposal()) != 0 {
		t.Errorf("assumptions %q, missing %q: the recorded answers expect none", sess.Brief.Assumptions, sess.MissingProposal())
	}
	if len(hub.Writes()) != 0 {
		t.Errorf("writes %+v", hub.Writes())
	}
}

func TestGitHubRefuses(t *testing.T) {
	hub := NewGitHub()
	s := httptest.NewServer(hub)
	defer s.Close()
	for _, tt := range []struct {
		method, path, body, token string
		want                      int
	}{
		{"GET", "/repos/octo/shop", "", "", http.StatusNotFound},
		{"GET", "/repos/" + Repo + "/issues/2", "", "", http.StatusNotFound},
		{"POST", "/repos/" + Repo + "/issues", `{"title": "a"}`, "", http.StatusUnauthorized},
		{"POST", "/repos/" + Repo + "/issues", `{"title": " "}`, "x", http.StatusUnprocessableEntity},
		{"POST", "/repos/" + Repo + "/issues", `rubbish`, "x", http.StatusBadRequest},
	} {
		req, err := http.NewRequestWithContext(t.Context(), tt.method, s.URL+tt.path, strings.NewReader(tt.body))
		if err != nil {
			t.Fatal(err)
		}
		if tt.token != "" {
			req.Header.Set("Authorization", tt.token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tt.want {
			t.Errorf("%s %s: status %d, want %d", tt.method, tt.path, res.StatusCode, tt.want)
		}
	}
	if len(hub.Writes()) != 0 {
		t.Errorf("a refused call was counted: %+v", hub.Writes())
	}
}

// TestGitHubLinks uses the real client, which sends ids and not numbers.
func TestGitHubLinks(t *testing.T) {
	hub := NewGitHub()
	s := httptest.NewServer(hub)
	defer s.Close()
	c, err := github.New("made-up", github.WithBaseURL(s.URL), github.WithWritePause(0))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var made []github.Issue
	for _, title := range []string{"a", "b", "c"} {
		i, err := c.CreateIssue(ctx, Repo, github.NewIssue{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, i)
	}
	if err := c.AddSubIssue(ctx, Repo, made[0].Number, made[2].ID); err != nil {
		t.Error(err)
	}
	if err := c.AddSubIssue(ctx, Repo, made[1].Number, made[2].ID); err == nil {
		t.Error("an issue got a second parent")
	}
	if err := c.AddBlockedBy(ctx, Repo, made[2].Number, made[1].ID); err != nil {
		t.Error(err)
	}
	if err := c.AddBlockedBy(ctx, Repo, made[2].Number, github.IssueID(made[1].Number)); err == nil {
		t.Error("the number of an issue was taken for its id")
	}
	for range 2 { // one that is there is no error for the client
		if err := c.CreateLabel(ctx, Repo, github.Label{Name: "factory"}); err != nil {
			t.Error(err)
		}
	}
	last := hub.Issues()[3]
	if len(last.BlockedBy) != 1 || last.BlockedBy[0] != made[1].Number || len(hub.Writes()) != 6 {
		t.Errorf("issue %+v, writes %+v", last, hub.Writes())
	}
}
