package jira_test

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/tracker/issue"
	"github.com/itumor/ideamill/internal/tracker/jira"
	"github.com/itumor/ideamill/internal/tracker/jira/jiratest"
)

// both runs a test for Cloud and for Data Center.
func both(t *testing.T, test func(t *testing.T, cloud bool)) {
	for _, cloud := range []bool{true, false} {
		name := "data-center"
		if cloud {
			name = "cloud"
		}
		t.Run(name, func(t *testing.T) { test(t, cloud) })
	}
}

func client(t *testing.T, s *jiratest.Server) *jira.Client {
	t.Helper()
	c, err := jira.New(s.Token, jira.WithBaseURL(s.URL), jira.WithWritePause(0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func tokenOf(cloud bool) string {
	if cloud {
		return "fake:fake/+"
	}
	return "fake/+"
}

// start returns a client for a server that answers with h after it said what it is, and the name of a project there.
func start(t *testing.T, cloud bool, h http.HandlerFunc, options ...jira.Option) (*jira.Client, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/serverInfo") {
			io.WriteString(w, map[bool]string{true: `{"deploymentType":"Cloud"}`, false: `{"deploymentType":"Server"}`}[cloud])
			return
		}
		h(w, r)
	}))
	t.Cleanup(server.Close)
	c, err := jira.New(tokenOf(cloud), append([]jira.Option{jira.WithBaseURL(server.URL), jira.WithWritePause(0)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c, "jira:" + strings.TrimPrefix(server.URL, "http://") + "/SHOP"
}

func answerWith(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func make2(t *testing.T, c *jira.Client, repo string) {
	t.Helper()
	for _, title := range []string{"one", "two"} {
		if _, err := c.CreateIssue(t.Context(), repo, issue.New{Title: title, Body: "text"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBlocksDirection(t *testing.T) {
	both(t, func(t *testing.T, cloud bool) {
		s := jiratest.New(t, cloud)
		c, repo := client(t, s), s.Repo()
		make2(t, c, repo)
		if err := c.AddBlockedBy(t.Context(), repo, 2, 1); err != nil { // 2 waits for 1
			t.Fatal(err)
		}
		if want := [][2]int{{1, 2}}; !reflect.DeepEqual(s.Links, want) { // 1 blocks 2
			t.Errorf("links %v, want %v", s.Links, want)
		}
		if got, err := c.ListBlockedBy(t.Context(), repo, 2); err != nil || len(got) != 1 || got[0].ID != 1 {
			t.Errorf("2 waits for %+v, %v", got, err)
		}
		if got, err := c.ListBlockedBy(t.Context(), repo, 1); err != nil || len(got) != 0 {
			t.Errorf("1 waits for %+v, %v", got, err)
		}

		// The words of the call itself, whatever the stand-in makes of them.
		var sent string
		c, repo = start(t, cloud, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			sent = r.Method + " " + r.URL.Path + " " + string(body)
			w.WriteHeader(http.StatusCreated)
		})
		if err := c.AddBlockedBy(t.Context(), repo, 2, 1); err != nil {
			t.Fatal(err)
		}
		version := map[bool]string{true: "3", false: "2"}[cloud]
		if want := `POST /rest/api/` + version + `/issueLink {"inwardIssue":{"key":"SHOP-1"},"outwardIssue":{"key":"SHOP-2"},"type":{"name":"Blocks"}}`; sent != want {
			t.Errorf("sent %s\nwant %s", sent, want)
		}

		s.NoBlocks = true
		var e *jira.Error
		if err := client(t, s).AddBlockedBy(t.Context(), s.Repo(), 1, 2); !errors.As(err, &e) || e.Status != http.StatusUnprocessableEntity {
			t.Errorf("without links of that type: %v", err)
		}
	})
}

func TestIssues(t *testing.T) {
	both(t, func(t *testing.T, cloud bool) {
		s := jiratest.New(t, cloud)
		c, ctx, repo := client(t, s), t.Context(), s.Repo()
		body := "## Goal\n\na *b*\n\n<!-- ideamill:1:a -->"
		for i, in := range []issue.New{{Title: "epic", Body: body, Labels: []string{"ideamill-epic"}, Epic: true}, {Title: "ticket", Body: body, Labels: []string{"ideamill-ticket"}}} {
			made, err := c.CreateIssue(ctx, repo, in)
			if err != nil || made.Number != i+1 || made.URL != fmt.Sprintf("%s/browse/SHOP-%d", s.URL, i+1) {
				t.Fatalf("created %+v, %v", made, err)
			}
			if s.Issues[i].Type != map[bool]string{true: "Epic", false: "Task"}[in.Epic] || strings.Contains(s.Issues[i].Text(), "ideamill:1") {
				t.Errorf("stored %+v", s.Issues[i])
			}
		}
		if s.Issues[0].EpicName != map[bool]string{true: "", false: "epic"}[cloud] {
			t.Errorf("the name of the epic is %q", s.Issues[0].EpicName)
		}
		viewer, err := c.Viewer(ctx)
		if err != nil {
			t.Fatal(err)
		}
		one, err := c.GetIssue(ctx, repo, 2)
		if err != nil || one.Hash != issue.TextHash("ticket", body) || one.Mark != "<!-- ideamill:1:a -->" || one.User.ID != viewer.ID || one.State != "open" || !strings.HasPrefix(one.Body, "## Goal\n") {
			t.Errorf("read %+v, %v", one, err)
		}
		s.Issues[1].Title = "by hand"
		if one, err = c.GetIssue(ctx, repo, 2); err != nil || one.Hash == issue.TextHash("ticket", body) || one.Mark == "" {
			t.Errorf("after an edit %+v, %v", one, err)
		}
		title, text := "new", "text"
		if _, err := c.EditIssue(ctx, repo, 2, issue.Change{Title: &title, Body: &text}); err != nil || s.Issues[1].Title != "new" {
			t.Errorf("changed %+v, %v", s.Issues[1], err)
		}
		s.Issues[1].Status = "done"
		if one, err = c.GetIssue(ctx, repo, 2); err != nil || one.State != "closed" || one.Hash != issue.TextHash(title, text) {
			t.Errorf("read %+v, %v", one, err)
		}
		closed := "closed"
		writes := len(s.Writes)
		if _, err := c.EditIssue(ctx, repo, 2, issue.Change{Title: &title, Body: &text, State: &closed}); err == nil || len(s.Writes) != writes {
			t.Errorf("the status was changed: %v", err)
		}

		for range 2 { // a link that is there already is no error
			if err := c.AddSubIssue(ctx, repo, 1, 2); err != nil {
				t.Error(err)
			}
		}
		if got, err := c.ListSubIssues(ctx, repo, 1); err != nil || len(got) != 1 || got[0].Number != 2 {
			t.Errorf("below the epic: %+v, %v", got, err)
		}
		// Jira would move an issue that a person put below another epic.
		if _, err := c.CreateIssue(ctx, repo, issue.New{Title: "other", Epic: true}); err != nil {
			t.Fatal(err)
		}
		var e *jira.Error
		if err := c.AddSubIssue(ctx, repo, 3, 2); !errors.As(err, &e) || e.Status != http.StatusUnprocessableEntity || s.Issues[1].Epic != "SHOP-1" {
			t.Errorf("a second epic: %v, %+v", err, s.Issues[1])
		}
	})
}

// The search can lag behind, or leave the properties out.
func TestListIssuesFindsAll(t *testing.T) {
	both(t, func(t *testing.T, cloud bool) {
		for _, late := range []int{0, 1, 4} {
			s := jiratest.New(t, cloud)
			c, repo := client(t, s), s.Repo()
			for i := range 6 {
				in := issue.New{Title: fmt.Sprint(i + 1), Body: "a\n<!-- m -->", Labels: []string{"ideamill-ticket"}}
				if _, err := c.CreateIssue(t.Context(), repo, in); err != nil {
					t.Fatal(err)
				}
			}
			s.Issues = append(s.Issues[:4], s.Issues[5]) // SHOP-5 is gone
			s.Late = late
			got, err := client(t, s).ListIssues(t.Context(), repo)
			if err != nil || len(got) != 5 {
				t.Fatalf("late %d: %d issues, %v", late, len(got), err)
			}
			for _, one := range got {
				if one.Mark != "<!-- m -->" || one.Hash != issue.TextHash(one.Title, "a\n<!-- m -->") {
					t.Errorf("late %d: %+v", late, one)
				}
			}
		}
	})
}

func TestFields(t *testing.T) {
	both(t, func(t *testing.T, cloud bool) {
		s := jiratest.New(t, cloud)
		s.Required = []jiratest.Field{
			{Type: "Epic", ID: "customfield_1", Name: "Cost centre"}, {Type: "Task", ID: "customfield_2", Name: "Team"},
			{Type: "Task", ID: "customfield_3", Name: "Colour", Default: true},
		}
		_, err := client(t, s).ListIssues(t.Context(), s.Repo())
		var missing *issue.FieldsError
		if !errors.As(err, &missing) || !reflect.DeepEqual(missing.Fields, []string{`"Cost centre" is required for the type "Epic"`, `"Team" is required for the type "Task"`}) {
			t.Errorf("got %v", err)
		}
	})
}

func TestIsPublic(t *testing.T) {
	both(t, func(t *testing.T, cloud bool) {
		s := jiratest.New(t, cloud)
		for _, public := range []bool{true, false} {
			s.Public = public
			if got, err := client(t, s).IsPublic(t.Context(), s.Repo()); err != nil || got != public {
				t.Errorf("public %v: %v, %v", public, got, err)
			}
		}
		if _, err := client(t, s).IsPublic(t.Context(), strings.TrimSuffix(s.Repo(), "SHOP")+"NONE"); !errors.Is(err, jira.ErrNoRepo) {
			t.Errorf("got %v, want ErrNoRepo", err)
		}
		// Without the token a server can also show a page, or send the call to one.
		for _, h := range []http.HandlerFunc{answerWith(200, "<html>Log in"), answerWith(302, ""), answerWith(401, "")} {
			c, repo := start(t, cloud, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					answerWith(200, `{"key": "SHOP"}`)(w, r)
					return
				}
				h(w, r)
			})
			if public, err := c.IsPublic(t.Context(), repo); err != nil || public {
				t.Errorf("got %v, %v", public, err)
			}
		}
	})
}

func TestTokenStaysWithServer(t *testing.T) {
	both(t, func(t *testing.T, cloud bool) {
		token := tokenOf(cloud)
		calls := 0
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			io.WriteString(w, `{}`)
		}))
		defer other.Close()
		for _, status := range []int{301, 302, 307, 308} {
			var sent []string
			c, repo := start(t, cloud, func(w http.ResponseWriter, r *http.Request) {
				sent = append(sent, r.Header.Get("Authorization"))
				w.Header().Set("Location", other.URL+r.URL.Path)
				w.WriteHeader(status)
			})
			_, viewed := c.Viewer(t.Context())
			_, listed := c.ListIssues(t.Context(), repo)
			linked := c.AddBlockedBy(t.Context(), repo, 2, 1)
			if viewed == nil || listed == nil || linked == nil {
				t.Errorf("%d: redirected: %v, %v, %v", status, viewed, listed, linked)
			}
			want := "Bearer " + token
			if cloud {
				want = "Basic " + base64.StdEncoding.EncodeToString([]byte(token))
			}
			for _, got := range sent {
				if got != want {
					t.Errorf("sent %q, want %q", got, want)
				}
			}
			// A project on another server is refused without any call.
			if _, err := c.ListIssues(t.Context(), "jira:"+strings.TrimPrefix(other.URL, "http://")+"/SHOP"); !errors.Is(err, jira.ErrOtherServer) {
				t.Errorf("another server: %v", err)
			}
		}
		if calls != 0 {
			t.Errorf("%d calls reached the other host", calls)
		}

		// No form of the token is in an error or in a printed client.
		forms := []string{token, "fake/+", "fake%2F%2B", "fake%2F+", base64.StdEncoding.EncodeToString([]byte(token))}
		said := strings.Join(forms, " ")
		for _, h := range []http.HandlerFunc{
			answerWith(400, `{"errorMessages": ["`+said+`"], "errors": {"a": "`+said+`"}}`), answerWith(401, `{"errorMessages": ["`+said+`"]}`), answerWith(200, said),
		} {
			c, repo := start(t, cloud, h)
			_, viewed := c.Viewer(t.Context())
			_, public := c.IsPublic(t.Context(), repo)
			for _, err := range []error{viewed, public, c.CreateLabel(t.Context(), repo, issue.Label{Name: "a " + said})} {
				if err == nil {
					t.Error("no error")
					continue
				}
				for _, form := range forms {
					if text := fmt.Sprintf("%v %+v %#v %+v", err, err, err, c); strings.Contains(text, form) {
						t.Errorf("the token is in %s", text)
					}
				}
			}
		}
	})
}

func TestTokenFromEnvironment(t *testing.T) {
	for token, good := range map[string]bool{
		"": false, "  ": false, "fake words": false, ":fake": false, "fake:": false, "fake": true, " fake:fake\n": true,
	} {
		t.Setenv("IDEAMILL_JIRA_TOKEN", token)
		_, err := jira.NewFromEnv(jira.WithBaseURL("https://example.atlassian.net"))
		if (err == nil) != good || err != nil && (!strings.Contains(err.Error(), "IDEAMILL_JIRA_TOKEN") || strings.Contains(err.Error(), "fake")) {
			t.Errorf("%q: %v", token, err)
		}
	}
}

func TestPrivateCertificate(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"deploymentType": "Server", "key": "JIRAUSER1"}`)
	}))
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
	view := func(base string, options ...jira.Option) error {
		c, err := jira.New("fake", append(options, jira.WithBaseURL(base))...)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Viewer(t.Context())
		return err
	}
	t.Run("trusted", func(t *testing.T) {
		if err := view(server.URL, jira.WithCertificate(good)); err != nil {
			t.Error(err)
		}
		if err := jira.Check(server.URL, good); err != nil {
			t.Error(err)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		if err := view(server.URL); err == nil || !strings.Contains(err.Error(), "certificate") {
			t.Errorf("without the file: %v", err)
		}
		// The file does not turn the check off: the certificate is for example.com and 127.0.0.1, not for localhost.
		if err := view(strings.Replace(server.URL, "127.0.0.1", "localhost", 1), jira.WithCertificate(good)); err == nil {
			t.Error("a certificate for another name was accepted")
		}
		for _, file := range []string{empty, filepath.Join(dir, "none.pem")} {
			if err := jira.Check("", file); err == nil {
				t.Errorf("%s was accepted", filepath.Base(file))
			}
			if _, err := jira.New("fake", jira.WithBaseURL(server.URL), jira.WithCertificate(file)); err == nil {
				t.Errorf("a client with %s was made", filepath.Base(file))
			}
		}
	})
}

func TestAddress(t *testing.T) {
	for base, want := range map[string]string{
		"https://Example.atlassian.net/":  "jira:example.atlassian.net",
		"https://jira.example.org:443":    "jira:jira.example.org",
		"https://jira.example.org:8443":   "jira:jira.example.org:8443",
		"https://example.org/tools/jira/": "jira:example.org/tools/jira",
		"https://jira":                    "jira:jira:443",
		"http://localhost:8080":           "jira:localhost:8080",
		"":                                "",
		"http://jira.example.org":         "",
		"example.atlassian.net":           "",
		"https://fake@example.org":        "",
		"https://example.org?t=fake":      "",
	} {
		got, err := jira.ServerName(base)
		if got != want || (err == nil) != (want != "") || err != nil && strings.Contains(err.Error(), "fake") {
			t.Errorf("%q: got %q, %v", base, got, err)
		}
	}
	if err := jira.Check("", ""); err != nil {
		t.Errorf("without Jira: %v", err)
	}
}

func TestErrors(t *testing.T) {
	for _, tt := range []struct {
		status  int
		body    string
		is      error
		unknown bool
		text    string
	}{
		{400, `{"errorMessages":[],"errors":{"summary":"is too long"}}`, nil, false, "summary: is too long"},
		{401, ``, jira.ErrToken, false, "email:token"},
		{403, `{"errorMessages":["not you"]}`, nil, false, "not you"},
		{500, `<html>`, nil, true, "whether Jira carried"},
		{302, ``, nil, true, "not followed"},
	} {
		c, repo := start(t, true, answerWith(tt.status, tt.body))
		title := "a"
		_, err := c.EditIssue(t.Context(), repo, 1, issue.Change{Title: &title, Body: &title})
		if err == nil || tt.is != nil && !errors.Is(err, tt.is) || errors.Is(err, jira.ErrOutcomeUnknown) != tt.unknown || !strings.Contains(err.Error(), tt.text) {
			t.Errorf("%d %s: got %v", tt.status, tt.body, err)
		}
	}
	c, repo := start(t, false, func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // only then the server sees that the client left
		<-r.Context().Done()
	}, jira.WithTimeout(500*time.Millisecond))
	if err := c.AddBlockedBy(t.Context(), repo, 2, 1); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, jira.ErrOutcomeUnknown) {
		t.Errorf("a slow server: %v", err)
	}
	// A moved issue is not the one that was asked for.
	c, repo = start(t, true, answerWith(200, `{"key": "NEW-7", "fields": {}}`))
	if _, err := c.GetIssue(t.Context(), repo, 1); err == nil || !strings.Contains(err.Error(), "NEW-7") {
		t.Errorf("a moved issue: %v", err)
	}
}
