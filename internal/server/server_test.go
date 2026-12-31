package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testListen = "127.0.0.1:8480"

func testServer() *Server {
	return newServer(Config{Listen: testListen, LLM: "fake"}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
}

func newRequest(method, path string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, path, body)
	r.Host = testListen
	return r
}

func do(s *Server, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	return w
}

// wantError checks the status and the form of an error.
func wantError(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type %q, want application/json", got)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if len(body) != 1 || body["error"] == "" {
		t.Errorf("body %v, want only a sentence in error", body)
	}
}

func TestHealth(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/api/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	want := `{"ok":true,"speech":false,"llm":"fake","github":false}`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("body %s, want %s", got, want)
	}
}

func TestPageFile(t *testing.T) {
	for _, tt := range []struct{ path, contentType, text string }{
		{"/", "text/html", "<title>Ideamill</title>"},
		{"/app.css", "text/css", "color-scheme"},
		{"/icon.svg", "image/svg+xml", "<svg"},
	} {
		w := do(testServer(), newRequest("GET", tt.path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d", tt.path, w.Code)
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, tt.contentType) {
			t.Errorf("%s: Content-Type %q, want %s", tt.path, got, tt.contentType)
		}
		if !strings.Contains(w.Body.String(), tt.text) {
			t.Errorf("%s: %q is missing", tt.path, tt.text)
		}
	}
	wantError(t, do(testServer(), newRequest("POST", "/", nil)), http.StatusMethodNotAllowed)
}

func TestUnknownPath(t *testing.T) {
	wantError(t, do(testServer(), newRequest("GET", "/api/nothing", nil)), http.StatusNotFound)
	wantError(t, do(testServer(), newRequest("POST", "/api/health", nil)), http.StatusNotFound)
	for _, path := range []string{"/nothing", "/embed.go"} {
		if w := do(testServer(), newRequest("GET", path, nil)); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, w.Code)
		}
	}
}

func TestForeignHost(t *testing.T) {
	for _, tt := range []struct {
		host string
		ok   bool
	}{
		{"127.0.0.1:8480", true},
		{"localhost:8480", true},
		{"LOCALHOST:8480", true},
		{"evil.example", false},
		{"evil.example:8480", false},
		{"localhost.evil.example:8480", false},
		{"127.0.0.1:9999", false},
		{"localhost", false},
		{"192.0.2.1:8480", false},
		{"", false},
	} {
		for _, path := range []string{"/", "/api/health", "/api/nothing"} {
			r := newRequest("GET", path, nil)
			r.Host = tt.host
			w := do(testServer(), r)
			if !tt.ok {
				wantError(t, w, http.StatusForbidden)
			} else if w.Code == http.StatusForbidden {
				t.Errorf("Host %q was refused for %s", tt.host, path)
			}
		}
	}
}

func TestHostOnEveryAddress(t *testing.T) {
	s := newServer(Config{Listen: ":8480"}, &net.TCPAddr{IP: net.IPv6unspecified, Port: 8480})
	for host, want := range map[string]int{
		"192.0.2.1:8480":    http.StatusOK,
		"localhost:8480":    http.StatusOK,
		"192.0.2.2:8480":    http.StatusForbidden,
		"evil.example:8480": http.StatusForbidden,
	} {
		r := newRequest("GET", "/", nil)
		r.Host = host
		local := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 8480}
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, local))
		if w := do(s, r); w.Code != want {
			t.Errorf("Host %q: status %d, want %d", host, w.Code, want)
		}
	}
}

func TestForeignOrigin(t *testing.T) {
	s := testServer()
	s.handle("/api/test", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, true)
	})
	for _, tt := range []struct {
		method, origin string
		ok             bool
	}{
		{"POST", "http://127.0.0.1:8480", true},
		{"POST", "http://localhost:8480", true},
		{"POST", "", true}, // not a browser
		{"GET", "http://evil.example", true},
		{"POST", "http://evil.example", false},
		{"PUT", "http://evil.example", false},
		{"PATCH", "http://evil.example", false},
		{"DELETE", "http://evil.example", false},
		{"POST", "http://127.0.0.1:9999", false},
		{"POST", "https://127.0.0.1:8480", false},
		{"POST", "null", false},
	} {
		r := newRequest(tt.method, "/api/test", nil)
		if tt.origin != "" {
			r.Header.Set("Origin", tt.origin)
		}
		w := do(s, r)
		if !tt.ok {
			wantError(t, w, http.StatusForbidden)
		} else if w.Code != http.StatusOK {
			t.Errorf("%s with Origin %q: status %d", tt.method, tt.origin, w.Code)
		}
	}
}

func TestBodyTooLarge(t *testing.T) {
	s := testServer()
	read := func(w http.ResponseWriter, r *http.Request) {
		var text string
		if readJSON(w, r, &text) {
			writeJSON(w, http.StatusOK, len(text))
		}
	}
	s.handle("POST /api/test", read)
	s.handleLimit("POST /api/test/large", 2*maxBody, read)

	text := func(size int) string { return `"` + strings.Repeat("a", size-2) + `"` }
	for _, tt := range []struct {
		name, path string
		size       int
		want       int
	}{
		{"at the limit", "/api/test", maxBody, http.StatusOK},
		{"above the limit", "/api/test", maxBody + 1, http.StatusRequestEntityTooLarge},
		{"raised limit", "/api/test/large", maxBody + 1, http.StatusOK},
		{"above the raised limit", "/api/test/large", 2*maxBody + 1, http.StatusRequestEntityTooLarge},
		{"unknown path", "/api/nothing", maxBody + 1, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := do(s, newRequest("POST", tt.path, strings.NewReader(text(tt.size))))
			if tt.want != http.StatusOK {
				wantError(t, w, tt.want)
			} else if w.Code != tt.want {
				t.Errorf("status %d: %s", w.Code, w.Body)
			}
		})
	}
	t.Run("without a length", func(t *testing.T) {
		r := newRequest("POST", "/api/test", strings.NewReader(text(maxBody+1)))
		r.ContentLength = -1
		wantError(t, do(s, r), http.StatusRequestEntityTooLarge)
	})
}

func TestReadJSON(t *testing.T) {
	for body, want := range map[string]bool{
		`{"a": 1}`:   true,
		"{}\n":       true,
		``:           false,
		`{"a": `:     false,
		`{} {}`:      false,
		`{} rubbish`: false,
	} {
		w := httptest.NewRecorder()
		var v map[string]int
		if got := readJSON(w, newRequest("POST", "/", strings.NewReader(body)), &v); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
		if !want {
			wantError(t, w, http.StatusBadRequest)
		}
	}
}

func TestContentSecurityPolicy(t *testing.T) {
	for _, path := range []string{"/", "/app.css", "/icon.svg", "/nothing", "/api/health"} {
		got := do(testServer(), newRequest("GET", path, nil)).Header().Get("Content-Security-Policy")
		if !strings.HasPrefix(got, "default-src 'self';") {
			t.Errorf("%s: policy %q", path, got)
		}
		for _, bad := range []string{"unsafe-", "http:", "https:", "data:", "blob:", "*"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: policy %q allows %s", path, got, bad)
			}
		}
	}
	page := do(testServer(), newRequest("GET", "/", nil)).Body.String()
	for _, bad := range []string{"<style", " style=", "<script>"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page breaks its policy with %q", bad)
		}
	}
	// Relative links also work when the page is opened below another folder.
	for _, bad := range []string{`href="/`, `src="/`} {
		if strings.Contains(page, bad) {
			t.Errorf("the page has an absolute link: %s", bad)
		}
	}
}

func TestRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	stop, end := context.WithCancel(ctx)
	defer end()
	data := filepath.Join(t.TempDir(), "a", "data")
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := Run(stop, Config{Listen: "127.0.0.1:0", Data: data}, in)
		in.Close()
		done <- err
	}()

	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("no address: %v, Run: %v", err, <-done)
	}
	_, url, _ := strings.Cut(strings.TrimSpace(line), ": ")
	req, err := http.NewRequestWithContext(ctx, "GET", url+"/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
	if info, err := os.Stat(data); err != nil {
		t.Error(err)
	} else if info.Mode().Perm() != 0o700 {
		t.Errorf("data folder has mode %v, want 0700", info.Mode().Perm())
	}

	end()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("Run did not end")
	}
}
