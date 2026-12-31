package server

import (
	"encoding/json"
	"fmt"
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

// labelHub puts the calls that release needs in front of the hub: reading one issue and adding labels to it.
type labelHub struct {
	*hub
	breaks string // the label at which GitHub fails
}

func (h *labelHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var number int
	path := strings.TrimPrefix(r.URL.Path, "/repos/octo/shop")
	adds := r.Method == http.MethodPost && strings.HasSuffix(path, "/labels")
	if n, _ := fmt.Sscanf(path, "/issues/%d", &number); n != 1 || !adds && path != fmt.Sprintf("/issues/%d", number) || r.Method == http.MethodPatch {
		h.hub.ServeHTTP(w, r)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, r.Method+" "+path)
	issue := h.issues[number-1]
	if adds {
		var in struct{ Labels []string }
		json.NewDecoder(r.Body).Decode(&in)
		if h.breaks != "" && slices.Contains(in.Labels, h.breaks) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		h.writes = append(h.writes, "POST "+path+" "+strings.Join(in.Labels, " "))
		labels, _ := issue["labels"].([]map[string]any)
		for _, name := range in.Labels {
			labels = append(labels, map[string]any{"name": name})
		}
		issue["labels"] = labels
	}
	json.NewEncoder(w).Encode(issue)
}

func withLabelHub(t *testing.T, s *Server) *labelHub {
	t.Helper()
	h := &labelHub{hub: withHub(t, s)}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openPublisher = func() (*github.Client, error) {
		return github.NewFromEnv(github.WithBaseURL(server.URL), github.WithWritePause(0))
	}
	return h
}

// published returns a session whose plan is on GitHub: remind is issue 1, store 2, send 3, and the rest follow.
func published(t *testing.T, s *Server, h *labelHub, p plan.Plan) (id, hash string) {
	t.Helper()
	id, _ = planned(t, s)
	save(t, s, id, p)
	hash = report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	h.calls, h.writes = nil, nil
	return id, hash
}

func releaseThem(t *testing.T, s *Server, id, hash, repo string, keys ...string) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "POST", "/api/sessions/"+id+"/release", text(t, map[string]any{"plan_sha256": hash, "repo": repo, "keys": keys}))
}

// factoryWrites returns the writes that name a label of Proofmill.
func factoryWrites(h *labelHub) []string {
	var found []string
	for _, write := range h.writes {
		if strings.Contains(write, "factory") || strings.Contains(write, "after:") || strings.HasSuffix(write, "/labels") && strings.Contains(write, "/issues/") {
			found = append(found, write)
		}
	}
	return found
}

func TestReleaseGoesOnAfterBreak(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withLabelHub(t, s)
	id, hash := published(t, s, h, goodPlan())
	before := text(t, read(t, s, id))

	h.breaks = "after:octo-shop-2"
	wantError(t, releaseThem(t, s, id, hash, "octo/shop", "send", "store"), http.StatusBadGateway)
	h.breaks = ""
	got := answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", "send", "store"), http.StatusOK)
	if len(got.Already) != 1 || got.Already[0].Key != "store" || len(got.Released) != 1 || got.Released[0].Key != "send" || len(got.NotReleased) != 0 {
		t.Errorf("got %+v", got)
	}
	want := []string{"POST /issues/2/labels factory", "POST /issues/3/labels after:octo-shop-2", "POST /issues/3/labels factory"}
	if writes := factoryWrites(h); !slices.Equal(writes, want) {
		t.Errorf("writes %q, want %q", writes, want)
	}
	if after := text(t, read(t, s, id)); after != before {
		t.Errorf("the session changed from %s to %s", before, after)
	}
}

func TestReleaseOnlyReadyTickets(t *testing.T) {
	s := sessionServer(t)
	h := withLabelHub(t, s)
	p := goodPlan()
	p.Tickets[1].NotIn = []string{} // store is worth a review only
	id, hash := published(t, s, h, p)
	w := releaseThem(t, s, id, hash, "octo/shop", "send", "store")
	wantError(t, w, http.StatusUnprocessableEntity)
	if !strings.Contains(w.Body.String(), "store") || len(h.calls) != 0 {
		t.Errorf("body %s, calls %v", w.Body, h.calls)
	}
	// send is ready, but it waits for store.
	got := answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", "send"), http.StatusOK)
	if len(got.NotReleased) != 1 || !slices.Equal(got.NotReleased[0].Blockers, []string{"store"}) || len(h.writes) != 0 {
		t.Errorf("got %+v, writes %v", got, h.writes)
	}
}

func TestReleaseNeverLabelsEpics(t *testing.T) {
	s := sessionServer(t)
	h := withLabelHub(t, s)
	id, hash := published(t, s, h, goodPlan())
	wantError(t, releaseThem(t, s, id, hash, "octo/shop", "store", "remind"), http.StatusUnprocessableEntity)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
	answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", "store", "send"), http.StatusOK)
	if h.issues[0]["labels"] != nil || len(factoryWrites(h)) != 3 {
		t.Errorf("the epic has %v, writes %v", h.issues[0]["labels"], h.writes)
	}
}

func TestReleaseRefusedBeforeGitHub(t *testing.T) {
	s := sessionServer(t)
	h := withLabelHub(t, s)
	id, hash := published(t, s, h, goodPlan())
	path := "/api/sessions/" + id + "/release"
	wantError(t, call(s, "POST", path, `{"repo": "octo/shop", "keys": ["store"]}`), http.StatusBadRequest)
	wantError(t, releaseThem(t, s, id, hash, "octo/shop"), http.StatusBadRequest)
	wantError(t, releaseThem(t, s, unknownID, hash, "octo/shop", "store"), http.StatusNotFound)
	wantError(t, releaseThem(t, s, id, hash, "octo/shop", "store", "nothing"), http.StatusUnprocessableEntity)
	wantError(t, releaseThem(t, s, id, hash, "octo/other", "store"), http.StatusConflict)
	wantError(t, releaseThem(t, s, id, "0000", "octo/shop", "store"), http.StatusConflict)

	// While it is being published.
	s.publishing.Store(id, true)
	wantError(t, releaseThem(t, s, id, hash, "octo/shop", "store"), http.StatusConflict)
	s.publishing.Delete(id)

	// Approved, but not published; then changed after publishing.
	change(t, s, id, func(v *session.Session) { v.Stage = session.StageApproved })
	wantError(t, releaseThem(t, s, id, hash, "octo/shop", "store"), http.StatusConflict)
	change(t, s, id, func(v *session.Session) { v.Stage = session.StagePublished })
	p := goodPlan()
	p.Tickets[0].Title = "Another title"
	save(t, s, id, p)
	wantError(t, releaseThem(t, s, id, hash, "octo/shop", "store"), http.StatusConflict)
	wantError(t, releaseThem(t, s, id, plan.Hash(p), "octo/shop", "store"), http.StatusConflict)

	empty := create(t, s, `{"title": "No plan"}`).ID
	wantError(t, releaseThem(t, s, empty, hash, "octo/shop", "store"), http.StatusConflict)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestReleaseWithoutToken(t *testing.T) {
	hushLog(t)
	s := sessionServer(t)
	h := withLabelHub(t, s)
	id, hash := published(t, s, h, goodPlan())
	t.Setenv(github.TokenVariable, "")
	w := releaseThem(t, s, id, hash, "octo/shop", "store")
	wantError(t, w, http.StatusServiceUnavailable)
	if !strings.Contains(w.Body.String(), "IDEAMILL_GITHUB_TOKEN") {
		t.Errorf("body %s", w.Body)
	}
}

func TestNoFactoryLabelWithoutRelease(t *testing.T) {
	s := sessionServer(t)
	h := withLabelHub(t, s)
	id, hash := ready(t, s)
	for _, dryRun := range []bool{true, false, false} {
		answer[publishReport](t, publish(s, id, hash, "octo/shop", dryRun), http.StatusOK)
	}
	report(t, s, id)
	read(t, s, id)
	if len(h.issues) != 3 || len(h.writes) == 0 {
		t.Fatalf("%d issues, writes %v", len(h.issues), h.writes)
	}
	if found := factoryWrites(h); len(found) != 0 {
		t.Errorf("written without a release: %v", found)
	}
	for _, issue := range h.issues {
		if issue["labels"] != nil {
			t.Errorf("issue %v has the labels %v", issue["number"], issue["labels"])
		}
	}
}

func TestReleaseModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/release.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/release.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
