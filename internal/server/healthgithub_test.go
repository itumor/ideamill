package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/itumor/ideamill/internal/tracker/github"
)

// refusing counts the requests and sends none of them.
type refusing struct{ requests atomic.Int32 }

func (c *refusing) RoundTrip(*http.Request) (*http.Response, error) {
	c.requests.Add(1)
	return nil, errors.New("this test has no network")
}

// refuseRequests replaces http.DefaultTransport, which the client for GitHub uses, until the test ends.
func refuseRequests(t *testing.T) *refusing {
	t.Helper()
	before, counter := http.DefaultTransport, &refusing{}
	http.DefaultTransport = counter
	t.Cleanup(func() { http.DefaultTransport = before })
	return counter
}

// wantGitHub checks only the field github of the answer.
func wantGitHub(t *testing.T, w *httptest.ResponseRecorder, want bool) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var body struct {
		GitHub *bool `json:"github"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.GitHub == nil {
		t.Fatal("the field github is missing")
	}
	if *body.GitHub != want {
		t.Errorf("github %v, want %v", *body.GitHub, want)
	}
}

func TestHealthGitHubWithToken(t *testing.T) {
	t.Setenv(github.TokenVariable, "canary-token")
	counter := refuseRequests(t)
	wantGitHub(t, do(testServer(), newRequest("GET", "/api/health", nil)), true)
	if n := counter.requests.Load(); n != 0 {
		t.Errorf("%d requests, want 0", n)
	}
}

func TestHealthGitHubWithoutToken(t *testing.T) {
	t.Setenv(github.TokenVariable, "")
	wantGitHub(t, do(testServer(), newRequest("GET", "/api/health", nil)), false)
}

func TestHealthGitHubStandIn(t *testing.T) {
	t.Setenv(github.TokenVariable, "")
	var requests atomic.Int32
	hub := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer hub.Close()
	s := newServer(Config{Listen: testListen, LLM: "fake", GitHubURL: hub.URL}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	wantGitHub(t, do(s, newRequest("GET", "/api/health", nil)), true)
	if n := requests.Load(); n != 0 {
		t.Errorf("the stand-in got %d requests, want 0", n)
	}
}

func TestHealthKeepsTokenSecret(t *testing.T) {
	refuseRequests(t)
	var logged bytes.Buffer
	before := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(before) })
	for _, tt := range []struct {
		name, token string
		want        bool
	}{
		{"usable", "canary-token", true},
		{"not usable", "canary-token with spaces", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(github.TokenVariable, tt.token)
			logged.Reset()
			w := do(testServer(), newRequest("GET", "/api/health", nil))
			wantGitHub(t, w, tt.want)
			for place, text := range map[string]string{
				"body": w.Body.String(), "headers": fmt.Sprint(w.Header()), "log": logged.String(),
			} {
				if strings.Contains(text, "canary-token") {
					t.Errorf("the token stands in the %s: %s", place, text)
				}
			}
		})
	}
}
