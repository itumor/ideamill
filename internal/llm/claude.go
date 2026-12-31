package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

const (
	claudeTimeLimit = 5 * time.Minute
	// pipeDelay is how long to wait for the output pipes to close after the
	// program is gone.
	pipeDelay = 5 * time.Second
)

// secretEnv is not handed to the program. It has no use for these keys, and with
// ANTHROPIC_API_KEY it would use that key instead of the login on the machine.
var secretEnv = []string{"IDEAMILL_GITHUB_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY"}

// Claude is a Provider that runs Claude Code with the login on this machine.
// See docs/reference/claude-cli.md. The zero value is ready to use. The program is
// always the "claude" in PATH; no setting and no data can name another one.
type Claude struct {
	Model   string        // empty means the default of the program
	Timeout time.Duration // limit for one call; 0 means 5 minutes
}

func (c *Claude) timeLimit() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return claudeTimeLimit
}

// claudeOutput holds the fields that matter; the program writes many more.
type claudeOutput struct {
	Subtype          string          `json:"subtype"`
	IsError          bool            `json:"is_error"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

// Complete runs the program once, without tools and in an empty temporary folder.
// The prompt goes through standard input only: other users of the machine can
// read arguments.
func (c *Claude) Complete(ctx context.Context, r Request) (json.RawMessage, error) {
	if len(r.Schema) == 0 {
		return nil, errors.New("claude: the request has no schema")
	}
	dir, err := os.MkdirTemp("", "ideamill-claude-")
	if err != nil {
		return nil, fmt.Errorf("claude: make an empty folder: %w", err)
	}
	defer os.RemoveAll(dir)

	limit := c.timeLimit()
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	args := []string{"-p", "--output-format", "json", "--json-schema", string(r.Schema), "--system-prompt", r.System}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	args = append(args, "--tools", "", "--setting-sources", "user", "--strict-mcp-config", "--no-session-persistence")

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(runCtx, "claude")
	cmd.Args = append(cmd.Args, args...) // no shell reads them
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(secretEnv, name)
	})
	cmd.Stdin = strings.NewReader(r.Prompt)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = pipeDelay
	ownGroup(cmd)
	cmd.Cancel = func() error { return killGroup(cmd) }

	runErr := cmd.Run()
	if cmd.Process != nil {
		// The program may end and leave a process of its own behind.
		_ = killGroup(cmd)
	}
	if runErr != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("claude: stopped: %w", err)
		}
		if err := runCtx.Err(); err != nil {
			return nil, fmt.Errorf("claude: no answer within %s: %w", limit, err)
		}
	}

	var out claudeOutput
	parseErr := json.Unmarshal(stdout.Bytes(), &out)
	if runErr != nil {
		detail := out.Result
		if detail == "" {
			detail = stderr.String()
		}
		return nil, fmt.Errorf("claude: run the program: %w%s", runErr, safeDetail(detail, r.Prompt))
	}
	if parseErr != nil {
		return nil, fmt.Errorf("claude: the output is not the expected JSON: %w", parseErr)
	}
	if out.IsError {
		return nil, fmt.Errorf("claude: the program reports an error%s%s",
			safeDetail(out.Subtype, r.Prompt), safeDetail(out.Result, r.Prompt))
	}
	if len(out.StructuredOutput) == 0 || string(out.StructuredOutput) == "null" {
		return nil, errors.New("claude: the output has no structured_output")
	}
	return out.StructuredOutput, nil
}

// safeDetail returns ": " and a short form of what the program said, for an error
// message. If that repeats a piece of the prompt, it says only that.
func safeDetail(text, prompt string) string {
	const (
		maxRunes = 300
		piece    = 12 // runes in a row that count as a piece of the prompt
	)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) == 0 {
		return ""
	}
	cut := len(runes) > maxRunes
	if cut {
		runes = runes[:maxRunes]
	}
	short := string(runes)
	prompt = strings.Join(strings.Fields(prompt), " ")
	repeats := prompt != "" && strings.Contains(short, prompt)
	for i := 0; !repeats && i+piece <= len(runes); i++ {
		repeats = strings.Contains(prompt, string(runes[i:i+piece]))
	}
	if repeats {
		return ": (its message is left out because it repeats the prompt)"
	}
	if cut {
		short += "..."
	}
	return ": " + short
}
