package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const unknownID = "0123456789abcdef"

func sessionServer(t *testing.T) *Server {
	t.Helper()
	cfg := Config{Listen: testListen, Data: t.TempDir()}
	return newServer(cfg, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
}

func call(s *Server, method, path, body string) *httptest.ResponseRecorder {
	return do(s, newRequest(method, path, strings.NewReader(body)))
}

// answer checks the status and reads the body.
func answer[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body)
	}
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	return v
}

func create(t *testing.T, s *Server, body string) session.Session {
	t.Helper()
	return answer[session.Session](t, call(s, "POST", "/api/sessions", body), http.StatusCreated)
}

func TestSessionsGoodWay(t *testing.T) {
	s := sessionServer(t)
	if got := strings.TrimSpace(call(s, "GET", "/api/sessions", "").Body.String()); got != "[]" {
		t.Errorf("empty list %s, want []", got)
	}

	a := create(t, s, `{"title": " A shop ", "mode": "assisted", "repo": "itumor/shop"}`)
	if a.Title != "A shop" || a.Mode != "assisted" || a.Repo != "itumor/shop" || a.Stage != session.StageInterview {
		t.Errorf("created %+v", a)
	}
	b := create(t, s, `{"title": "A game"}`)
	if b.Mode != "guided" {
		t.Errorf("mode %q without a choice, want guided", b.Mode)
	}

	path := "/api/sessions/" + a.ID
	changed := answer[session.Session](t, call(s, "PATCH", path, `{"title": "A market"}`), http.StatusOK)
	if changed.Title != "A market" || changed.Mode != "assisted" || changed.Repo != "itumor/shop" || changed.Archived {
		t.Errorf("a new title gave %+v", changed)
	}
	changed = answer[session.Session](t, call(s, "PATCH", path, `{"mode": "autonomous", "repo": "", "archived": true}`), http.StatusOK)
	if changed.Title != "A market" || changed.Mode != "autonomous" || changed.Repo != "" || !changed.Archived {
		t.Errorf("mode, repo and archived gave %+v", changed)
	}
	got := answer[session.Session](t, call(s, "GET", path, ""), http.StatusOK)
	if got.Title != "A market" || !got.Archived || got.Messages == nil {
		t.Errorf("read %+v", got)
	}

	list := answer[[]map[string]any](t, call(s, "GET", "/api/sessions", ""), http.StatusOK)
	if len(list) != 2 {
		t.Fatalf("%d sessions, want 2", len(list))
	}
	for _, entry := range list {
		if entry["id"] == a.ID && (entry["title"] != "A market" || entry["archived"] != true) {
			t.Errorf("entry %v", entry)
		}
		for _, field := range []string{"messages", "questions", "brief", "plan"} {
			if _, ok := entry[field]; ok {
				t.Errorf("the list holds %s", field)
			}
		}
	}

	back := answer[session.Session](t, call(s, "PATCH", path, `{"archived": false}`), http.StatusOK)
	if back.Archived {
		t.Error("the session is still archived")
	}
}

func TestSessionsUnknownID(t *testing.T) {
	s := sessionServer(t)
	for _, id := range []string{unknownID, "short", "0123456789ABCDEF", "..%2F..%2Fsecret", "%2e%2e%2fsecret"} {
		wantError(t, call(s, "GET", "/api/sessions/"+id, ""), http.StatusNotFound)
		wantError(t, call(s, "PATCH", "/api/sessions/"+id, `{"title": "x"}`), http.StatusNotFound)
	}
}

func TestSessionsUnknownField(t *testing.T) {
	s := sessionServer(t)
	w := call(s, "POST", "/api/sessions", `{"title": "x", "colour": "red"}`)
	wantError(t, w, http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "colour") {
		t.Errorf("the error does not name the field: %s", w.Body)
	}
	a := create(t, s, `{"title": "x"}`)
	for _, body := range []string{`{"stage": "approved"}`, `{"title": "y", "id": "` + unknownID + `"}`} {
		wantError(t, call(s, "PATCH", "/api/sessions/"+a.ID, body), http.StatusBadRequest)
	}
	wantUnchanged(t, s, a)
}

func TestSessionsUnknownMode(t *testing.T) {
	s := sessionServer(t)
	wantError(t, call(s, "POST", "/api/sessions", `{"title": "x", "mode": "fast"}`), http.StatusBadRequest)
	a := create(t, s, `{"title": "x"}`)
	for _, mode := range []string{"fast", "", "Guided"} {
		wantError(t, call(s, "PATCH", "/api/sessions/"+a.ID, `{"title": "y", "mode": "`+mode+`"}`), http.StatusBadRequest)
	}
	wantUnchanged(t, s, a)
}

func wantUnchanged(t *testing.T, s *Server, a session.Session) {
	t.Helper()
	list := answer[[]session.Session](t, call(s, "GET", "/api/sessions", ""), http.StatusOK)
	if len(list) != 1 || list[0].Title != a.Title || list[0].Mode != a.Mode || !list[0].Updated.Equal(a.Updated) {
		t.Errorf("a refused request changed something: %+v", list)
	}
}

func TestSessionsBadInput(t *testing.T) {
	s := sessionServer(t)
	path := "/api/sessions/" + create(t, s, `{"title": "x"}`).ID
	for _, body := range []string{
		``, `{`, `[]`, `null`, `{}`, `{"title": 1}`, `{"title": "a"} {}`,
		`{"title": "  "}`, `{"title": "` + strings.Repeat("ä", maxTitle+1) + `"}`,
		`{"title": "a", "repo": "shop"}`, `{"title": "a", "repo": "a/b/c"}`, `{"title": "a", "repo": "a/.."}`,
	} {
		wantError(t, call(s, "POST", "/api/sessions", body), http.StatusBadRequest)
		wantError(t, call(s, "PATCH", path, body), http.StatusBadRequest)
	}
	create(t, s, `{"title": "`+strings.Repeat("ä", maxTitle)+`"}`)
}

func TestSessionsBrokenFile(t *testing.T) {
	s := sessionServer(t)
	a := create(t, s, `{"title": "good"}`)
	file := filepath.Join(s.cfg.Data, "sessions", unknownID+".json")
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := answer[[]session.Session](t, call(s, "GET", "/api/sessions", ""), http.StatusOK)
	if len(list) != 1 || list[0].ID != a.ID {
		t.Errorf("list %+v, want only the good session", list)
	}
	w := call(s, "GET", "/api/sessions/"+unknownID, "")
	wantError(t, w, http.StatusInternalServerError)
	if strings.Contains(w.Body.String(), s.cfg.Data) {
		t.Errorf("the answer shows a path: %s", w.Body)
	}
}

func TestSessionsPageModules(t *testing.T) {
	s := testServer()
	for _, path := range []string{"/app.mjs", "/sessions.mjs"} {
		w := do(s, newRequest("GET", path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d", path, w.Code)
		}
		// With nosniff the browser runs a module only if it has this type.
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
			t.Errorf("%s: Content-Type %q", path, got)
		}
	}
	// sessions.mjs relies on this: under the name index.html it makes no calls.
	w := do(s, newRequest("GET", "/index.html", nil))
	if got := w.Header().Get("Location"); w.Code != http.StatusMovedPermanently || got != "./" {
		t.Errorf("/index.html: status %d to %q, want a redirect to ./", w.Code, got)
	}
	for _, path := range []string{"/app.test.mjs", "/rules.test.mjs"} {
		if w := do(s, newRequest("GET", path, nil)); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, w.Code)
		}
	}
}
