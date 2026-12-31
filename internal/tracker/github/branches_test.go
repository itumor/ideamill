package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestBranchCalls(t *testing.T) {
	const pull = `{"number":7,"state":"open","title":"T","body":null,"html_url":"u","head":{"ref":"ideamill/x","repo":{"full_name":"Octo/demo"}}}`
	const fork = `{"number":8,"state":"open","head":{"ref":"ideamill/x","repo":{"full_name":"octo/fork"}}},{"number":9,"state":"open","head":{"ref":"ideamill/x","repo":null}}`
	is := func(got, want any, err error) error {
		if err == nil && got != want {
			return fmt.Errorf("got %v, want %v", got, want)
		}
		return err
	}
	for _, test := range []struct {
		request, body string
		status        int
		answer        string
		call          func(context.Context, *Client) error
	}{
		{"GET ", "", 200, `{"default_branch":"main"}`, func(ctx context.Context, c *Client) error {
			got, err := c.DefaultBranch(ctx, testRepo)
			return is(got, "main", err)
		}},
		{"GET /git/ref/heads/ideamill/a%25b", "", 200, `{"object":{"sha":"` + shaA + `"}}`, func(ctx context.Context, c *Client) error {
			got, err := c.BranchTip(ctx, testRepo, "ideamill/a%b")
			return is(got, shaA, err)
		}},
		{"GET /git/ref/heads/none", "", 404, `{}`, func(ctx context.Context, c *Client) error {
			got, err := c.BranchTip(ctx, testRepo, "none")
			return is(got, "", err)
		}},
		{"GET /git/commits/" + shaA, "", 200, `{"sha":"` + shaA + `","tree":{"sha":"` + shaB + `"}}`, func(ctx context.Context, c *Client) error {
			got, err := c.GetCommit(ctx, testRepo, shaA)
			return is(got.Tree.SHA, shaB, err)
		}},
		{"POST /git/trees", `{"base_tree":"` + shaA + `","tree":[{"path":"a/b.md","mode":"100644","type":"blob","content":"text"}]}`, 201, `{"sha":"` + shaB + `"}`,
			func(ctx context.Context, c *Client) error {
				got, err := c.CreateTree(ctx, testRepo, shaA, []NewFile{{"a/b.md", "text"}})
				return is(got, shaB, err)
			}},
		{"POST /git/commits", `{"message":"M","tree":"` + shaA + `","parents":["` + shaB + `"]}`, 201, `{"sha":"` + shaA + `"}`,
			func(ctx context.Context, c *Client) error {
				got, err := c.CreateCommit(ctx, testRepo, "M", shaA, shaB)
				return is(got, shaA, err)
			}},
		{"POST /git/refs", `{"ref":"refs/heads/ideamill/x","sha":"` + shaA + `"}`, 201, `{}`,
			func(ctx context.Context, c *Client) error { return c.CreateBranch(ctx, testRepo, "ideamill/x", shaA) }},
		{"PATCH /git/refs/heads/ideamill/x", `{"force":true,"sha":"` + shaA + `"}`, 200, `{}`,
			func(ctx context.Context, c *Client) error { return c.ReplaceBranch(ctx, testRepo, "ideamill/x", shaA) }},
		{"GET /pulls?head=octo%3Aideamill%2Fx&state=open&per_page=100&page=1", "", 200, "[" + fork + "," + pull + "]",
			func(ctx context.Context, c *Client) error {
				got, err := c.ListOpenPulls(ctx, testRepo, "ideamill/x")
				if err == nil && (len(got) != 1 || got[0].Number != 7) {
					return fmt.Errorf("got %+v", got)
				}
				return err
			}},
		{"GET /pulls/7", "", 200, pull, func(ctx context.Context, c *Client) error {
			got, err := c.GetPull(ctx, testRepo, 7)
			return is(got.Title, "T", err)
		}},
		{"POST /pulls", `{"title":"T","head":"ideamill/x","base":"main","body":"B"}`, 201, pull, func(ctx context.Context, c *Client) error {
			got, err := c.CreatePull(ctx, testRepo, NewPull{Title: "T", Head: "ideamill/x", Base: "main", Body: "B"})
			return is(got.Number, 7, err)
		}},
		{"PATCH /pulls/7", `{"title":"T","body":"B"}`, 200, pull, func(ctx context.Context, c *Client) error {
			got, err := c.EditPull(ctx, testRepo, 7, PullText{Title: "T", Body: "B"})
			return is(got.Number, 7, err)
		}},
	} {
		t.Run(test.request, func(t *testing.T) {
			calls := 0
			c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if got := r.Method + " " + strings.TrimPrefix(r.RequestURI, "/repos/"+testRepo); got != test.request {
					t.Errorf("request %s", got)
				}
				if sent, _ := io.ReadAll(r.Body); string(sent) != test.body {
					t.Errorf("body %s, want %s", sent, test.body)
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.answer)
			})
			if err := test.call(t.Context(), c); err != nil || calls != 1 {
				t.Errorf("%d calls, %v", calls, err)
			}
		})
	}
}

func TestBranchErrors(t *testing.T) {
	c, _ := start(t, answerWith(409, `{"message":"Git Repository is empty."}`))
	if _, err := c.BranchTip(t.Context(), testRepo, "main"); !errors.Is(err, ErrEmptyRepo) {
		t.Errorf("an empty repo: %v", err)
	}
	c, _ = start(t, answerWith(404, `{}`))
	if _, err := c.DefaultBranch(t.Context(), testRepo); !errors.Is(err, ErrNoRepo) {
		t.Errorf("no repo: %v", err)
	}
	c, _ = start(t, answerWith(200, `{}`))
	if _, err := c.BranchTip(t.Context(), testRepo, "main"); err == nil {
		t.Error("an answer without a SHA has no error")
	}
	if _, err := c.DefaultBranch(t.Context(), testRepo); err == nil {
		t.Error("an answer without a branch has no error")
	}
}

func TestWrongBranchInputIsNotSent(t *testing.T) {
	c, _ := start(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("sent %s", r.RequestURI) })
	ctx := t.Context()
	for _, branch := range []string{"", "/", "a/", "a//b", "..", "a/../b", "a b", "a\nb", "a:b"} {
		if c.CreateBranch(ctx, testRepo, branch, shaA) == nil || c.ReplaceBranch(ctx, testRepo, branch, shaA) == nil {
			t.Errorf("branch %q has no error", branch)
		}
	}
	if _, err := c.CreateTree(ctx, testRepo, "", []NewFile{{"a", "b"}}); err == nil {
		t.Error("a tree without a base has no error")
	}
	if _, err := c.GetCommit(ctx, testRepo, "../x"); err == nil {
		t.Error("a wrong SHA has no error")
	}
	if _, err := c.GetPull(ctx, testRepo, 0); err == nil {
		t.Error("pull request 0 has no error")
	}
}
