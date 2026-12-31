package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// branchHub puts the calls for a branch and a pull request in front of the hub.
type branchHub struct {
	*labelHub
	tip   string   // of the own branch
	paths []string // of the last tree
	pull  map[string]any
	fails int // a status for each write to a branch, 0 for none
}

func (h *branchHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/repos/octo/shop")
	if path != "" && !strings.HasPrefix(path, "/git/") && !strings.HasPrefix(path, "/pulls") {
		h.labelHub.ServeHTTP(w, r)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	call := r.Method + " " + path
	h.calls = append(h.calls, call)
	var in map[string]any
	if r.Method != http.MethodGet {
		h.writes = append(h.writes, call)
		json.NewDecoder(r.Body).Decode(&in)
	}
	sha := fmt.Sprintf("%040x", len(h.calls))
	switch {
	case path == "":
		io.WriteString(w, `{"default_branch": "main", "private": false}`)
	case call == "GET /git/ref/heads/main":
		fmt.Fprintf(w, `{"object": {"sha": "%040d"}}`, 1)
	case strings.HasPrefix(call, "GET /git/ref/") && h.tip == "":
		w.WriteHeader(http.StatusNotFound)
	case strings.HasPrefix(call, "GET /git/ref/"):
		fmt.Fprintf(w, `{"object": {"sha": %q}}`, h.tip)
	case strings.HasPrefix(call, "GET /git/commits/"):
		fmt.Fprintf(w, `{"sha": %q, "tree": {"sha": %q}}`, sha, sha)
	case strings.HasPrefix(path, "/git/refs"):
		if h.fails != 0 {
			w.WriteHeader(h.fails)
			return
		}
		h.tip, _ = in["sha"].(string)
		io.WriteString(w, `{}`)
	case strings.HasPrefix(path, "/git/"):
		if tree, ok := in["tree"].([]any); ok {
			h.paths = nil
			for _, entry := range tree {
				h.paths = append(h.paths, entry.(map[string]any)["path"].(string))
			}
		}
		fmt.Fprintf(w, `{"sha": %q}`, sha)
	case call == "GET /pulls":
		io.WriteString(w, `[]`)
	default:
		if call == "POST /pulls" {
			h.pull = map[string]any{"number": 9, "state": "open", "head": map[string]any{"ref": in["head"], "repo": map[string]any{"full_name": "octo/shop"}}}
		}
		if in != nil {
			h.pull["title"], h.pull["body"] = in["title"], in["body"]
		}
		json.NewEncoder(w).Encode(h.pull)
	}
}

func withBranchHub(t *testing.T, s *Server) *branchHub {
	t.Helper()
	h := &branchHub{labelHub: withLabelHub(t, s)}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openPublisher = func() (*github.Client, error) {
		return github.NewFromEnv(github.WithBaseURL(server.URL), github.WithWritePause(0))
	}
	return h
}

// specPlan is a good plan with a criterion that OpenSpec accepts.
func specPlan() plan.Plan {
	p := goodPlan()
	p.Tickets[0].Acceptance[0] = "When a plant is added, the list shows it"
	return p
}

func bring(t *testing.T, s *Server, id, hash, repo string) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "POST", "/api/sessions/"+id+"/specification", text(t, map[string]string{"plan_sha256": hash, "repo": repo}))
}

func TestSpecificationNeedsPublishedPlan(t *testing.T) {
	s := sessionServer(t)
	h := withBranchHub(t, s)
	id, hash := published(t, s, h.labelHub, specPlan())
	wantError(t, bring(t, s, id, "", "octo/shop"), http.StatusBadRequest)
	wantError(t, bring(t, s, unknownID, hash, "octo/shop"), http.StatusNotFound)
	wantError(t, bring(t, s, id, "0000", "octo/shop"), http.StatusConflict)
	wantError(t, bring(t, s, id, hash, "octo/other"), http.StatusConflict)
	wantError(t, bring(t, s, id, hash, ""), http.StatusConflict)

	// While it is being published or released.
	s.publishing.Store(id, true)
	wantError(t, bring(t, s, id, hash, "octo/shop"), http.StatusConflict)
	s.publishing.Delete(id)

	for _, stage := range []string{session.StagePlanned, session.StageApproved} {
		change(t, s, id, func(v *session.Session) { v.Stage = stage })
		wantError(t, bring(t, s, id, hash, "octo/shop"), http.StatusConflict)
	}
	change(t, s, id, func(v *session.Session) { v.Stage = session.StagePublished })

	// Changed after publishing.
	p := specPlan()
	p.Tickets[0].Title = "Another title"
	save(t, s, id, p)
	wantError(t, bring(t, s, id, hash, "octo/shop"), http.StatusConflict)
	wantError(t, bring(t, s, id, plan.Hash(p), "octo/shop"), http.StatusConflict)

	empty := create(t, s, `{"title": "No plan"}`).ID
	wantError(t, bring(t, s, empty, hash, "octo/shop"), http.StatusConflict)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestSpecificationTwice(t *testing.T) {
	s := sessionServer(t)
	h := withBranchHub(t, s)
	id, hash := published(t, s, h.labelHub, specPlan())
	for i, created := range []bool{true, false} {
		h.writes = nil
		got := answer[tracker.SpecificationResult](t, bring(t, s, id, hash, "octo/shop"), http.StatusOK)
		if got.Number != 9 || got.Created != created || got.Branch != "ideamill/"+id {
			t.Errorf("click %d: got %+v", i+1, got)
		}
		if slices.Contains(h.writes, "POST /pulls") != created {
			t.Errorf("click %d: writes %v", i+1, h.writes)
		}
		if stored := read(t, s, id).Specifications["octo/shop"]; stored.Number != 9 || stored.Commit != got.Commit {
			t.Errorf("click %d: stored %+v", i+1, stored)
		}
	}
	if !slices.Contains(h.paths, "openspec/changes/ideamill-"+id+"/proposal.md") {
		t.Errorf("files %v", h.paths)
	}
	if body, _ := h.pull["body"].(string); !strings.Contains(body, "#1 Remind") {
		t.Errorf("body %q", body)
	}
	if stage := read(t, s, id).Stage; stage != session.StagePublished {
		t.Errorf("stage %s", stage)
	}
}

func TestSpecificationErrors(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withBranchHub(t, s)
	plain, plainHash := published(t, s, h.labelHub, goodPlan()) // no criterion has a condition
	wantError(t, bring(t, s, plain, plainHash, "octo/shop"), http.StatusUnprocessableEntity)

	h.issues = nil
	id, hash := published(t, s, h.labelHub, specPlan())
	says := func(status int, words string) {
		t.Helper()
		w := bring(t, s, id, hash, "octo/shop")
		wantError(t, w, status)
		if !strings.Contains(w.Body.String(), words) {
			t.Errorf("the answer is %s, want %q in it", w.Body, words)
		}
	}
	h.fails = http.StatusForbidden
	says(http.StatusBadGateway, "contents and pull requests")
	h.fails, h.tip = 0, strings.Repeat("f", 40)
	says(http.StatusConflict, "not overwritten")
	t.Setenv(github.TokenVariable, "")
	says(http.StatusServiceUnavailable, github.TokenVariable)
}

func TestSpecificationModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/specification.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
}
