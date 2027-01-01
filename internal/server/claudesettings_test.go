package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
)

// recordClaude puts a program named claude into PATH that notes its arguments and
// fails. The returned function reads the arguments of its last call.
func recordClaude(t *testing.T) func() []string {
	t.Helper()
	bin := t.TempDir()
	file := filepath.Join(bin, "arguments")
	script := "#!/bin/sh\nprintf '%s\\0' \"$@\" > \"$IDEAMILL_TEST_ARGUMENTS\"\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IDEAMILL_TEST_ARGUMENTS", file)
	return func() []string {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("claude was not started: %v", err)
		}
		return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	}
}

func wantNoSettings(t *testing.T, args []string) {
	t.Helper()
	i := slices.Index(args, "--setting-sources")
	if i < 0 || i+1 >= len(args) || args[i+1] != "" {
		t.Errorf("no empty argument after --setting-sources in %q", args)
	}
}

func TestServerStartsClaudeWithoutSettings(t *testing.T) {
	for _, name := range []string{"", "claude"} {
		t.Run("serve with --llm "+name, func(t *testing.T) {
			arguments := recordClaude(t)
			srv := start(t, Config{LLM: name})
			w := srv.call(t, http.MethodPost, "/api/sessions", `{"title":"Lunch"}`)
			var sess struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &sess); err != nil || sess.ID == "" {
				t.Fatalf("no session: status %d, %s, error %v", w.Code, w.Body, err)
			}
			srv.call(t, http.MethodPost, "/api/sessions/"+sess.ID+"/messages", `{"text":"A page with the lunch menu"}`)
			wantNoSettings(t, arguments())
		})
	}
	t.Run("a command without a server", func(t *testing.T) {
		arguments := recordClaude(t)
		p, err := ProviderFor(Config{LLM: "claude"}, func(string) string { return "" })
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Complete(t.Context(), llm.Request{Prompt: "x", Schema: json.RawMessage(`{}`)}); err == nil {
			t.Error("no error from a program that fails")
		}
		wantNoSettings(t, arguments())
	})
}
