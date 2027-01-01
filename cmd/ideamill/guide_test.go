package main

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	codeSpan    = regexp.MustCompile("`([^`]+)`")
	separator   = regexp.MustCompile(`&&|\|\||[;|]`)
	proseFlag   = regexp.MustCompile(`(?:^|[\s(])(--?[a-z][a-z-]*)`)
	usageLine   = regexp.MustCompile(`(?m)^  ideamill (\w+) \[flags\]`)
	printedFlag = regexp.MustCompile(`(?m)^  -([a-z][a-z-]*)`)
)

// programFlags returns the flags that each command prints with -h.
func programFlags(t *testing.T) map[string][]string {
	t.Helper()
	help := []string{"-h"}
	flags := map[string][]string{}
	for name, print := range map[string]func(io.Writer) int{
		"serve": func(w io.Writer) int {
			_, _ = serveConfig(help, noEnv, w) // the error only says that help was asked for
			return 0
		},
		"doctor": func(w io.Writer) int { return runDoctor(t.Context(), help, noEnv, io.Discard, w) },
		"bench":  func(w io.Writer) int { return runBench(t.Context(), help, noEnv, io.Discard, w) },
		"demo":   func(w io.Writer) int { return runDemo(t.Context(), help, io.Discard, w) },
	} {
		var out bytes.Buffer
		if code := print(&out); code != 0 {
			t.Fatalf("%s -h ends with %d", name, code)
		}
		for _, found := range printedFlag.FindAllStringSubmatch(out.String(), -1) {
			flags[name] = append(flags[name], found[1])
		}
		if len(flags[name]) == 0 {
			t.Fatalf("%s -h prints no flags:\n%s", name, out.String())
		}
	}
	var listed []string
	for _, found := range usageLine.FindAllStringSubmatch(usage, -1) {
		listed = append(listed, found[1])
	}
	slices.Sort(listed)
	if known := slices.Sorted(maps.Keys(flags)); !slices.Equal(listed, known) {
		t.Fatalf("the program lists the commands %v, and this test knows %v", listed, known)
	}
	return flags
}

// checkPage returns the commands of ideamill that a Markdown page uses in its code, and what is wrong with them. A flag
// that stands alone in code means one of serve.
func checkPage(text string, flags map[string][]string) (used, problems []string) {
	checkFlag := func(command, word string) {
		name, _, _ := strings.Cut(strings.TrimLeft(word, "-"), "=")
		if name != "h" && !slices.Contains(flags[command], name) {
			problems = append(problems, fmt.Sprintf("%s has no flag %s", command, word))
		}
	}
	checkCode := func(code string) {
		code, _, _ = strings.Cut(code, " #") // a comment
		for _, part := range separator.Split(code, -1) {
			words := strings.Fields(part)
			if len(words) == 0 {
				continue
			}
			if strings.HasPrefix(words[0], "-") {
				for _, word := range words {
					if strings.HasPrefix(word, "-") {
						checkFlag("serve", word)
					}
				}
				continue
			}
			// The last one, because "docker compose exec ideamill /ideamill doctor" names the service first.
			program := -1
			for i, word := range words {
				if path.Base(word) == "ideamill" {
					program = i
				}
			}
			if program < 0 {
				continue
			}
			rest := words[program+1:]
			if len(rest) == 0 {
				if strings.HasPrefix(part, "go run ") {
					problems = append(problems, fmt.Sprintf("%q names no command", part))
				}
				continue
			}
			command := rest[0]
			if _, ok := flags[command]; !ok {
				problems = append(problems, fmt.Sprintf("there is no command %q in %q", command, strings.TrimSpace(part)))
				continue
			}
			used = append(used, command)
			for _, word := range rest[1:] {
				if strings.HasPrefix(word, "-") {
					checkFlag(command, word)
				}
			}
		}
	}

	var prose strings.Builder
	fenced, begun := false, ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
			continue
		}
		if !fenced {
			prose.WriteString(line + "\n")
			continue
		}
		if before, ok := strings.CutSuffix(line, `\`); ok { // the command goes on in the next line
			begun += before + " "
			continue
		}
		checkCode(begun + line)
		begun = ""
	}
	if fenced || begun != "" {
		problems = append(problems, "a block of code has no end")
	}
	for _, span := range codeSpan.FindAllStringSubmatch(prose.String(), -1) {
		checkCode(strings.TrimSpace(span[1]))
	}
	for _, found := range proseFlag.FindAllStringSubmatch(codeSpan.ReplaceAllString(prose.String(), "code"), -1) {
		problems = append(problems, fmt.Sprintf("write the flag %s as code, so that it is checked", found[1]))
	}
	return used, problems
}

// checkFile fails if the page names something that the program does not have, or leaves out one of the commands in want.
func checkFile(t *testing.T, file string, want ...string) {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	used, problems := checkPage(string(text), programFlags(t))
	for _, problem := range problems {
		t.Errorf("%s: %s", file, problem)
	}
	for _, command := range want {
		if !slices.Contains(used, command) {
			t.Errorf("%s does not show the command %s", file, command)
		}
	}
}

func TestGuideFlags(t *testing.T) {
	checkFile(t, "../../docs/guide.md", "serve", "doctor", "demo")
}

func TestReadmeCommands(t *testing.T) {
	checkFile(t, "../../README.md", "serve", "doctor", "demo")
}

func TestCheckPage(t *testing.T) {
	flags := programFlags(t)
	for _, tt := range []struct {
		name, text string
		used       []string
		problem    string // empty if nothing is wrong
	}{
		{"good block", "```bash\n./ideamill serve --llm openai \\\n  --model=m   # --rubbish\n```", []string{"serve"}, ""},
		{"good words", "Run `go run ./cmd/ideamill doctor -h`, and set `--whisper \"\"`.", []string{"doctor"}, ""},
		{"container", "`docker compose exec ideamill /ideamill doctor`", []string{"doctor"}, ""},
		{"other programs", "```bash\ncd ideamill && go build -o ideamill ./cmd/ideamill\ndocker compose down -v\n```", nil, ""},
		{"unknown command", "`ideamill publish`", nil, "publish"},
		{"no command", "`go run ./cmd/ideamill`", nil, "names no command"},
		{"unknown flag", "```\nideamill serve --rubbish\n```", []string{"serve"}, "--rubbish"},
		{"flag in the next line", "```\nideamill serve \\\n  --rubbish\n```", []string{"serve"}, "--rubbish"},
		{"flag of another command", "`ideamill demo --model m`", []string{"demo"}, "--model"},
		{"second command", "`ideamill doctor && ideamill serve --case x`", []string{"doctor", "serve"}, "--case"},
		{"lonely flag", "Set `--rubbish`.", nil, "--rubbish"},
		{"flag outside of code", "Set --model.", nil, "--model"},
		{"open block", "```\nideamill serve\n", []string{"serve"}, "no end"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			used, problems := checkPage(tt.text, flags)
			if !slices.Equal(used, tt.used) {
				t.Errorf("used %q, want %q", used, tt.used)
			}
			if tt.problem == "" && len(problems) > 0 {
				t.Errorf("problems %q, want none", problems)
			}
			if tt.problem != "" && (len(problems) != 1 || !strings.Contains(problems[0], tt.problem)) {
				t.Errorf("problems %q, want one with %q", problems, tt.problem)
			}
		})
	}
}
