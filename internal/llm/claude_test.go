package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test binary is its own stand-in for claude: with standInMode in the
// environment it plays the program instead of running the tests.
const (
	standInMode = "IDEAMILL_TEST_STANDIN"
	standInAddr = "IDEAMILL_TEST_STANDIN_ADDR"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(standInMode); mode != "" {
		if err := standIn(mode); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// report is what the stand-in saw of its call.
type report struct {
	Args  []string `json:"args"`
	Stdin string   `json:"stdin"`
	Dir   string   `json:"dir"`
	Files int      `json:"files"`
	Keys  []string `json:"keys"`
}

func standIn(mode string) error {
	switch mode {
	case "hang":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), standInMode+"=child")
		child.Stdout = os.Stdout // keeps the pipe open, as a real child would
		if err := child.Start(); err != nil {
			return err
		}
		return holdConnection("program")
	case "child":
		return holdConnection("child")
	}

	stdin, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	switch mode {
	case "report":
		r := report{Args: os.Args[1:], Stdin: string(stdin)}
		if r.Dir, err = os.Getwd(); err != nil {
			return err
		}
		entries, err := os.ReadDir(".")
		if err != nil {
			return err
		}
		r.Files = len(entries)
		for _, name := range secretEnv {
			if os.Getenv(name) != "" {
				r.Keys = append(r.Keys, name)
			}
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"type": "result", "subtype": "success", "is_error": false, "structured_output": r, "num_turns": 2,
		})
	case "exit":
		return errors.New("please log in first")
	case "exit-echo":
		return fmt.Errorf("cannot handle %s", stdin)
	case "error":
		fmt.Println(`{"subtype":"error_during_execution","is_error":true,"result":"usage limit reached","structured_output":{"say":"x"}}`)
	case "error-echo":
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"is_error": true, "result": "cannot handle " + string(stdin)})
	case "no-output":
		fmt.Println(`{"subtype":"success","is_error":false,"result":"hello"}`)
	case "null-output":
		fmt.Println(`{"subtype":"success","is_error":false,"structured_output":null}`)
	case "broken":
		fmt.Print(`{"subtype":"success","structured_output":{"say"`)
	case "broken-echo":
		fmt.Print(string(stdin))
	default:
		return fmt.Errorf("unknown mode %s", mode)
	}
	return nil
}

// holdConnection tells the test who is running and then blocks. The connection
// ends with the process, so the test sees when it is gone.
func holdConnection(who string) error {
	conn, err := net.Dial("tcp", os.Getenv(standInAddr))
	if err != nil {
		return err
	}
	fmt.Fprintln(conn, who)
	_, err = io.Copy(io.Discard, conn)
	return err
}

// newStandIn puts the test binary into PATH under the name claude.
func newStandIn(t *testing.T, mode string) *Claude {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(program, filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv(standInMode, mode)
	return &Claude{}
}

var testRequest = Request{
	System: "the rules",
	Prompt: "a secret idea about lunch menus",
	Schema: json.RawMessage(`{"type":"object"}`),
}

func runReport(t *testing.T, c *Claude) report {
	t.Helper()
	raw, err := c.Complete(t.Context(), testRequest)
	if err != nil {
		t.Fatal(err)
	}
	var r report
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// listenForProcesses opens the address to which holdConnection reports.
func listenForProcesses(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	t.Setenv(standInAddr, l.Addr().String())
	return l
}

func TestClaude(t *testing.T) {
	t.Run("right answer", func(t *testing.T) {
		if got := runReport(t, newStandIn(t, "report")); got.Stdin != testRequest.Prompt {
			t.Errorf("the answer is not the structured_output of the program: %+v", got)
		}
	})
	for _, tc := range []struct{ name, mode, want string }{
		{"exit code 1", "exit", "exit status 1: please log in first"},
		{"is_error", "error", "error_during_execution: usage limit reached"},
		{"no structured_output", "no-output", "no structured_output"},
		{"null structured_output", "null-output", "no structured_output"},
		{"broken JSON", "broken", "not the expected JSON"},
	} {
		// The names of the acceptance checks are in small letters.
		t.Run(strings.ToLower(tc.name), func(t *testing.T) {
			got, err := newStandIn(t, tc.mode).Complete(t.Context(), testRequest)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %s, error %v, want an error with %q", got, err, tc.want)
			}
		})
	}
	t.Run("context end leaves no process", func(t *testing.T) {
		l := listenForProcesses(t)
		c := newStandIn(t, "hang")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := c.Complete(ctx, testRequest)
			done <- err
		}()

		deadline := time.Now().Add(30 * time.Second)
		if err := l.(*net.TCPListener).SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
		running := map[string]*bufio.Reader{}
		for range 2 {
			conn, err := l.Accept()
			if err != nil {
				t.Fatalf("the program and its child did not start: %v", err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			in := bufio.NewReader(conn)
			who, err := in.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			running[strings.TrimSpace(who)] = in
		}
		if running["program"] == nil || running["child"] == nil {
			t.Fatalf("running: %v, want program and child", running)
		}

		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("error %v, want context.Canceled", err)
		}
		for who, in := range running {
			_, err := in.ReadByte()
			var timeout net.Error
			if err == nil || errors.As(err, &timeout) && timeout.Timeout() {
				t.Errorf("the %s is still running", who)
			}
		}
	})
}

func TestClaudePromptOnlyOnStdin(t *testing.T) {
	got := runReport(t, newStandIn(t, "report"))
	if got.Stdin != testRequest.Prompt {
		t.Errorf("standard input is %q", got.Stdin)
	}
	if args := strings.Join(got.Args, " "); strings.Contains(args, testRequest.Prompt) {
		t.Errorf("the prompt is in the arguments: %s", args)
	}
}

func TestClaudeErrorHidesPrompt(t *testing.T) {
	for _, mode := range []string{"exit", "exit-echo", "error", "error-echo", "no-output", "broken", "broken-echo"} {
		t.Run(mode, func(t *testing.T) {
			_, err := newStandIn(t, mode).Complete(t.Context(), testRequest)
			if err == nil {
				t.Fatal("no error")
			}
			if strings.Contains(err.Error(), "secret idea") {
				t.Errorf("the error shows the prompt: %v", err)
			}
		})
	}
}

func TestSafeDetail(t *testing.T) {
	const left = ": (its message is left out because it repeats the prompt)"
	long := strings.Repeat("ä", 400)
	for _, tc := range []struct{ name, text, prompt, want string }{
		{"empty", " \n", "prompt", ""},
		{"harmless", "not\nlogged in", "a secret idea about menus", ": not logged in"},
		{"whole prompt", "bad: tiny", "tiny", left},
		{"piece of the prompt", "bad: secret idea ab...", "a secret\nidea about menus", left},
		{"long", long, "prompt", ": " + long[:600] + "..."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := safeDetail(tc.text, tc.prompt); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClaudeRunsWithoutToolsInEmptyFolder(t *testing.T) {
	for _, name := range secretEnv {
		t.Setenv(name, "key")
	}
	c := newStandIn(t, "report")
	c.Model = "some-model"
	got := runReport(t, c)
	want := []string{
		"-p", "--output-format", "json", "--json-schema", string(testRequest.Schema), "--system-prompt", "the rules",
		"--model", "some-model", "--tools", "", "--setting-sources", "user", "--strict-mcp-config", "--no-session-persistence",
	}
	if !slices.Equal(got.Args, want) {
		t.Errorf("arguments\n%q, want\n%q", got.Args, want)
	}
	if here, err := os.Getwd(); err != nil || got.Dir == here || got.Files != 0 {
		t.Errorf("ran in %s with %d files (error %v)", got.Dir, got.Files, err)
	}
	if _, err := os.Stat(got.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temporary folder is still there: %v", err)
	}
	if len(got.Keys) != 0 {
		t.Errorf("the program got the keys %v", got.Keys)
	}
}

func TestClaudeTimeLimit(t *testing.T) {
	if got := new(Claude).timeLimit(); got != 5*time.Minute {
		t.Errorf("the limit is %s, want 5 minutes", got)
	}
	listenForProcesses(t)
	c := newStandIn(t, "hang")
	c.Timeout = 50 * time.Millisecond
	_, err := c.Complete(t.Context(), testRequest)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "no answer within 50ms") {
		t.Errorf("error %v, want the time limit", err)
	}
}
