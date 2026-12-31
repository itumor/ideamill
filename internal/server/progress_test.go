package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// readOnlyHub has the issues 1 to 3 of octo/shop and remembers the method and the path of every call.
type readOnlyHub struct {
	mu    sync.Mutex
	calls []string
	down  int // status of every answer when it is not 0
}

func (h *readOnlyHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, r.Method+" "+r.URL.Path)
	switch {
	case h.down != 0:
		w.WriteHeader(h.down)
	case r.URL.Path == "/repos/octo/shop/issues":
		io.WriteString(w, `[{"id": 101, "number": 1, "state": "open"}, {"id": 102, "number": 2, "state": "open", "labels": [{"name": "factory"}]}]`)
	case strings.HasSuffix(r.URL.Path, "/timeline"):
		io.WriteString(w, `[]`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (h *readOnlyHub) setDown(status int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.down = status
}

// watched returns a session whose tickets store and send are the issues 2 and 3. The issue 3 is gone.
func watched(t *testing.T) (*Server, *readOnlyHub, string) {
	t.Helper()
	s := sessionServer(t)
	t.Setenv(github.TokenVariable, "")
	h := &readOnlyHub{}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
	s.openPublisher = func() (*github.Client, error) {
		t.Error("the client that writes was opened")
		return nil, http.ErrNotSupported
	}
	id, _ := planned(t, s)
	change(t, s, id, func(v *session.Session) {
		for i, key := range []string{"remind", "store", "send"} {
			v.Issues[key] = session.Issue{Repo: "octo/shop", Number: i + 1, ID: int64(101 + i)}
		}
	})
	return s, h, id
}

func lookAt(s *Server, id string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/progress", `{}`)
}

func TestProgressOnlyReads(t *testing.T) {
	s, h, id := watched(t)
	before := read(t, s, id)
	got := answer[progressReport](t, lookAt(s, id), http.StatusOK).Progress
	for key, want := range map[string]string{"remind": "waiting", "store": "building", "send": "stuck"} {
		if got[key].State != want || got[key].Read.IsZero() {
			t.Errorf("%s: got %+v, want %s", key, got[key], want)
		}
	}
	if len(h.calls) == 0 {
		t.Error("GitHub was not asked")
	}
	for _, call := range h.calls {
		if !strings.HasPrefix(call, "GET ") {
			t.Errorf("it writes: %s", call)
		}
	}
	after := read(t, s, id)
	if after.Stage != before.Stage || text(t, after.Plan) != text(t, before.Plan) || text(t, after.Issues) != text(t, before.Issues) {
		t.Error("the look changed more than the progress")
	}
	if after.Progress["store"] != got["store"] {
		t.Errorf("stored %+v, answered %+v", after.Progress["store"], got["store"])
	}
}

func TestProgressKeepsLastStateWhenGitHubFails(t *testing.T) {
	s, h, id := watched(t)
	known := answer[progressReport](t, lookAt(s, id), http.StatusOK).Progress
	for down, status := range map[int]int{
		http.StatusInternalServerError: http.StatusBadGateway,
		http.StatusNotFound:            http.StatusNotFound,
		http.StatusGone:                http.StatusBadGateway,
		http.StatusUnauthorized:        http.StatusBadGateway,
	} {
		h.setDown(down)
		wantError(t, lookAt(s, id), status)
		if got := read(t, s, id).Progress; text(t, got) != text(t, known) {
			t.Errorf("after status %d: got %+v, want %+v", down, got, known)
		}
	}
	h.setDown(0)
	if got := answer[progressReport](t, lookAt(s, id), http.StatusOK).Progress; !got["store"].Read.After(known["store"].Read) {
		t.Errorf("the next look has the time %v", got["store"].Read)
	}
}

func TestProgressWithoutIssuesAsksNobody(t *testing.T) {
	s := sessionServer(t)
	s.openGitHub = func() (*github.Reader, error) {
		t.Error("GitHub was opened")
		return nil, http.ErrNotSupported
	}
	id, _ := planned(t, s)
	w := lookAt(s, id)
	var got map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || string(got["progress"]) != "{}" {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}
	wantError(t, lookAt(s, unknownID), http.StatusNotFound)
}

func TestProgressOfAnotherRepo(t *testing.T) {
	s, h, id := watched(t)
	change(t, s, id, func(v *session.Session) { v.Repo = "octo/other" })
	wantError(t, lookAt(s, id), http.StatusConflict)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was asked: %v", h.calls)
	}
}

func TestProgressOfGitLabProject(t *testing.T) {
	s, h, id := watched(t)
	s.openGitHub = func() (*github.Reader, error) {
		t.Error("GitHub was opened")
		return nil, http.ErrNotSupported
	}
	change(t, s, id, func(v *session.Session) {
		v.Repo = "gitlab.com/octo/shop"
		for key, issue := range v.Issues {
			issue.Repo = v.Repo
			v.Issues[key] = issue
		}
	})
	w := lookAt(s, id)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "GitLab") || len(h.calls) != 0 {
		t.Errorf("answer %s, calls %v", w.Body, h.calls)
	}
}

func TestProgressModuleIsServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/progress.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/progress.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
