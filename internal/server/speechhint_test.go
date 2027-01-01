package server

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/speech"
)

func hintOf(t *testing.T, s *Server) speechHint {
	t.Helper()
	w := do(s, newRequest("GET", "/api/speech", nil))
	var got speechHint
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("status %d, body %s, error %v", w.Code, w.Body, err)
	}
	return got
}

func TestSpeechHintNamesPort(t *testing.T) {
	got := hintOf(t, speechServer("http://127.0.0.1:9000"))
	if !strings.HasSuffix(got.Command, " --port 9000") || strings.Contains(got.Command, "8178") {
		t.Errorf("command %q, want the port 9000", got.Command)
	}
	if got.Model != speech.ModelURL || !strings.Contains(got.Hint, "http://127.0.0.1:9000") {
		t.Errorf("hint %+v, want the address of the model and of the server", got)
	}
}

func TestSpeechHintDefault(t *testing.T) {
	for address, word := range map[string]string{"http://127.0.0.1:8178": "expects", "": "--whisper"} {
		got := hintOf(t, speechServer(address))
		if got.Command != speech.StartCommand || got.Model != speech.ModelURL || !strings.Contains(got.Hint, word) {
			t.Errorf("%q: hint %+v", address, got)
		}
	}
}

func TestSpeechHintDemo(t *testing.T) {
	s := newServer(Config{Listen: testListen, LLM: "fake", Demo: true}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	got := hintOf(t, s)
	if got.Command != "" || got.Model != "" || !strings.Contains(got.Hint, "demo has no speech") {
		t.Errorf("hint %+v", got)
	}
	w := do(s, upload(t, "file", testWAV))
	wantError(t, w, http.StatusServiceUnavailable)
	for _, text := range []string{got.Hint, w.Body.String()} {
		if strings.Contains(text, "--whisper") {
			t.Errorf("the demo has no --whisper: %s", text)
		}
	}
}

func TestTranscribeAwayNamesPortFirst(t *testing.T) {
	address := away()
	w := do(speechServer(address), upload(t, "file", testWAV))
	wantError(t, w, http.StatusServiceUnavailable)
	right := strings.Index(w.Body.String(), speech.CommandFor(address))
	if right < 0 || right > strings.Index(w.Body.String(), speech.StartCommand) {
		t.Errorf("the command for %s does not come first: %s", address, w.Body)
	}
}
