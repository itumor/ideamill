package gitlab_test

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/gitlab/gitlabtest"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const token = "canary/token+1"

// start returns a client for a server that answers with h, and the name of a project there.
func start(t *testing.T, h http.HandlerFunc, options ...gitlab.Option) (*gitlab.Client, string) {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	c, err := gitlab.New(token, append([]gitlab.Option{gitlab.WithBaseURL(server.URL), gitlab.WithWritePause(0)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c, strings.TrimPrefix(server.URL, "http://") + "/group/project"
}

func answerWith(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func client(t *testing.T, s *gitlabtest.Server) *gitlab.Client {
	t.Helper()
	c, err := gitlab.New(gitlabtest.Token, gitlab.WithBaseURL(s.URL), gitlab.WithWritePause(0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTokenFromEnvironment(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Values("PRIVATE-TOKEN")
		io.WriteString(w, `{"id": 5, "username": "root"}`)
	}))
	defer server.Close()
	t.Setenv("IDEAMILL_GITLAB_TOKEN", " "+token+"\n")
	c, err := gitlab.NewFromEnv(gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	user, err := c.Viewer(t.Context())
	if err != nil || user.ID != 5 || user.Login != "root" || !reflect.DeepEqual(got, []string{token}) {
		t.Errorf("user %+v, error %v, sent %q", user, err, got)
	}
	for _, bad := range []string{"", "  ", "canary words"} {
		t.Setenv("IDEAMILL_GITLAB_TOKEN", bad)
		if _, err := gitlab.NewFromEnv(); err == nil || !strings.Contains(err.Error(), "IDEAMILL_GITLAB_TOKEN") || strings.Contains(err.Error(), "canary") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestTokenNotInErrors(t *testing.T) {
	every := []string{token, url.QueryEscape(token), url.PathEscape(token)}
	said := strings.Join(every, " ")
	for name, h := range map[string]http.HandlerFunc{
		"message":   answerWith(400, `{"message": "bad `+said+`"}`),
		"fields":    answerWith(400, `{"message": {"title": ["bad `+said+`"]}}`),
		"error":     answerWith(403, `{"error": "insufficient_scope", "error_description": "`+said+`"}`),
		"not JSON":  answerWith(200, token),
		"no accept": answerWith(401, `{"message": "`+said+`"}`),
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://"+url.PathEscape(token)+".example/")
			w.WriteHeader(302)
		},
		"cut off": func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) },
	} {
		c, repo := start(t, h)
		_, listed := c.ListIssues(t.Context(), repo)
		_, created := c.CreateIssue(t.Context(), repo, issue.New{Title: "about " + token})
		_, viewed := c.Viewer(t.Context())
		for _, err := range []error{listed, created, viewed, c.CreateLabel(t.Context(), repo, issue.Label{Name: token})} {
			if err == nil {
				t.Errorf("%s: no error", name)
				continue
			}
			for _, form := range every {
				if text := fmt.Sprintf("%v %+v %#v", err, err, err); strings.Contains(text, form) {
					t.Errorf("%s: the token is in %s", name, text)
				}
			}
		}
		if text := fmt.Sprintf("%+v %#v", c, c); strings.Contains(text, token) {
			t.Errorf("%s: the token is in the printed client", name)
		}
	}
}

func TestTokenNotSentToOtherHost(t *testing.T) {
	calls := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		io.WriteString(w, `[]`)
	}))
	defer other.Close()
	for _, status := range []int{301, 302, 307, 308} {
		c, repo := start(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", other.URL+r.URL.Path)
			w.WriteHeader(status)
		})
		if _, err := c.ListIssues(t.Context(), repo); err == nil {
			t.Errorf("%d: a read was redirected", status)
		}
		if _, err := c.CreateIssue(t.Context(), repo, issue.New{Title: "a"}); err == nil {
			t.Errorf("%d: a write was redirected", status)
		}
		// A project on another server is refused without any call.
		if _, err := c.ListIssues(t.Context(), strings.TrimPrefix(other.URL, "http://")+"/group/project"); !errors.Is(err, gitlab.ErrOtherServer) {
			t.Errorf("another server: %v", err)
		}
	}
	if calls != 0 {
		t.Errorf("%d calls reached the other host", calls)
	}

	// The same server may send a read on, as it does for a project with a new name.
	c, repo := start(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "new") {
			http.Redirect(w, r, "/api/v4/projects/new/issues", http.StatusMovedPermanently)
			return
		}
		io.WriteString(w, `[{"iid": 1}]`)
	})
	if got, err := c.ListIssues(t.Context(), repo); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestAddress(t *testing.T) {
	for base, want := range map[string]string{
		"":                                "gitlab.com",
		"https://GitLab.com/":             "gitlab.com",
		"https://git.example.org:443":     "git.example.org",
		"https://git.example.org:8443":    "git.example.org:8443",
		"https://example.org/tools/lab/":  "example.org/tools/lab",
		"https://gitlab":                  "gitlab:443",
		"http://localhost:8080":           "localhost:8080",
		"http://127.0.0.1":                "127.0.0.1",
		"http://gitlab.com":               "",
		"http://localhost.evil.com":       "",
		"ftp://gitlab.com":                "",
		"gitlab.com":                      "",
		"https://me:canary@gitlab.com":    "",
		"https://gitlab.com?token=canary": "",
		"https://[2001:db8::1]":           "",
	} {
		got, err := gitlab.ServerName(base)
		if got != want || (err == nil) != (want != "") || err != nil && strings.Contains(err.Error(), "canary") {
			t.Errorf("%q: got %q, %v", base, got, err)
		}
		if _, err := gitlab.New(token, gitlab.WithBaseURL(base)); (err == nil) != (want != "") {
			t.Errorf("a client for %q: %v", base, err)
		}
	}
}

func TestPrivateCertificate(t *testing.T) {
	server := httptest.NewUnstartedServer(answerWith(200, `{"id": 5}`))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	dir := t.TempDir()
	good, empty := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "empty.pem")
	for file, data := range map[string][]byte{
		good: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), empty: []byte("no certificate"),
	} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	view := func(base string, options ...gitlab.Option) error {
		c, err := gitlab.New(token, append(options, gitlab.WithBaseURL(base))...)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Viewer(t.Context())
		return err
	}
	if err := view(server.URL); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("without the file: %v", err)
	}
	if err := view(server.URL, gitlab.WithCertificate(good)); err != nil {
		t.Errorf("with the file: %v", err)
	}
	// The file does not turn the check off: the certificate is for example.com and 127.0.0.1, not for localhost.
	if err := view(strings.Replace(server.URL, "127.0.0.1", "localhost", 1), gitlab.WithCertificate(good)); err == nil {
		t.Error("a certificate for another name was accepted")
	}
	for _, file := range []string{empty, filepath.Join(dir, "none.pem")} {
		if err := gitlab.Check("", file); err == nil {
			t.Errorf("%s was accepted", filepath.Base(file))
		}
		if _, err := gitlab.New(token, gitlab.WithCertificate(file)); err == nil {
			t.Errorf("a client with %s was made", filepath.Base(file))
		}
	}
	if err := gitlab.Check("", good); err != nil {
		t.Error(err)
	}
}

func TestGroupsInsideGroups(t *testing.T) {
	for path, escaped := range map[string]string{
		"group/project":                  "group%2Fproject",
		"group/sub/project":              "group%2Fsub%2Fproject",
		"group/sub/deeper/still/project": "group%2Fsub%2Fdeeper%2Fstill%2Fproject",
	} {
		var seen []string
		c, repo := start(t, func(w http.ResponseWriter, r *http.Request) {
			seen = append(seen, r.RequestURI)
			io.WriteString(w, `{"id": 7, "iid": 3, "visibility": "private"}`)
		})
		repo = strings.TrimSuffix(repo, "group/project") + path
		if public, err := c.IsPublic(t.Context(), repo); err != nil || public {
			t.Errorf("%s: %v, %v", path, public, err)
		}
		if _, err := c.GetIssue(t.Context(), repo, 3); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if want := []string{"/api/v4/projects/" + escaped, "/api/v4/projects/" + escaped + "/issues/3"}; !reflect.DeepEqual(seen, want) {
			t.Errorf("%s: called %q, want %q", path, seen, want)
		}
	}

	// Every call, on a server that knows only a project two groups deep, with a label of its group.
	s := gitlabtest.New(t)
	s.GroupLabels = []string{"epic"}
	c, ctx, repo := client(t, s), t.Context(), s.Repo()
	for _, name := range []string{"epic", "other", "other"} { // the last two: created, and there already
		if err := c.CreateLabel(ctx, repo, issue.Label{Name: name, Color: "ff0000"}); err != nil {
			t.Error(err)
		}
	}
	for _, title := range []string{"one", "two"} {
		if made, err := c.CreateIssue(ctx, repo, issue.New{Title: title, Body: "text", Labels: []string{"epic", "other"}}); err != nil ||
			made.State != "open" || made.Body != "text" || len(made.Labels) != 2 || made.URL != fmt.Sprintf("%s/%s/-/issues/%d", s.URL, gitlabtest.Path, made.Number) {
			t.Errorf("created %+v, %v", made, err)
		}
	}
	for range 2 { // a link that is there already is no error
		if err := c.AddSubIssue(ctx, repo, 1, 2); err != nil {
			t.Error(err)
		}
		if err := c.AddBlockedBy(ctx, repo, 2, 1); err != nil {
			t.Error(err)
		}
	}
	// The issue 1 of another project is linked too, and is not the issue 1 of this one.
	if got, err := c.ListSubIssues(ctx, repo, 1); err != nil || len(got) != 1 || got[0].Number != 2 || got[0].ID != 2 {
		t.Errorf("links of 1: %+v, %v", got, err)
	}
	text := "new"
	if got, err := c.EditIssue(ctx, repo, 2, issue.Change{Title: &text, Body: &text}); err != nil || got.Title != "new" || s.Issues[1].Body != "new" {
		t.Errorf("edited %+v, %v", got, err)
	}

	// None of these names a project, and none may reach the server.
	s.Calls = 0
	host := strings.TrimSuffix(repo, "/"+gitlabtest.Path)
	for _, bad := range []string{"", "octo/shop", host + "/project", host + "/group/..", host + "/group/%2e%2e", host + "/group/project?x", "gitlab.com/group/project"} {
		if _, err := c.ListIssues(ctx, bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if s.Calls != 0 {
		t.Errorf("%d calls", s.Calls)
	}
}

func TestIsPublic(t *testing.T) {
	for body, want := range map[string]string{
		`{"id": 1, "visibility": "public"}`:   "true",
		`{"id": 1, "visibility": "internal"}`: "false",
		`{"id": 1, "visibility": "private"}`:  "false",
		`{"id": 1}`:                           "error",
		`{"id": 1, "visibility": "secret"}`:   "error",
	} {
		c, repo := start(t, answerWith(200, body))
		public, err := c.IsPublic(t.Context(), repo)
		if got := fmt.Sprint(public); err != nil && want != "error" || err == nil && got != want {
			t.Errorf("%s: got %s, %v", body, got, err)
		}
	}
	c, repo := start(t, answerWith(404, `{"message":"404 Project Not Found"}`))
	if _, err := c.IsPublic(t.Context(), repo); !errors.Is(err, gitlab.ErrNoRepo) {
		t.Errorf("got %v, want ErrNoRepo", err)
	}
}

func TestListIssuesFollowsPages(t *testing.T) {
	for _, header := range []bool{true, false} {
		for _, total := range []int{0, 99, 100, 250} {
			calls := 0
			c, repo := start(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if got := r.URL.Query().Get("page"); got != fmt.Sprint(calls) {
					t.Errorf("call %d asks for page %s", calls, got)
				}
				var items []string
				for i := (calls-1)*100 + 1; i <= min(calls*100, total); i++ {
					items = append(items, fmt.Sprintf(`{"iid": %d, "description": null, "closed_at": null, "state": "closed"}`, i))
				}
				if header {
					next := ""
					if calls*100 < total {
						next = fmt.Sprint(calls + 1)
					}
					w.Header().Set("X-Next-Page", next)
				}
				io.WriteString(w, "["+strings.Join(items, ",")+"]")
			})
			got, err := c.ListIssues(t.Context(), repo)
			if err != nil || len(got) != total || total > 0 && (got[total-1].Number != total || got[0].State != "closed") {
				t.Errorf("header %v, total %d: %d issues, %v", header, total, len(got), err)
			}
		}
	}
}

func TestErrors(t *testing.T) {
	create := func(c *gitlab.Client, ctx context.Context, repo string) error {
		_, err := c.CreateIssue(ctx, repo, issue.New{Title: "a"})
		return err
	}
	for _, tt := range []struct {
		status  int
		body    string
		is      error
		unknown bool
		text    string
	}{
		{400, `{"message":{"title":["is too long"]}}`, nil, false, "title is too long"},
		{401, `{"message":"401 Unauthorized"}`, gitlab.ErrToken, false, "IDEAMILL_GITLAB_TOKEN"},
		{403, `{"error":"insufficient_scope","error_description":"needs api"}`, nil, false, "needs api"},
		{500, `<html>`, nil, true, "whether GitLab carried"},
		{201, `<html>`, nil, true, "cannot read"},
		{201, `{}`, nil, true, "no number"},
		{302, ``, nil, true, "not followed"},
	} {
		c, repo := start(t, answerWith(tt.status, tt.body))
		err := create(c, t.Context(), repo)
		if err == nil || tt.is != nil && !errors.Is(err, tt.is) || errors.Is(err, gitlab.ErrOutcomeUnknown) != tt.unknown || !strings.Contains(err.Error(), tt.text) {
			t.Errorf("%d %s: got %v", tt.status, tt.body, err)
		}
	}
	// 400 is no success for a label unless it is there.
	c, repo := start(t, answerWith(400, `{"message":{"color":["is invalid"]}}`))
	if err := c.CreateLabel(t.Context(), repo, issue.Label{Name: "a"}); err == nil {
		t.Error("a refused label is no error")
	}
	c, repo = start(t, func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // only then the server sees that the client left
		<-r.Context().Done()
	}, gitlab.WithTimeout(20*time.Millisecond))
	if err := create(c, t.Context(), repo); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, gitlab.ErrOutcomeUnknown) {
		t.Errorf("a slow server: %v", err)
	}
}
