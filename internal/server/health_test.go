package server

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestHealthSendsTo(t *testing.T) {
	for _, tt := range []struct {
		name, url, model string
		want             any // nil: the field is missing
	}{
		{"local", "http://localhost:11434/v1", "small", nil},
		{"remote", "https://llm.example/v1", "small", "llm.example"},
		{"local server, model elsewhere", "http://localhost:11434/v1", "big:cloud", "ollama.com"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Listen: testListen, LLM: "openai", LLMURL: tt.url, Model: tt.model}
			s := newServer(cfg, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
			w := do(s, newRequest("GET", "/api/health", nil))
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if got := body["llm_sends_to"]; w.Code != http.StatusOK || got != tt.want {
				t.Errorf("status %d, llm_sends_to %v, want %v", w.Code, got, tt.want)
			}
		})
	}
}

func TestWordsModule(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/words.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
}
