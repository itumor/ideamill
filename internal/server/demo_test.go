package server

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/tracker/github"
)

func TestHealthDemo(t *testing.T) {
	for _, demo := range []bool{true, false} {
		s := newServer(Config{Listen: testListen, LLM: "fake", Demo: demo}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
		var body map[string]any
		if err := json.Unmarshal(do(s, newRequest("GET", "/api/health", nil)).Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if got, there := body["demo"]; there != demo || demo && got != true {
			t.Errorf("demo %v: the answer is %v", demo, body)
		}
	}
}

func TestRunRefusesStandInElsewhere(t *testing.T) {
	for _, address := range []string{
		"https://api.github.com", "http://api.github.com", "https://127.0.0.1:1", "http://localhost:1", "http://192.0.2.1:1",
		"http://127.0.0.1.example.com:1", "http://me@127.0.0.1:1", "http://127.0.0.1:1/path", "http://127.0.0.1:1?a=b", "127.0.0.1:1", "rubbish",
	} {
		// The data folder cannot be created, so that Run ends also if it accepts the address.
		err := Run(t.Context(), Config{Listen: "127.0.0.1:0", Data: "/dev/null/data", GitHubURL: address}, io.Discard)
		if err != errStandIn {
			t.Errorf("%s: %v, want %v", address, err, errStandIn)
		}
	}
	for _, address := range []string{"", "http://127.0.0.1:1", "http://127.0.0.2:1/", "http://[::1]:1"} {
		if err := checkStandIn(address); err != nil {
			t.Errorf("%q: %v", address, err)
		}
	}
}

func TestStandInNeverGetsTheToken(t *testing.T) {
	const token = "canary-token"
	t.Setenv(github.TokenVariable, token)
	var got []string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"private": false}`)
	}))
	defer hub.Close()
	s := newServer(Config{Listen: testListen, GitHubURL: hub.URL}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	reader, err := s.openGitHub()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.IsPublic(t.Context(), "octo/shop"); err != nil {
		t.Error(err)
	}
	writer, err := s.openPublisher()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.IsPublic(t.Context(), "octo/shop"); err != nil {
		t.Error(err)
	}
	if len(got) != 2 || strings.Contains(strings.Join(got, " "), token) || got[0] == "" || got[1] == "" {
		t.Errorf("the stand-in got %q, want a made-up token twice", got)
	}
}
