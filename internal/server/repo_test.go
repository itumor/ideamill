package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	plainRound = `{"say": "Go on.", "against": "x", "verdict": "ask", "reason": "", "exists": "", "contradictions": [],
		"questions": [{"title": "Database", "text": "Which database?", "recommended": "PostgreSQL."}],
		"facts": [], "brief": {}}`
	factRound = `{"say": "Go on.", "against": "x", "verdict": "ask", "reason": "", "exists": "", "contradictions": [],
		"questions": [{"title": "Who", "text": "For whom?", "recommended": "Customers."}],
		"facts": [{"what": "It stores orders in PostgreSQL", "file": "README.md"}], "brief": {}}`
)

// gitHub stands in for GitHub. It has the public repos octo/shop, octo/other and the empty octo/empty.
type gitHub struct {
	mu     sync.Mutex
	readme string // of octo/shop
	down   int    // status of every answer when it is not 0
}

func (g *gitHub) set(change func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change()
}

func (g *gitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.down != 0 {
		w.WriteHeader(g.down)
		return
	}
	owner := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/repos/octo/"), "/", 2)
	below := strings.Join(owner[1:], "")
	const file = `{"tree": [{"path": "README.md", "mode": "100644", "type": "blob", "size": 9}]}`
	answers := map[string]string{"": `{"default_branch": "main"}`, "languages": `{"Go": 1}`, "git/trees/main": file, "issues": `[]`}
	switch owner[0] {
	case "shop":
		answers["contents/README.md"] = g.readme
	case "other":
		answers["contents/README.md"] = "Another repo"
	case "empty":
		answers["languages"] = `{}`
		delete(answers, "git/trees/main")
		if below == "git/trees/main" {
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"message": "Git Repository is empty."}`)
			return
		}
	default: // private or not there: GitHub does not tell
		answers = nil
	}
	answer, ok := answers[below]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		answer = `{"message": "Not Found"}`
	}
	io.WriteString(w, answer)
}

func withGitHub(t *testing.T, s *Server) *gitHub {
	t.Helper()
	t.Setenv(github.TokenVariable, "")
	g := &gitHub{readme: "The shop stores orders in PostgreSQL."}
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
	return g
}

func pick(s *Server, id, repo string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"repo": repo}) // cannot fail
	return call(s, "POST", "/api/sessions/"+id+"/repo", string(body))
}

// careful is a model that asks for the database unless a file of the repo names it.
type careful struct{}

func (careful) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	var data struct {
		Repo struct {
			Files []session.RepoFile `json:"files"`
		} `json:"repo"`
	}
	if err := json.Unmarshal([]byte(r.Prompt), &data); err != nil {
		return nil, err
	}
	for _, f := range data.Repo.Files {
		if f.Path == "README.md" && strings.Contains(f.Text, "PostgreSQL") && strings.Contains(r.System, "Do not ask what it answers") {
			return json.RawMessage(factRound), nil
		}
	}
	return json.RawMessage(plainRound), nil
}

func TestRepoReadmeAnswersQuestion(t *testing.T) {
	s := fakeServer(t)
	withGitHub(t, s)
	s.provider = careful{}

	without := create(t, s, `{"title": "Basket"}`).ID
	if got := answer[session.Session](t, say(s, without, "Add a basket"), http.StatusOK); got.Questions[0].Title != "Database" {
		t.Fatalf("without the repo: %+v", got.Questions)
	}

	id := create(t, s, `{"title": "Basket"}`).ID
	read := answer[session.Session](t, pick(s, id, "octo/shop"), http.StatusOK)
	content := read.Repos["octo/shop"]
	if read.Repo != "octo/shop" || len(content.Files) != 1 || len(content.Languages) != 1 {
		t.Fatalf("read %+v", read)
	}
	got := answer[session.Session](t, say(s, id, "Add a basket"), http.StatusOK)
	for _, q := range got.Questions {
		if q.Title == "Database" {
			t.Errorf("asked what the README answers: %+v", q)
		}
	}
	if facts := got.Repos["octo/shop"].Facts; len(facts) != 1 || facts[0].File != "README.md" {
		t.Errorf("facts %+v", facts)
	}
}

func TestRepoEmpty(t *testing.T) {
	s := fakeServer(t, plainRound)
	withGitHub(t, s)
	id := create(t, s, `{"title": "New"}`).ID
	got := answer[session.Session](t, pick(s, id, "octo/empty"), http.StatusOK)
	content, ok := got.Repos["octo/empty"]
	if !ok || content.Files == nil || len(content.Files)+len(content.Names) != 0 || content.LeftOut {
		t.Errorf("content %+v", content)
	}
	if got := answer[session.Session](t, say(s, id, "Start a shop"), http.StatusOK); len(got.Messages) != 2 {
		t.Errorf("the interview does not go on: %+v", got)
	}
}

func TestRepoPrivateWithoutToken(t *testing.T) {
	s := fakeServer(t)
	withGitHub(t, s)
	id := create(t, s, `{"title": "Mine", "repo": "octo/shop"}`).ID
	before := read(t, s, id)
	w := pick(s, id, "octo/private")
	wantError(t, w, http.StatusNotFound)
	for _, part := range []string{"Check the name", "IDEAMILL_GITHUB_TOKEN", "octo/private"} {
		if !strings.Contains(w.Body.String(), part) {
			t.Errorf("%s lacks %q", w.Body, part)
		}
	}
	if got := read(t, s, id); !reflect.DeepEqual(got, before) {
		t.Errorf("the session changed: %+v", got)
	}
}

func TestRepoErrors(t *testing.T) {
	hushLog(t)
	s := fakeServer(t)
	g := withGitHub(t, s)
	id := create(t, s, `{"title": "Mine"}`).ID
	for _, repo := range []string{"", "shop", "octo/..", "https://github.com/octo/shop"} {
		wantError(t, pick(s, id, repo), http.StatusBadRequest)
	}
	wantError(t, pick(s, unknownID, "octo/shop"), http.StatusNotFound)
	for _, status := range []int{401, 403, 500} {
		g.set(func() { g.down = status })
		wantError(t, pick(s, id, "octo/shop"), http.StatusBadGateway)
	}
	t.Setenv(github.TokenVariable, "two words")
	w := pick(s, id, "octo/shop")
	wantError(t, w, http.StatusServiceUnavailable)
	if strings.Contains(w.Body.String(), "two words") {
		t.Errorf("the token is in the answer: %s", w.Body)
	}
}

func TestRepoFactsStored(t *testing.T) {
	s := fakeServer(t, factRound)
	g := withGitHub(t, s)
	id := create(t, s, `{"title": "Basket"}`).ID
	answer[session.Session](t, pick(s, id, "octo/shop"), http.StatusOK)
	answer[session.Session](t, say(s, id, "Add a basket"), http.StatusOK)
	want := []session.Fact{{What: "It stores orders in PostgreSQL", File: "README.md"}}
	if got := read(t, s, id).Repos["octo/shop"].Facts; !reflect.DeepEqual(got, want) {
		t.Errorf("facts %+v, want %+v", got, want)
	}

	// Reading again keeps a fact as long as its file stays the same.
	if got := answer[session.Session](t, pick(s, id, "octo/shop"), http.StatusOK); !reflect.DeepEqual(got.Repos["octo/shop"].Facts, want) {
		t.Errorf("after reading again: %+v", got.Repos)
	}
	g.set(func() { g.readme = "The shop has no database now." })
	if got := answer[session.Session](t, pick(s, id, "octo/shop"), http.StatusOK); len(got.Repos["octo/shop"].Facts) != 0 {
		t.Errorf("after the README changed: %+v", got.Repos)
	}
}

func TestRepoFactsDroppedAfterRepoChange(t *testing.T) {
	s := fakeServer(t, factRound)
	withGitHub(t, s)
	id := create(t, s, `{"title": "Basket"}`).ID
	answer[session.Session](t, pick(s, id, "octo/shop"), http.StatusOK)
	g := newGate(s)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- say(s, id, "Add a basket") }()
	<-g.started
	answer[session.Session](t, pick(s, id, "octo/other"), http.StatusOK)
	close(g.open)
	got := answer[session.Session](t, <-done, http.StatusOK)
	if len(got.Messages) != 2 || got.Repo != "octo/other" {
		t.Errorf("the round is lost: %+v", got)
	}
	for name, content := range got.Repos {
		if len(content.Facts) != 0 {
			t.Errorf("%s has the facts %+v", name, content.Facts)
		}
	}
}

func TestRepoModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/repo.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
	if w := do(testServer(), newRequest("GET", "/repo.test.mjs", nil)); w.Code != http.StatusNotFound {
		t.Errorf("the test is served: status %d", w.Code)
	}
}
