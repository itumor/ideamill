package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	shopCommit = "1111111111111111111111111111111111111111"
	shopTree   = "2222222222222222222222222222222222222222"
)

// codeHub is octo/shop with 20 files and .env.
type codeHub struct {
	mu        sync.Mutex
	private   bool
	broken    string   // a path below the repo that fails with status 500
	requested []string // paths of files
}

func shopFiles() []string {
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("part%02d.go", i))
	}
	return names
}

func (h *codeHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	below := strings.TrimPrefix(r.URL.Path, "/repos/octo/shop")
	name, isFile := strings.CutPrefix(below, "/contents/")
	if isFile {
		h.requested = append(h.requested, name)
	}
	switch {
	case h.broken != "" && strings.HasPrefix(below, h.broken):
		w.WriteHeader(http.StatusInternalServerError)
	case isFile:
		fmt.Fprintf(w, "package shop\n\n// This is %s.\n", name)
	case below == "":
		fmt.Fprintf(w, `{"default_branch": "main", "private": %t}`, h.private)
	case below == "/git/ref/heads/main":
		fmt.Fprintf(w, `{"object": {"sha": %q}}`, shopCommit)
	case below == "/git/commits/"+shopCommit:
		fmt.Fprintf(w, `{"sha": %q, "tree": {"sha": %q}}`, shopCommit, shopTree)
	case below == "/git/trees/"+shopTree:
		tree := []map[string]any{}
		for _, name := range append(shopFiles(), ".env", "extra.go") {
			tree = append(tree, map[string]any{"path": name, "mode": "100644", "type": "blob", "size": 40})
		}
		json.NewEncoder(w).Encode(map[string]any{"tree": tree})
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"message": "Not Found"}`)
	}
}

func (h *codeHub) set(change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
}

func (h *codeHub) files() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.requested)
}

func naming(t *testing.T, paths ...string) string {
	t.Helper()
	files := []session.CodeFile{}
	for _, p := range paths {
		files = append(files, session.CodeFile{Path: p, Reason: "It matters"})
	}
	return text(t, map[string]any{"files": files})
}

const proofOfPart00 = `{"evidence": [{"file": "part00.go", "quote": "This is part00.go.", "says": "It is the first part"}]}`

// withCode returns a server whose session has a plan and the names of the 20 files. The model gives these answers.
func withCode(t *testing.T, answers ...string) (*Server, *codeHub, string) {
	t.Helper()
	s := fakeServer(t, answers...)
	t.Setenv(github.TokenVariable, "")
	h := &codeHub{}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
	id, _ := planned(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Repos = map[string]session.RepoContent{"octo/shop": {Names: shopFiles()}}
	})
	return s, h, id
}

func collect(s *Server, id, body string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/evidence", body)
}

func pathsOf(files []session.CodeFile) []string {
	paths := []string{}
	for _, f := range files {
		paths = append(paths, f.Path)
	}
	return paths
}

func TestEvidenceReadsTwelveOfTwenty(t *testing.T) {
	all := shopFiles()
	s, h, id := withCode(t, naming(t, all...), proofOfPart00)
	answer[session.Session](t, collect(s, id, `{}`), http.StatusOK)
	got := read(t, s, id).Code["octo/shop"]
	if !slices.Equal(h.files(), all[:12]) || !slices.Equal(pathsOf(got.Files), all[:12]) {
		t.Errorf("requested %q, stored %q", h.files(), pathsOf(got.Files))
	}
	if !slices.Equal(pathsOf(got.LeftOut), all[12:]) {
		t.Errorf("left out %q", pathsOf(got.LeftOut))
	}
	if got.Commit != shopCommit || got.Private {
		t.Errorf("got %+v", got)
	}
	want := session.Evidence{ID: "E1", File: "part00.go", Line: 3, Quote: "This is part00.go.", Says: "It is the first part"}
	if len(got.Evidence) != 1 || got.Evidence[0] != want {
		t.Errorf("evidence %+v", got.Evidence)
	}
}

func TestEvidenceNeverRequestsUnlistedOrSecretFiles(t *testing.T) {
	s, h, id := withCode(t, naming(t, ".env", "extra.go", "../../octo/other/contents/a.go", "part00.go"), proofOfPart00)
	// An older version could have stored the name of a secret file, so being in the list is not enough.
	change(t, s, id, func(v *session.Session) {
		v.Repos["octo/shop"] = session.RepoContent{Names: append(shopFiles(), ".env")}
	})
	got := answer[session.Session](t, collect(s, id, `{}`), http.StatusOK).Code["octo/shop"]
	if !slices.Equal(h.files(), []string{"part00.go"}) {
		t.Errorf("requested %q", h.files())
	}
	for _, name := range []string{".env", "extra.go", "../../octo/other/contents/a.go"} {
		if !slices.Contains(pathsOf(got.LeftOut), name) {
			t.Errorf("%s is not in %+v", name, got.LeftOut)
		}
	}
}

// nobody is a model that must not be asked.
type nobody struct{ t *testing.T }

func (n nobody) Complete(context.Context, llm.Request) (json.RawMessage, error) {
	n.t.Error("the model was asked")
	return nil, http.ErrNotSupported
}

func TestEvidencePrivateNeedsYes(t *testing.T) {
	s, h, id := withCode(t, naming(t, "part00.go"), proofOfPart00, naming(t, "part00.go"), proofOfPart00)
	h.set(func() { h.private = true })
	model := s.provider
	s.provider = nobody{t}
	for _, body := range []string{`{}`, `{"allow": false}`} {
		w := collect(s, id, body)
		wantError(t, w, http.StatusForbidden)
		if !strings.Contains(w.Body.String(), "no code was read") {
			t.Errorf("answer %s", w.Body)
		}
		if got := read(t, s, id).Code["octo/shop"]; !got.Private || got.Allowed || got.Files == nil || len(got.Files) != 0 {
			t.Errorf("stored %+v", got)
		}
	}
	// A yes for another repo is none for this one.
	wantError(t, collect(s, id, `{"repo": "octo/other", "allow": true}`), http.StatusConflict)
	if len(h.files()) != 0 {
		t.Fatalf("requested %q", h.files())
	}

	s.provider = model
	for _, body := range []string{`{"repo": "octo/shop", "allow": true}`, `{}`} { // the second one uses what is stored
		got := answer[session.Session](t, collect(s, id, body), http.StatusOK).Code["octo/shop"]
		if !got.Allowed || !got.Private || len(got.Files) != 1 {
			t.Errorf("after %s: %+v", body, got)
		}
	}

	// Taking it back keeps what was found and reads nothing more.
	s.provider = nobody{t}
	requested := len(h.files())
	wantError(t, collect(s, id, `{"allow": false}`), http.StatusForbidden)
	if got := read(t, s, id).Code["octo/shop"]; got.Allowed || len(got.Evidence) != 1 || len(h.files()) != requested {
		t.Errorf("after taking it back: %+v", got)
	}
}

func TestEvidenceGitHubFailureChangesNothing(t *testing.T) {
	hushLog(t)
	for _, broken := range []string{"/contents/part01.go", "/git/ref", "/git/trees"} {
		names := naming(t, "part00.go", "part01.go")
		s, h, id := withCode(t, names, proofOfPart00, names)
		answer[session.Session](t, collect(s, id, `{}`), http.StatusOK)
		before := read(t, s, id)
		h.set(func() { h.broken = broken })
		w := collect(s, id, `{}`)
		wantError(t, w, http.StatusBadGateway)
		if !strings.Contains(w.Body.String(), "the repo could not be read") {
			t.Errorf("answer %s", w.Body)
		}
		after := read(t, s, id)
		if len(after.Code["octo/shop"].Evidence) != 1 || text(t, &after) != text(t, &before) {
			t.Errorf("%s: the session changed to %+v", broken, after)
		}
	}
}

func TestEvidenceModelFailureChangesNothing(t *testing.T) {
	hushLog(t)
	const wrong = `{"evidence": [{"file": "part00.go", "quote": "Not there", "says": "x"}]}`
	s, _, id := withCode(t, naming(t, "part00.go"), wrong, wrong)
	before := read(t, s, id)
	wantError(t, collect(s, id, `{}`), http.StatusBadGateway)
	if after := read(t, s, id); text(t, &after) != text(t, &before) {
		t.Errorf("the session changed to %+v", after)
	}
}

func TestEvidenceNeedsPlanAndNames(t *testing.T) {
	s, h, id := withCode(t)
	s.provider = nobody{t}
	wantError(t, collect(s, unknownID, `{}`), http.StatusNotFound)
	change(t, s, id, func(v *session.Session) { v.Repos = nil })
	wantError(t, collect(s, id, `{}`), http.StatusConflict)
	change(t, s, id, func(v *session.Session) { v.Repo = "gitlab.com/octo/shop" })
	wantError(t, collect(s, id, `{}`), http.StatusConflict)
	change(t, s, id, func(v *session.Session) { v.Repo, v.Plan = "octo/shop", nil })
	wantError(t, collect(s, id, `{}`), http.StatusNotFound)
	if len(h.files()) != 0 {
		t.Errorf("requested %q", h.files())
	}
}

func TestEvidenceOfChangedPlanIsDropped(t *testing.T) {
	s, _, id := withCode(t, naming(t, "part00.go"), proofOfPart00)
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- collect(s, id, `{}`) }()
	<-g.started
	wantError(t, collect(s, id, `{}`), http.StatusConflict)
	edited := goodPlan()
	edited.Summary = "Edited meanwhile"
	save(t, s, id, edited)
	close(g.open)
	wantError(t, <-done, http.StatusConflict)
	if got := read(t, s, id); len(got.Code) != 0 || got.Plan.Summary != edited.Summary {
		t.Errorf("got %+v", got)
	}
}

func TestCodeModuleIsServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/code.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/code.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
