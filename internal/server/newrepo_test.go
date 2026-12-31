package server

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// creationHub puts the creation of octo/shop and its first commits in front of the hub.
type creationHub struct {
	*branchHub
	exists  bool
	created map[string]any
	main    string            // the commit of the default branch
	files   map[string]string // of the last tree
	fails   string            // a call that GitHub refuses with 403
}

func (h *creationHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/repos/octo/shop")
	call := r.Method + " " + path
	const first, tree, commit = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222", "3333333333333333333333333333333333333333"
	var in map[string]any
	h.mu.Lock()
	answered := true
	status, answer := http.StatusOK, ""
	describe := func() string {
		private, _ := h.created["private"].(bool)
		b, _ := json.Marshal(map[string]any{"id": 70, "full_name": "octo/shop", "default_branch": "main", "private": private, "description": h.created["description"]})
		return string(b)
	}
	switch call {
	case "GET ":
		if status, answer = http.StatusNotFound, `{}`; h.exists {
			status, answer = http.StatusOK, describe()
		}
	case "POST /user/repos", "POST /orgs/octo/repos":
		json.NewDecoder(r.Body).Decode(&in)
		h.exists, h.created, h.main = true, in, first
		status, answer = http.StatusCreated, describe()
	case "GET /git/ref/heads/main":
		answer = `{"object": {"sha": "` + h.main + `"}}`
	case "GET /git/commits/" + first:
		answer = `{"sha": "` + first + `", "tree": {"sha": "` + first + `"}, "parents": []}`
	case "POST /git/trees":
		json.NewDecoder(r.Body).Decode(&in)
		h.files = map[string]string{}
		for _, entry := range in["tree"].([]any) {
			file := entry.(map[string]any)
			h.files[file["path"].(string)] = file["content"].(string)
		}
		answer = `{"sha": "` + tree + `"}`
	case "POST /git/commits":
		answer = `{"sha": "` + commit + `"}`
	case "PATCH /git/refs/heads/main":
		h.main, answer = commit, `{}`
	default:
		answered = false
	}
	if answered {
		h.calls = append(h.calls, call)
		if call == h.fails {
			status, answer = http.StatusForbidden, `{}`
		} else if r.Method != http.MethodGet {
			h.writes = append(h.writes, call)
		}
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}
	h.mu.Unlock()
	if !answered {
		h.branchHub.ServeHTTP(w, r)
	}
}

func withCreationHub(t *testing.T, s *Server) *creationHub {
	t.Helper()
	h := &creationHub{branchHub: withBranchHub(t, s)}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openPublisher = func() (*github.Client, error) {
		return github.NewFromEnv(github.WithBaseURL(server.URL), github.WithWritePause(0))
	}
	return h
}

// homeless returns a session with an approved plan and no repo.
func homeless(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id = scoped(t, s)
	save(t, s, id, specPlan())
	hash = report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	return id, hash
}

// createIt sends a confirmed request for octo/shop. more changes or adds fields.
func createIt(t *testing.T, s *Server, id, hash string, more map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"plan_sha256": hash, "owner": "octo", "name": "shop", "license": "mit", "confirmed": true}
	maps.Copy(body, more)
	return call(s, "POST", "/api/sessions/"+id+"/newrepo", text(t, body))
}

func TestNewRepoNeedsConfirmationAndApproval(t *testing.T) {
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id, hash := homeless(t, s)
	w := createIt(t, s, id, hash, map[string]any{"confirmed": false})
	wantError(t, w, http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "Confirm the name") {
		t.Errorf("body %s", w.Body)
	}
	for _, more := range []map[string]any{
		{"plan_sha256": ""}, {"owner": ""}, {"name": ""}, {"name": ".."}, {"name": "a/b"}, {"owner": "gitlab.com/octo"}, {"name": "shop.git"},
		{"name": strings.Repeat("a", 101)}, {"owner": strings.Repeat("a", 40)}, {"license": "mine"},
	} {
		wantError(t, createIt(t, s, id, hash, more), http.StatusBadRequest)
	}
	wantError(t, createIt(t, s, unknownID, hash, nil), http.StatusNotFound)
	wantError(t, createIt(t, s, id, "0000", nil), http.StatusConflict)

	s.publishing.Store(id, true)
	wantError(t, createIt(t, s, id, hash, nil), http.StatusConflict)
	s.publishing.Delete(id)

	change(t, s, id, func(v *session.Session) { v.Repo = "octo/old" })
	wantError(t, createIt(t, s, id, hash, nil), http.StatusConflict)
	change(t, s, id, func(v *session.Session) { v.Repo, v.Stage = "", session.StagePlanned })
	w = createIt(t, s, id, hash, nil)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "Approve the plan first") {
		t.Errorf("body %s", w.Body)
	}

	// OpenSpec finds no requirement.
	save(t, s, id, goodPlan())
	hash = report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	wantError(t, createIt(t, s, id, hash, nil), http.StatusUnprocessableEntity)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestNewRepoNameExistsChangesNothing(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	h.exists = true
	id, hash := homeless(t, s)
	before := text(t, read(t, s, id))
	w := createIt(t, s, id, hash, nil)
	wantError(t, w, http.StatusConflict)
	if !strings.Contains(w.Body.String(), "Choose another name: octo/shop exists already") {
		t.Errorf("body %s", w.Body)
	}
	if after := text(t, read(t, s, id)); after != before || len(h.writes) != 0 {
		t.Errorf("writes %v, the session was %s and is %s", h.writes, before, after)
	}
}

func TestNewRepoThenPublish(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id, hash := homeless(t, s)

	// A break after the creation.
	h.fails = "POST /git/trees"
	w := createIt(t, s, id, hash, nil)
	wantError(t, w, http.StatusBadGateway)
	if !strings.Contains(w.Body.String(), github.TokenVariable) {
		t.Errorf("body %s", w.Body)
	}
	if v := read(t, s, id); v.Repo != "" || v.NewRepos["octo/shop"].ID != 70 {
		t.Errorf("after the break: repo %q, new repo %+v", v.Repo, v.NewRepos)
	}
	h.fails = ""
	got := answer[tracker.NewRepoResult](t, createIt(t, s, id, hash, nil), http.StatusOK)
	if got.Repo != "octo/shop" || !got.Private || got.Commit != h.main {
		t.Errorf("got %+v", got)
	}
	if n := len(slices.DeleteFunc(slices.Clone(h.writes), func(call string) bool { return !strings.HasSuffix(call, "/repos") })); n != 1 {
		t.Errorf("writes %v", h.writes)
	}
	if h.created["private"] != true || h.created["auto_init"] != true || h.created["license_template"] != "mit" {
		t.Errorf("created with %v", h.created)
	}
	for _, path := range []string{"README.md", "docs/roadmap.md", "openspec/changes/ideamill-" + id + "/proposal.md", "openspec/changes/ideamill-" + id + "/specs/remind/spec.md"} {
		if h.files[path] == "" {
			t.Errorf("%s is missing", path)
		}
	}

	// The usual way.
	if look := answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK); look.Public || len(look.Created) != 3 {
		t.Errorf("dry run %+v", look)
	}
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	if v := read(t, s, id); v.Stage != session.StagePublished || v.Repo != "octo/shop" || len(h.issues) != 3 {
		t.Errorf("stage %s, repo %q, %d issues", v.Stage, v.Repo, len(h.issues))
	}
}

func TestNewRepoWithoutToken(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	id, hash := homeless(t, s)
	t.Setenv(github.TokenVariable, "")
	w := createIt(t, s, id, hash, nil)
	wantError(t, w, http.StatusServiceUnavailable)
	if !strings.Contains(w.Body.String(), github.TokenVariable) {
		t.Errorf("body %s", w.Body)
	}
}

func TestNewRepoModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/newrepo.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
}
