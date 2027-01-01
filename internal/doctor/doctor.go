// Package doctor checks the parts that Ideamill needs and says what to do about
// each one that is missing. It asks a model nothing and changes no session.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/itumor/ideamill/internal/speech"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// timeLimit is the limit for one call to the outside.
const timeLimit = 10 * time.Second

// Settings are the settings of "ideamill serve" that doctor checks.
type Settings struct {
	LLM    string // name of the model provider, empty for claude
	LLMURL string // address of the server for openai, empty for OpenAI itself
	Model  string
	// ModelErr is the error with which serve refuses the choice of the model.
	ModelErr error

	Whisper       string // empty for no speech
	WhisperRemote bool

	Data string // folder of the sessions

	Getenv func(string) string // reads keys at their use, so that no field holds one
}

// Result is what was found out about one part.
type Result struct {
	Part  string // model, speech, GitHub or data
	OK    bool
	Found string
	Do    string // what to do; may be a hint when OK is true
}

// outside is what a test replaces.
type outside struct {
	anthropic string // address of the API
	openAI    string // used when LLMURL is empty
	github    []github.Option
	lookPath  func(string) (string, error)
	limit     time.Duration
}

// Check looks at all four parts, also when one of them is missing.
func Check(ctx context.Context, s Settings) []Result {
	return check(ctx, s, outside{
		anthropic: "https://api.anthropic.com",
		openAI:    "https://api.openai.com/v1",
		lookPath:  exec.LookPath,
		limit:     timeLimit,
	})
}

func check(ctx context.Context, s Settings, o outside) []Result {
	return []Result{
		checkModel(ctx, s, o),
		checkSpeech(ctx, s),
		checkGitHub(ctx, s, o),
		checkData(s.Data),
	}
}

// Print writes the results to out and reports whether every part is there.
func Print(out io.Writer, results []Result) (bool, error) {
	all := true
	for _, r := range results {
		state := "ok"
		if !r.OK {
			state, all = "to fix", false
		}
		text := fmt.Sprintf("%-8s%-9s%s\n", r.Part, state, oneLine(r.Found))
		if r.Do != "" {
			text += fmt.Sprintf("%-17s-> %s\n", "", oneLine(r.Do))
		}
		if _, err := io.WriteString(out, text); err != nil {
			return false, fmt.Errorf("print the result: %w", err)
		}
	}
	return all, nil
}

// oneLine takes out control characters: a part of the text comes from servers.
func oneLine(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

func checkSpeech(ctx context.Context, s Settings) Result {
	r := Result{Part: "speech"}
	if s.Whisper == "" {
		r.OK = true
		r.Found = "turned off"
		r.Do = "To speak instead of typing, set --whisper to the address of a whisper.cpp server."
		return r
	}
	client, err := speech.New(s.Whisper, s.WhisperRemote)
	if err != nil {
		r.Found = err.Error()
		r.Do = "Set --whisper (IDEAMILL_WHISPER) to an address such as http://127.0.0.1:8178."
		if errors.Is(err, speech.ErrRemote) {
			r.Do = "Use a server on this machine, or set --whisper-remote to send recordings there."
		}
		return r
	}
	if !client.Answers(ctx) { // has a time limit of its own
		r.Found = "no server answers at " + client.Address()
		r.Do = "Start it: " + speech.CommandFor(client.Address()) + ". With Docker Compose it is the service speech, which a container of \"docker compose run\" cannot see."
		return r
	}
	r.OK = true
	r.Found = "a server answers at " + client.Address()
	return r
}

func checkGitHub(ctx context.Context, s Settings, o outside) Result {
	const kind = "a classic token with the scope repo, or public_repo for public repos only"
	r := Result{Part: "GitHub"}
	token := strings.TrimSpace(s.Getenv(github.TokenVariable))
	if token == "" {
		r.Found = "no token: tickets cannot be published, and only public repos can be read"
		r.Do = "Set " + github.TokenVariable + " to " + kind + "."
		return r
	}
	client, err := github.New(token, o.github...)
	if err != nil {
		r.Found = err.Error()
		r.Do = "Set " + github.TokenVariable + " to " + kind + "."
		return r
	}
	limited, cancel := context.WithTimeout(ctx, o.limit)
	defer cancel()
	user, err := client.Viewer(limited)
	switch {
	case err == nil:
		r.OK = true
		r.Found = "the token belongs to " + user.Login
	case errors.Is(err, github.ErrToken):
		r.Found = err.Error()
		r.Do = "Make a new token and set " + github.TokenVariable + " to it: " + kind + "."
	case errors.Is(err, github.ErrLimit):
		r.Found = err.Error()
		r.Do = "Wait until the limit of GitHub ends and try again."
	default:
		r.Found = err.Error()
		r.Do = "Check that this machine reaches https://api.github.com and try again."
	}
	return r
}

// checkData creates no folder: a wrong path must not look right afterwards.
func checkData(data string) Result {
	r := Result{Part: "data"}
	info, err := os.Stat(data)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		r.Found = fmt.Sprintf("the folder %s does not exist", data)
		r.Do = "Start \"ideamill serve\" once, which creates it, or choose another folder with --data (IDEAMILL_DATA)."
		return r
	case err != nil:
		r.Found = fmt.Sprintf("the folder %s cannot be read: %v", data, err)
		r.Do = "Give your user access to it, or choose another folder with --data (IDEAMILL_DATA)."
		return r
	case !info.IsDir():
		r.Found = data + " is no folder"
		r.Do = "Choose a folder with --data (IDEAMILL_DATA)."
		return r
	}
	// Sessions are written one level below, once that folder exists.
	dir := filepath.Join(data, "sessions")
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		dir = data
	}
	if err := tryWrite(dir); err != nil {
		r.Found = fmt.Sprintf("the folder %s cannot be written: %v", dir, err)
		r.Do = "Make it writable for your user and check that the disk is not full, or choose another folder with --data (IDEAMILL_DATA)."
		return r
	}
	r.OK = true
	r.Found = fmt.Sprintf("the folder %s can be written", data)
	return r
}

// tryWrite writes an empty file and removes it. The list of sessions skips its name.
func tryWrite(dir string) error {
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

// noRedirect keeps a key from following a redirect to another host.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
