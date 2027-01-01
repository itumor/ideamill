package llm

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// settingSources returns the argument after --setting-sources.
func settingSources(t *testing.T, args []string) string {
	t.Helper()
	i := slices.Index(args, "--setting-sources")
	if i < 0 || i+1 >= len(args) {
		t.Fatalf("no value for --setting-sources in %q", args)
	}
	return args[i+1]
}

func TestClaudeWithoutSettings(t *testing.T) {
	c := newStandIn(t, "report")
	c.WithoutSettings = true
	args := runReport(t, c).Args
	if got := settingSources(t, args); got != "" {
		t.Errorf("--setting-sources has the value %q, want an empty one", got)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Errorf("the arguments after the empty value are missing: %q", args)
	}
}

func TestClaudeZeroValueKeepsUserSettings(t *testing.T) {
	if got := settingSources(t, runReport(t, newStandIn(t, "report")).Args); got != "user" {
		t.Errorf("--setting-sources has the value %q, want user", got)
	}
}

// newAnswering puts a program named claude into PATH that prints what answer was
// called with last.
func newAnswering(t *testing.T) (c *Claude, answer func(output string)) {
	t.Helper()
	bin := t.TempDir()
	file := filepath.Join(bin, "answer.json")
	script := "#!/bin/sh\nexec cat \"$IDEAMILL_TEST_ANSWER\"\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IDEAMILL_TEST_ANSWER", file)
	return &Claude{}, func(output string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(output), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// withUsage is an answer with that value of modelUsage.
func withUsage(usage string) string {
	return `{"is_error":false,"structured_output":{"say":"a secret answer"},"modelUsage":` + usage + `}`
}

// captureLog returns what is logged until the end of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logged bytes.Buffer
	writer, flags := log.Writer(), log.Flags()
	log.SetOutput(&logged)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(writer)
		log.SetFlags(flags)
	})
	return &logged
}

func complete(t *testing.T, c *Claude) {
	t.Helper()
	got, err := c.Complete(t.Context(), testRequest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "a secret answer") {
		t.Errorf("the answer is %s", got)
	}
}

func TestClaudeLogsModelOnce(t *testing.T) {
	const want = "The model claude-opus-5-6 answers.\n"
	t.Run("one after the other", func(t *testing.T) {
		c, answer := newAnswering(t)
		logged := captureLog(t)
		answer(withUsage(`{"claude-opus-5-6":{"inputTokens":1352}}`))
		for range 2 {
			complete(t, c)
			if got := logged.String(); got != want {
				t.Errorf("the log is %q, want %q", got, want)
			}
		}
	})
	t.Run("at the same time", func(t *testing.T) {
		c, answer := newAnswering(t)
		logged := captureLog(t)
		answer(withUsage(`{"claude-opus-5-6":{}}`))
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, err := c.Complete(t.Context(), testRequest); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if got := logged.String(); got != want {
			t.Errorf("the log is %q, want %q", got, want)
		}
	})
}

func TestClaudeLogsChangedModel(t *testing.T) {
	c, answer := newAnswering(t)
	logged := captureLog(t)
	for _, step := range []struct{ usage, want string }{
		{`{"claude-opus-5-6":{}}`, "The model claude-opus-5-6 answers.\n"},
		{`{"claude-haiku-5-5":{}}`, "The model claude-haiku-5-5 answers.\n"},
		{`{}`, ""}, // does not forget the last name
		{`{"claude-haiku-5-5":{}}`, ""},
		{`{"claude-opus-5-6":{},"claude-haiku-5-5":{}}`, "The model claude-haiku-5-5, claude-opus-5-6 answers.\n"},
		{`{"claude-haiku-5-5":{},"claude-opus-5-6":{}}`, ""},
		{`{"claude-opus-5-6":{}}`, "The model claude-opus-5-6 answers.\n"},
	} {
		logged.Reset()
		answer(withUsage(step.usage))
		complete(t, c)
		if got := logged.String(); got != step.want {
			t.Errorf("after %s the log is %q, want %q", step.usage, got, step.want)
		}
	}
}

func TestClaudeWithoutModelUsageLogsNothing(t *testing.T) {
	for _, tc := range []struct{ name, output string }{
		{"missing", `{"is_error":false,"structured_output":{"say":"a secret answer"}}`},
		{"null", withUsage(`null`)},
		{"empty", withUsage(`{}`)},
		{"another form", withUsage(`["claude-opus-5-6"]`)},
		{"no name of a model", withUsage(`{"":{},"a secret\nidea":{}}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, answer := newAnswering(t)
			logged := captureLog(t)
			answer(tc.output)
			complete(t, c)
			if logged.Len() != 0 {
				t.Errorf("the log is %q, want nothing", logged)
			}
		})
	}
}
