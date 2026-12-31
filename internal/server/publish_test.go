package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// hub stands in for GitHub with the repo octo/shop, and remembers every call.
type hub struct {
	mu      sync.Mutex
	private string // the field of the repo as JSON
	calls   []string
	writes  []string
	issues  []map[string]any
	fail    func(call string) int // a status instead of the answer, 0 for none
	before  func(call string)     // runs before a call is answered, without the lock
}

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	below, ok := strings.CutPrefix(r.URL.Path, "/repos/octo/shop")
	if !ok && r.URL.Path != "/user" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	call := r.Method + " " + below
	if h.before != nil {
		h.before(call)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, call)
	if h.fail != nil {
		if status := h.fail(call); status != 0 {
			w.WriteHeader(status)
			return
		}
	}
	if r.Method != http.MethodGet {
		h.writes = append(h.writes, call)
	}
	switch {
	case r.URL.Path == "/user":
		io.WriteString(w, `{"id": 5, "login": "octocat"}`)
	case call == "GET ":
		io.WriteString(w, `{"private": `+h.private+`}`)
	case call == "GET /issues":
		json.NewEncoder(w).Encode(append([]map[string]any{}, h.issues...))
	case call == "POST /issues":
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		n := len(h.issues) + 1
		issue := map[string]any{"id": 1000 + n, "number": n, "title": in["title"], "body": in["body"], "state": "open", "user": map[string]any{"id": 5}}
		h.issues = append(h.issues, issue)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(issue)
	case r.Method == http.MethodGet: // links
		io.WriteString(w, `[]`)
	default:
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{}`)
	}
}

func withHub(t *testing.T, s *Server) *hub {
	t.Helper()
	t.Setenv(github.TokenVariable, "fake")
	h := &hub{private: "false"}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openPublisher = func() (*github.Client, error) {
		return github.NewFromEnv(github.WithBaseURL(server.URL), github.WithWritePause(0))
	}
	return h
}

// planned returns a session with the repo octo/shop and a plan that is not approved.
func planned(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id = scoped(t, s)
	change(t, s, id, func(v *session.Session) { v.Repo = "octo/shop" })
	save(t, s, id, goodPlan())
	return id, report(t, s, id).Hash
}

func ready(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id, hash = planned(t, s)
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	return id, hash
}

func publish(s *Server, id, hash, repo string, dryRun bool) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/publish", fmt.Sprintf(`{"dry_run": %t, "plan_sha256": %q, "repo": %q}`, dryRun, hash, repo))
}

func TestPublishWithoutApproval(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := planned(t, s)
	for _, dryRun := range []bool{true, false} {
		w := publish(s, id, hash, "octo/shop", dryRun)
		wantError(t, w, http.StatusConflict)
		if !strings.Contains(w.Body.String(), "Approve the plan first") {
			t.Errorf("body %s", w.Body)
		}
	}
	empty := create(t, s, `{"title": "No plan"}`).ID
	wantError(t, publish(s, empty, hash, "octo/shop", false), http.StatusConflict)

	// A plan that was changed after its approval.
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	p := goodPlan()
	p.Tickets[0].Title = "Another title"
	save(t, s, id, p)
	wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
	wantError(t, publish(s, id, plan.Hash(p), "octo/shop", false), http.StatusConflict)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestPublishRefusedBeforeGitHub(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := ready(t, s)
	path := "/api/sessions/" + id + "/publish"
	wantError(t, call(s, "POST", path, `{"plan_sha256": "`+hash+`", "repo": "octo/shop"}`), http.StatusBadRequest)
	wantError(t, call(s, "POST", path, `{"dry_run": true, "repo": "octo/shop"}`), http.StatusBadRequest)
	wantError(t, publish(s, unknownID, hash, "octo/shop", false), http.StatusNotFound)
	wantError(t, publish(s, id, hash, "octo/other", false), http.StatusConflict)
	wantError(t, publish(s, id, hash, "", false), http.StatusConflict)
	change(t, s, id, func(v *session.Session) {
		v.Issues = map[string]session.Issue{"store": {Repo: "octo/old", Number: 3}}
	})
	wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
	change(t, s, id, func(v *session.Session) { v.Repo, v.Issues = "", nil })
	wantError(t, publish(s, id, hash, "", false), http.StatusConflict)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestPublishWithoutToken(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	id, hash := ready(t, s)
	for _, tt := range []struct{ token, want string }{{"", "is missing"}, {"two words", "usable token"}} {
		t.Setenv(github.TokenVariable, tt.token)
		w := publish(s, id, hash, "octo/shop", true)
		wantError(t, w, http.StatusServiceUnavailable)
		body := w.Body.String()
		if !strings.Contains(body, "IDEAMILL_GITHUB_TOKEN") || !strings.Contains(body, tt.want) || strings.Contains(body, "two words") {
			t.Errorf("token %q: %s", tt.token, body)
		}
	}
}

func TestPublishDryRunWritesNothing(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := ready(t, s)
	before := read(t, s, id)
	for _, private := range []string{"false", "true"} {
		h.private = private
		got := answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK)
		if !got.DryRun || got.Repo != "octo/shop" || got.Public != (private == "false") {
			t.Errorf("private %s: %+v", private, got)
		}
		if len(got.Created) != 3 || len(got.SubIssues) != 2 || len(got.BlockedBy) != 1 || got.Created[0].Key != "remind" {
			t.Errorf("lists %+v", got)
		}
	}
	if len(h.writes) != 0 {
		t.Errorf("written to GitHub: %v", h.writes)
	}
	if got := read(t, s, id); !reflect.DeepEqual(got, before) {
		t.Errorf("the session changed: %+v", got)
	}

	// Nobody may be told "not public" when GitHub does not say it.
	hushLog(t)
	h.private = "null"
	wantError(t, publish(s, id, hash, "octo/shop", true), http.StatusBadGateway)
}

func TestPublishTwiceCreatesOnce(t *testing.T) {
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := ready(t, s)
	started, open := make(chan struct{}), make(chan struct{})
	var once sync.Once
	h.before = func(call string) {
		if call == "POST /issues" {
			once.Do(func() { close(started); <-open })
		}
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- publish(s, id, hash, "octo/shop", false) }()
	<-started
	wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
	close(open)
	if got := answer[publishReport](t, <-first, http.StatusOK); len(got.Created) != 3 || got.DryRun {
		t.Errorf("first %+v", got)
	}
	// A click after the end finds everything.
	if got := answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK); len(got.Created) != 0 {
		t.Errorf("created again: %+v", got.Created)
	}
	got := read(t, s, id)
	if len(h.issues) != 3 || got.Stage != session.StagePublished || got.Issues["store"].Number == 0 {
		t.Errorf("%d issues, session %+v", len(h.issues), got)
	}
}

func TestPublishGoesOnAfterBreak(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withHub(t, s)
	id, hash := ready(t, s)
	for _, tt := range []struct{ github, want int }{
		{http.StatusInternalServerError, http.StatusBadGateway}, {http.StatusForbidden, http.StatusBadGateway},
		{http.StatusGone, http.StatusBadGateway}, {http.StatusUnauthorized, http.StatusBadGateway},
	} {
		h.fail = func(call string) int {
			if call == "POST /issues" && len(h.issues) == 1 {
				return tt.github
			}
			return 0
		}
		wantError(t, publish(s, id, hash, "octo/shop", false), tt.want)
		if got := read(t, s, id); got.Stage != session.StageApproved || got.Issues["remind"].Number != 1 {
			t.Fatalf("after the break: %+v", got)
		}
	}
	h.fail = nil
	if got := answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK); len(got.Created) != 2 {
		t.Errorf("created %+v, want what was missing", got.Created)
	}
	if len(h.issues) != 3 {
		t.Errorf("%d issues", len(h.issues))
	}
}

// The person changes the session after it was checked and before the tracker reads it.
func TestPublishOnlyWhatWasShown(t *testing.T) {
	hushLog(t)
	for name, edit := range map[string]func(*session.Session){
		"repo": func(v *session.Session) { v.Repo = "octo/other" },
		"plan": func(v *session.Session) {
			p := goodPlan()
			p.Tickets[0].Title = "Another title"
			v.Plan = &p
			v.Approvals[plan.Hash(p)] = v.Created // approved elsewhere
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := sessionServer(t)
			h := withHub(t, s)
			id, hash := ready(t, s)
			h.before = func(call string) {
				if call == "GET " {
					change(t, s, id, edit)
				}
			}
			wantError(t, publish(s, id, hash, "octo/shop", false), http.StatusConflict)
			if len(h.calls) != 1 || len(h.writes) != 0 {
				t.Errorf("calls %v", h.calls)
			}
		})
	}
}

func TestPublishModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/publish.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/publish.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
