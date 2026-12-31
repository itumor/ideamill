package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testToken = "fake"
	testRepo  = "octo/demo"
)

// clock stands still until somebody sleeps, and remembers every sleep.
type clock struct {
	mu     sync.Mutex
	time   time.Time
	sleeps []time.Duration
}

func (k *clock) now() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.time
}

func (k *clock) sleep(ctx context.Context, d time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.time = k.time.Add(d)
	k.sleeps = append(k.sleeps, d)
	return ctx.Err()
}

func start(t *testing.T, h http.HandlerFunc, options ...Option) (*Client, *clock) {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	c, err := New(testToken, append([]Option{WithBaseURL(server.URL), WithWritePause(0)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	k := &clock{time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	c.now, c.sleep = k.now, k.sleep
	return c, k
}

func issuesJSON(from, count int) string {
	items := make([]string, count)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":%d,"number":%d}`, 1000+from+i, from+i)
	}
	return "[" + strings.Join(items, ",") + "]"
}

func answerWith(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func TestListIssuesFollowsPages(t *testing.T) {
	for _, test := range []struct{ total, calls int }{{0, 1}, {99, 1}, {100, 2}, {250, 3}} {
		var calls int
		c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			q := r.URL.Query()
			if q.Get("state") != "all" || q.Get("per_page") != "100" || q.Get("page") != fmt.Sprint(calls) {
				t.Errorf("call %d has the query %s", calls, r.URL.RawQuery)
			}
			from := (calls - 1) * 100
			io.WriteString(w, issuesJSON(from+1, min(100, test.total-from)))
		})
		issues, err := c.ListIssues(t.Context(), testRepo)
		if err != nil {
			t.Fatal(err)
		}
		if len(issues) != test.total || calls != test.calls {
			t.Errorf("total %d: got %d issues with %d calls, want %d calls", test.total, len(issues), calls, test.calls)
		}
		for i, issue := range issues {
			if issue.Number != i+1 {
				t.Fatalf("issue %d has the number %d", i, issue.Number)
			}
		}
	}
}

// The first page is full only when pull requests count, so a client that filters too early stops there.
func TestListIssuesSkipsPullRequests(t *testing.T) {
	c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			io.WriteString(w, strings.Replace(issuesJSON(1, 100), `"number":2}`, `"number":2,"pull_request":{}}`, 1))
			return
		}
		io.WriteString(w, `[{"id":1101,"number":101,"pull_request":{"html_url":"x"}},{"id":1102,"number":102}]`)
	})
	issues, err := c.ListIssues(t.Context(), testRepo)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 100 || issues[1].Number != 3 || issues[99].Number != 102 {
		t.Fatalf("got %d issues", len(issues))
	}
}

func TestCreateLabelAlreadyExists(t *testing.T) {
	for _, test := range []struct {
		code string
		ok   bool
	}{{"already_exists", true}, {"invalid", false}} {
		c, _ := start(t, answerWith(422, `{"message":"Validation Failed","errors":[{"resource":"Label","code":"`+test.code+`","field":"name"}]}`))
		err := c.CreateLabel(t.Context(), testRepo, Label{Name: "bug", Color: "ff0000"})
		if (err == nil) != test.ok {
			t.Errorf("%s: %v", test.code, err)
		}
	}
}

const secondaryLimit = `{"message":"You have exceeded a secondary rate limit. Please wait a few minutes before you try again."}`

func TestLimitWithRetryAfter(t *testing.T) {
	date := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, test := range []struct {
		name   string
		status int
		header map[string]string
		body   string
		wait   time.Duration
	}{
		{"seconds, 429", 429, map[string]string{"Retry-After": "7"}, "", 7 * time.Second},
		{"seconds, 403", 403, map[string]string{"Retry-After": "60"}, "", time.Minute},
		{"zero", 429, map[string]string{"Retry-After": "0"}, "", time.Second},
		{"date", 429, map[string]string{"Retry-After": date.Add(9 * time.Second).Format(http.TimeFormat)}, "", 9 * time.Second},
		{"reset", 403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": fmt.Sprint(date.Unix() + 11)}, "", 11 * time.Second},
		{"nothing said", 403, map[string]string{"X-RateLimit-Remaining": "0"}, "", time.Minute},
		{"429 without headers", 429, nil, "", time.Minute},
		{"secondary, 403", 403, map[string]string{"X-RateLimit-Remaining": "4000", "X-RateLimit-Reset": "1"}, secondaryLimit, time.Minute},
		{"secondary, 429", 429, map[string]string{"X-RateLimit-Remaining": "4000"}, secondaryLimit, time.Minute},
	} {
		t.Run(test.name, func(t *testing.T) {
			var bodies []string
			c, k := start(t, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				bodies = append(bodies, string(body))
				if len(bodies) == 1 {
					for name, value := range test.header {
						w.Header().Set(name, value)
					}
					w.WriteHeader(test.status)
					io.WriteString(w, test.body)
					return
				}
				w.WriteHeader(201)
				io.WriteString(w, `{"id":10,"number":1}`)
			})
			if _, err := c.CreateIssue(t.Context(), testRepo, NewIssue{Title: "a"}); err != nil {
				t.Fatal(err)
			}
			if len(bodies) != 2 || bodies[0] != bodies[1] || bodies[0] == "" {
				t.Errorf("bodies %q", bodies)
			}
			if !reflect.DeepEqual(k.sleeps, []time.Duration{test.wait}) {
				t.Errorf("slept %v, want %v", k.sleeps, test.wait)
			}
		})
	}
}

func TestLimitWaitIsCapped(t *testing.T) {
	for _, test := range []struct {
		after string
		calls int
		slept time.Duration
	}{
		{"61", 1, 0},
		{"99999999999999999999999", 1, 0},
		{"25", 3, 50 * time.Second},
		{"0", 61, time.Minute},
	} {
		var calls int
		c, k := start(t, func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Retry-After", test.after)
			w.WriteHeader(429)
		})
		err := c.AddLabels(t.Context(), testRepo, 1, []string{"bug"})
		if !errors.Is(err, ErrLimit) || errors.Is(err, ErrOutcomeUnknown) || !strings.Contains(err.Error(), "limit") {
			t.Errorf("%s: error %v", test.after, err)
		}
		var slept time.Duration
		for _, d := range k.sleeps {
			slept += d
		}
		if calls != test.calls || slept != test.slept {
			t.Errorf("%s: %d calls, slept %v", test.after, calls, slept)
		}
	}

	// The secondary limit without a header is still a limit after the one wait that fits.
	c, k := start(t, answerWith(403, secondaryLimit))
	if _, err := c.ListIssues(t.Context(), testRepo); !errors.Is(err, ErrLimit) || !reflect.DeepEqual(k.sleeps, []time.Duration{time.Minute}) {
		t.Errorf("secondary limit: error %v, slept %v", err, k.sleeps)
	}

	// A date so far away that the wait is the largest time.Duration, after a short wait.
	var calls int
	c, k = start(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		after := "1"
		if calls > 1 {
			after = "Fri, 31 Dec 9999 23:59:59 GMT"
		}
		w.Header().Set("Retry-After", after)
		w.WriteHeader(429)
	})
	if err := c.AddLabels(t.Context(), testRepo, 1, []string{"bug"}); !errors.Is(err, ErrLimit) || calls != 2 ||
		!reflect.DeepEqual(k.sleeps, []time.Duration{time.Second}) {
		t.Errorf("far date: error %v, %d calls, slept %v", err, calls, k.sleeps)
	}

	// A 403 that says nothing of a limit is a missing permission.
	calls = 0
	c, k = start(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("X-RateLimit-Remaining", "4000")
		w.WriteHeader(403)
		io.WriteString(w, `{"message":"Resource not accessible by personal access token"}`)
	})
	if _, err := c.ListIssues(t.Context(), testRepo); err == nil || errors.Is(err, ErrLimit) || calls != 1 || len(k.sleeps) != 0 {
		t.Errorf("403: error %v, %d calls, slept %v", err, calls, k.sleeps)
	}
}

func TestWrongToken(t *testing.T) {
	var calls int
	c, _ := start(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(401)
		io.WriteString(w, `{"message":"Bad credentials"}`)
	})
	_, err := c.ListIssues(t.Context(), testRepo)
	var e *Error
	if !errors.Is(err, ErrToken) || !errors.As(err, &e) || e.Status != 401 || calls != 1 {
		t.Fatalf("error %v after %d calls", err, calls)
	}
	if !strings.Contains(err.Error(), TokenVariable) || strings.Contains(err.Error(), testToken) {
		t.Errorf("error %v", err)
	}
}

func TestServerHangs(t *testing.T) {
	for _, started := range []bool{false, true} {
		release := make(chan struct{})
		c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
			if started {
				io.WriteString(w, "[")
				w.(http.Flusher).Flush()
			}
			<-release
		}, WithTimeout(50*time.Millisecond))
		_, err := c.ListIssues(t.Context(), testRepo)
		close(release)
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "did not answer within 50ms") {
			t.Errorf("started %v: error %v", started, err)
		}
	}

	// The context of the caller ends a call too.
	ctx, cancel := context.WithCancel(t.Context())
	release := make(chan struct{})
	c, _ := start(t, func(http.ResponseWriter, *http.Request) { cancel(); <-release })
	_, err := c.ListIssues(ctx, testRepo)
	close(release)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: error %v", err)
	}
}

// checkNoToken looks at everything a caller could print.
func checkNoToken(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error", name)
		return
	}
	encoded, _ := json.Marshal(err)
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v %#v", err, err), string(encoded)} {
		if strings.Contains(text, testToken) {
			t.Errorf("%s: the token is in %s", name, text)
		}
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, inner := range many.Unwrap() {
			checkNoToken(t, name, inner)
		}
	}
}

// The server sends the token back in every place that it controls.
func TestTokenNotInErrorsOrLogs(t *testing.T) {
	var logged bytes.Buffer
	oldLog, oldSlog := log.Writer(), slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(&logged)
	t.Cleanup(func() { slog.SetDefault(oldSlog); log.SetOutput(oldLog) })

	echo := `{"message":"no ` + testToken + `","errors":["` + testToken + `",{"code":"` + testToken + `","message":"` + testToken + `"}]}`
	handlers := map[string]http.HandlerFunc{
		"not JSON": answerWith(200, testToken),
		"broken": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			io.WriteString(w, testToken)
		},
		"not HTTP": func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			io.WriteString(conn, testToken+" "+testToken+"\r\n\r\n")
			conn.Close()
		},
		"limit": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "100")
			w.WriteHeader(429)
			io.WriteString(w, echo)
		},
	}
	for _, status := range []int{400, 401, 403, 404, 422, 500, 503} {
		handlers[fmt.Sprint(status)] = answerWith(status, echo)
	}
	for _, location := range []string{"https://" + testToken + ".example/" + testToken, "http://%zz" + testToken} {
		handlers["redirect to "+location[:8]] = func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", location)
			w.WriteHeader(302)
		}
	}
	for name, h := range handlers {
		c, _ := start(t, h)
		_, err := c.ListIssues(t.Context(), testRepo)
		checkNoToken(t, name+", read", err)
		_, err = c.CreateIssue(t.Context(), testRepo, NewIssue{Title: "a"})
		checkNoToken(t, name+", write", err)
		if text := fmt.Sprintf("%v %+v %#v", c, c, *c); strings.Contains(text, testToken) {
			t.Error("the token is in a printed client")
		}
	}

	c, _ := start(t, answerWith(200, ""))
	_, err := c.ReadFile(t.Context(), testToken, testToken)
	checkNoToken(t, "wrong repo", err)
	_, err = New(testToken + "\n" + testToken)
	checkNoToken(t, "token with a line break", err)
	_, err = New(testToken, WithBaseURL("https://"+testToken+"@api.github.com"))
	checkNoToken(t, "token in the address", err)

	if strings.Contains(logged.String(), testToken) {
		t.Errorf("the token is in the log: %s", logged.String())
	}
}

func TestTokenNotSentToOtherHostOnRedirect(t *testing.T) {
	var foreign atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		foreign.Add(1)
		io.WriteString(w, "[]")
	}))
	defer other.Close()
	_, otherPort, _ := strings.Cut(strings.TrimPrefix(other.URL, "http://"), ":")

	for _, status := range []int{301, 302, 303, 307, 308} {
		// Another port of the same address, and another name for it.
		for _, target := range []string{other.URL, "http://localhost:" + otherPort} {
			var calls int
			c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				http.Redirect(w, r, target+"/x", status)
			})
			if _, err := c.ListIssues(t.Context(), testRepo); err == nil {
				t.Errorf("%d to %s: a read has no error", status, target)
			}
			if err := c.AddLabels(t.Context(), testRepo, 1, []string{"bug"}); err == nil {
				t.Errorf("%d to %s: a write has no error", status, target)
			}
			if calls != 2 {
				t.Errorf("%d to %s: %d calls", status, target, calls)
			}
		}

		// On the same host a read goes on, a write does not.
		var moved int
		c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/moved" {
				http.Redirect(w, r, "/moved", status)
				return
			}
			moved++
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				t.Error("no token on the same host")
			}
			io.WriteString(w, "[]")
		})
		if _, err := c.ListIssues(t.Context(), testRepo); err != nil || moved != 1 {
			t.Errorf("%d on the same host: error %v, %d calls", status, err, moved)
		}
		if err := c.AddLabels(t.Context(), testRepo, 1, []string{"bug"}); err == nil || moved != 1 {
			t.Errorf("%d on the same host: a write went on, error %v", status, err)
		}
	}
	if n := foreign.Load(); n != 0 {
		t.Errorf("the other host got %d calls", n)
	}

	// A redirect that never ends does end.
	c, _ := start(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again", 302) })
	if _, err := c.ListIssues(t.Context(), testRepo); err == nil {
		t.Error("an endless redirect has no error")
	}
}

func TestWriteNotRepeatedWhenOutcomeUnknown(t *testing.T) {
	release := make(chan struct{})
	hangUp := func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}
	for name, h := range map[string]http.HandlerFunc{
		"500":     answerWith(500, ""),
		"502":     answerWith(502, "<html>"),
		"503":     func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Retry-After", "1"); w.WriteHeader(503) },
		"hang up": hangUp,
		"hangs":   func(http.ResponseWriter, *http.Request) { <-release },
	} {
		var writes atomic.Int32
		c, k := start(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				io.WriteString(w, "[]")
				return
			}
			writes.Add(1)
			io.Copy(io.Discard, r.Body)
			h(w, r)
		}, WithTimeout(200*time.Millisecond))
		title := "b"
		for i, write := range []func() error{
			func() error { _, err := c.CreateIssue(t.Context(), testRepo, NewIssue{Title: "a"}); return err },
			func() error {
				_, err := c.EditIssue(t.Context(), testRepo, 1, IssueChange{Title: &title})
				return err
			},
			func() error { return c.CreateLabel(t.Context(), testRepo, Label{Name: "bug"}) },
			func() error { return c.AddSubIssue(t.Context(), testRepo, 1, 1002) },
		} {
			// The read leaves an open connection, which net/http likes to replace silently.
			if _, err := c.ListIssues(t.Context(), testRepo); err != nil {
				t.Fatal(err)
			}
			writes.Store(0)
			err := write()
			if !errors.Is(err, ErrOutcomeUnknown) || !strings.Contains(err.Error(), "not known whether") {
				t.Errorf("%s, write %d: error %v", name, i, err)
			}
			if n := writes.Load(); n != 1 {
				t.Errorf("%s, write %d: sent %d times", name, i, n)
			}
		}
		if len(k.sleeps) != 0 {
			t.Errorf("%s: slept %v", name, k.sleeps)
		}
	}
	close(release)

	// The write worked, but its answer is lost.
	c, _ := start(t, answerWith(201, `{"id":`))
	if _, err := c.CreateIssue(t.Context(), testRepo, NewIssue{Title: "a"}); !errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("broken answer: error %v", err)
	}

	// In these cases the outcome is known: nothing happened.
	c, _ = start(t, answerWith(422, "{}"))
	if _, err := c.CreateIssue(t.Context(), testRepo, NewIssue{Title: "a"}); err == nil || errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("422: error %v", err)
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	c, err := New(testToken, WithBaseURL(closed.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateIssue(t.Context(), testRepo, NewIssue{Title: "a"}); err == nil || errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("no server: error %v", err)
	}
}

func TestEveryDocumentedCall(t *testing.T) {
	const issue = `{"id":1007,"number":7,"title":"T","body":null,"state":"open","html_url":"u","labels":[{"name":"bug"}]}`
	title, body, state := "T", "", "closed"
	wantIssue := func(got Issue, err error) error {
		if err == nil && (got.ID != 1007 || got.Number != 7 || got.Title != "T" || got.Labels[0].Name != "bug") {
			return fmt.Errorf("got %+v", got)
		}
		return err
	}
	wantIssues := func(got []Issue, err error) error {
		if err == nil && len(got) != 1 {
			return fmt.Errorf("got %d issues", len(got))
		}
		if err != nil {
			return err
		}
		return wantIssue(got[0], nil)
	}
	for _, test := range []struct {
		request string // method and address below the repo
		body    string
		status  int
		answer  string
		call    func(context.Context, *Client) error
	}{
		{"GET /issues?state=all&per_page=100&page=1", "", 200, "[" + issue + "]",
			func(ctx context.Context, c *Client) error { return wantIssues(c.ListIssues(ctx, testRepo)) }},
		{"POST /issues", `{"title":"T","body":"B","labels":["bug"]}`, 201, issue,
			func(ctx context.Context, c *Client) error {
				return wantIssue(c.CreateIssue(ctx, testRepo, NewIssue{Title: "T", Body: "B", Labels: []string{"bug"}}))
			}},
		{"PATCH /issues/7", `{"title":"T","body":"","state":"closed"}`, 200, issue,
			func(ctx context.Context, c *Client) error {
				return wantIssue(c.EditIssue(ctx, testRepo, 7, IssueChange{Title: &title, Body: &body, State: &state}))
			}},
		{"PATCH /issues/7", `{"state":"closed"}`, 200, issue,
			func(ctx context.Context, c *Client) error {
				return wantIssue(c.EditIssue(ctx, testRepo, 7, IssueChange{State: &state}))
			}},
		{"POST /issues/7/labels", `{"labels":["bug","ready"]}`, 200, "[]",
			func(ctx context.Context, c *Client) error {
				return c.AddLabels(ctx, testRepo, 7, []string{"bug", "ready"})
			}},
		{"POST /labels", `{"name":"bug","color":"ff0000","description":"D"}`, 201, "{}",
			func(ctx context.Context, c *Client) error {
				return c.CreateLabel(ctx, testRepo, Label{Name: "bug", Color: "ff0000", Description: "D"})
			}},
		{"POST /issues/7/sub_issues", `{"sub_issue_id":1008}`, 201, issue,
			func(ctx context.Context, c *Client) error { return c.AddSubIssue(ctx, testRepo, 7, 1008) }},
		{"GET /issues/7/sub_issues?per_page=100&page=1", "", 200, "[" + issue + "]",
			func(ctx context.Context, c *Client) error { return wantIssues(c.ListSubIssues(ctx, testRepo, 7)) }},
		{"POST /issues/7/dependencies/blocked_by", `{"issue_id":1008}`, 201, issue,
			func(ctx context.Context, c *Client) error { return c.AddBlockedBy(ctx, testRepo, 7, 1008) }},
		{"GET /issues/7/dependencies/blocked_by?per_page=100&page=1", "", 200, "[" + issue + "]",
			func(ctx context.Context, c *Client) error { return wantIssues(c.ListBlockedBy(ctx, testRepo, 7)) }},
		{"GET /issues/7/timeline?per_page=100&page=1", "", 200,
			`[{"event":"labeled"},{"event":"cross-referenced","created_at":"2026-01-02T03:04:05Z","source":{"type":"issue","issue":{"number":9,"pull_request":{"merged_at":"2026-01-03T00:00:00Z"}}}}]`,
			func(ctx context.Context, c *Client) error {
				events, err := c.Timeline(ctx, testRepo, 7)
				if err != nil {
					return err
				}
				if len(events) != 2 || events[1].Event != "cross-referenced" || events[1].Source.Issue.Number != 9 ||
					events[1].Source.Issue.PullRequest.Merged == nil {
					return fmt.Errorf("got %+v", events)
				}
				return nil
			}},
		{"GET /contents/docs/a%20b%3F.md", "", 200, "# not JSON\n",
			func(ctx context.Context, c *Client) error {
				file, err := c.ReadFile(ctx, testRepo, "docs/a b?.md")
				if err == nil && string(file) != "# not JSON\n" {
					return fmt.Errorf("got %q", file)
				}
				return err
			}},
		{"GET /git/trees/feature%2Fx?recursive=1", "", 200, `{"tree":[{"path":"a/b","type":"blob","size":3}],"truncated":true}`,
			func(ctx context.Context, c *Client) error {
				tree, err := c.ReadTree(ctx, testRepo, "feature/x")
				if err == nil && !reflect.DeepEqual(tree, Tree{Entries: []TreeEntry{{"a/b", "blob", 3}}, Truncated: true}) {
					return fmt.Errorf("got %+v", tree)
				}
				return err
			}},
	} {
		t.Run(test.request, func(t *testing.T) {
			var calls int
			c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				sent, _ := io.ReadAll(r.Body)
				if got := r.Method + " " + strings.TrimPrefix(r.RequestURI, "/repos/"+testRepo); got != test.request {
					t.Errorf("request %s", got)
				}
				if string(sent) != test.body {
					t.Errorf("body %s, want %s", sent, test.body)
				}
				accept := "application/vnd.github+json"
				if strings.Contains(test.request, "/contents/") {
					accept = "application/vnd.github.raw+json"
				}
				for name, want := range map[string]string{
					"Authorization": "Bearer " + testToken, "Accept": accept, "X-GitHub-Api-Version": "2026-03-10",
				} {
					if got := r.Header.Get(name); got != want {
						t.Errorf("%s is %q, want %q", name, got, want)
					}
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.answer)
			})
			if err := test.call(t.Context(), c); err != nil {
				t.Error(err)
			}
			if calls != 1 {
				t.Errorf("%d calls", calls)
			}
		})
	}
}

func TestReadFileOfFolder(t *testing.T) {
	const listing = `[{"type":"file","name":"a.md","path":"docs/a.md","sha":"1"},{"type":"dir","name":"b","path":"docs/b","sha":"2"}]`
	for _, test := range []struct {
		path, answer string
		ok           bool
	}{
		{"docs", listing, false},
		{"docs", `{"type":"submodule","name":"docs","path":"docs","sha":"1"}`, false},
		{"list.json", listing, true}, // a file that holds the listing of a folder
		{"list.json", "[]", true},
		{"list.json", `[{"name":"a"}]`, true},
		{"package.json", `{"type":"module","name":"a"}`, true},
		{"empty", "", true},
	} {
		c, _ := start(t, answerWith(200, test.answer))
		file, err := c.ReadFile(t.Context(), testRepo, test.path)
		if (err == nil) != test.ok || test.ok && string(file) != test.answer {
			t.Errorf("%s with %s: got %q, error %v", test.path, test.answer, file, err)
		}
	}
}

func TestWrongInputIsNotSent(t *testing.T) {
	c, _ := start(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("sent %s", r.RequestURI) })
	ctx := t.Context()
	for _, repo := range []string{"", "demo", "octo/", "octo/..", "../demo", "octo/demo/x", "octo/de?mo", "octo/demo\n"} {
		if _, err := c.ListIssues(ctx, repo); err == nil {
			t.Errorf("repo %q has no error", repo)
		}
	}
	for _, path := range []string{"", "/etc", "a/../../b", "a//b", "./a", "a/"} {
		if _, err := c.ReadFile(ctx, testRepo, path); err == nil {
			t.Errorf("path %q has no error", path)
		}
	}
	for _, branch := range []string{"", ".", "..", "a/../b"} {
		if _, err := c.ReadTree(ctx, testRepo, branch); err == nil {
			t.Errorf("branch %q has no error", branch)
		}
	}
	for _, name := range []string{"", strings.Repeat("ä", 51)} {
		if err := c.CreateLabel(ctx, testRepo, Label{Name: name}); err == nil {
			t.Errorf("label %q has no error", name)
		}
	}
	if _, err := c.CreateIssue(ctx, testRepo, NewIssue{Title: " "}); err == nil {
		t.Error("an empty title has no error")
	}
	if _, err := c.EditIssue(ctx, testRepo, 1, IssueChange{}); err == nil {
		t.Error("an empty change has no error")
	}
	if err := c.AddSubIssue(ctx, testRepo, 0, 1); err == nil {
		t.Error("issue 0 has no error")
	}
}

func TestTokenFromEnvironment(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		io.WriteString(w, "[]")
	}))
	defer server.Close()

	t.Setenv("IDEAMILL_GITHUB_TOKEN", "fake")
	c, err := NewFromEnv(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListIssues(t.Context(), testRepo); err != nil || got != "Bearer fake" {
		t.Errorf("error %v, header %q", err, got)
	}

	t.Setenv("IDEAMILL_GITHUB_TOKEN", "")
	if _, err := NewFromEnv(); err == nil || !strings.Contains(err.Error(), "IDEAMILL_GITHUB_TOKEN") {
		t.Errorf("without a token: error %v", err)
	}
	if _, err := New(testToken, WithBaseURL("http://api.github.com")); err == nil {
		t.Error("the token would go over plain http")
	}
}

func TestPauseBetweenWrites(t *testing.T) {
	c, err := New(testToken)
	if err != nil {
		t.Fatal(err)
	}
	if c.writePause != time.Second {
		t.Errorf("the pause is %v without an option", c.writePause)
	}

	for _, test := range []struct {
		pause time.Duration
		want  []time.Duration
	}{
		{time.Second, []time.Duration{time.Second, time.Second}},
		{0, nil},
	} {
		c, k := start(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "[]") }, WithWritePause(test.pause))
		// Writes at the same time wait for each other too. Reads do not wait.
		var group sync.WaitGroup
		for range 3 {
			group.Go(func() {
				if err := c.AddLabels(t.Context(), testRepo, 1, []string{"bug"}); err != nil {
					t.Error(err)
				}
				if _, err := c.ListIssues(t.Context(), testRepo); err != nil {
					t.Error(err)
				}
			})
		}
		group.Wait()
		if !reflect.DeepEqual(k.sleeps, test.want) {
			t.Errorf("pause %v: slept %v, want %v", test.pause, k.sleeps, test.want)
		}
	}
}
