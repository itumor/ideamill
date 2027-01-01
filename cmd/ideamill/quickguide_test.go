package main

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/demo/demotest"
	"github.com/itumor/ideamill/internal/server"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/web"
)

var (
	boldName   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	htmlText   = regexp.MustCompile(`>([^<>]+)<`)
	jsText     = regexp.MustCompile("\"([^\"\\n]+)\"|`([^`\\n]+)`")
	jsChanging = regexp.MustCompile(`\$\{[^{}]*\}`)
	stepName   = regexp.MustCompile(`\["(\w+)", "(\w+)"\]`)
	letters    = regexp.MustCompile(`[A-Za-z]{2,}`)
)

// TestQuickStartGuide checks that README.md and the guide begin with Quick start, and that everything they name exists.
func TestQuickStartGuide(t *testing.T) {
	for _, page := range []struct {
		file string
		says map[string]string // what the part has to say -> words that are there then
	}{
		{"../../README.md", map[string]string{
			"how to start it":         "ideamill serve",
			"what it decides itself":  "**It decides itself**",
			"what it needs you for":   "**It never does without you:**",
			"where its limits are":    "**Its limits:**",
			"that it is the way in":   "The first page is **Quick start**",
			"the way step by step":    "**Step by step**",
			"the idea step by step":   "**Details**",
			"the button for the text": "**Send**",
		}},
		{"../../docs/guide.md", map[string]string{
			"how to start it":        "### How to start it",
			"the command":            "ideamill serve",
			"what it decides itself": "### What it decides itself",
			"what it needs you for":  "### What it never does without you",
			"where its limits are":   "### Where its limits are",
		}},
	} {
		t.Run(filepath.Base(page.file), func(t *testing.T) {
			checkFile(t, page.file, "serve")
			data, err := os.ReadFile(page.file)
			if err != nil {
				t.Fatal(err)
			}
			part := quickPart(t, string(data))
			if strings.Index(part, "ideamill serve") > strings.Index(part, "**Send**") {
				t.Error("the page explains the steps before it says how to start")
			}
			if filepath.Base(page.file) == "README.md" { // its short part about the other way belongs to it
				_, rest, _ := strings.Cut(string(data), "\n## Step by step\n")
				short, _, _ := strings.Cut(rest, "\n## ")
				part += short
			}
			for what, words := range page.says {
				if !strings.Contains(part, words) {
					t.Errorf("the part Quick start does not say %s: %q is missing", what, words)
				}
			}
			known := pageNames(t)
			for _, found := range boldName.FindAllStringSubmatch(part, -1) {
				name := strings.Join(strings.Fields(found[1]), " ")
				if strings.HasPrefix(name, "It") { // the three sentences of README.md, which are no names
					continue
				}
				if !known(name) {
					t.Errorf("the page has no %q", name)
				}
			}
		})
	}

	guide, err := os.ReadFile("../../docs/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	part := quickPart(t, string(guide))
	for _, name := range stepsOfRecordedRun(t) {
		if !strings.Contains(part, "**"+name+"**") {
			t.Errorf("the run shows the step %q, and the guide does not name it", name)
		}
	}
}

// quickPart returns the part about Quick start. It must be the first part of the page that explains something.
func quickPart(t *testing.T, text string) string {
	t.Helper()
	before, rest, ok := strings.Cut(text, "\n## Quick start\n")
	if !ok || strings.Contains(before, "\n## ") {
		t.Fatal("the page does not begin with the part Quick start")
	}
	part, after, _ := strings.Cut(rest, "\n## ")
	if !strings.Contains("\n## "+after, "\n## Step by step\n") {
		t.Error("the part Step by step does not come after Quick start")
	}
	return part
}

// pageNames returns whether a name stands in the page or its modules. In a text that the page puts together, such as
// "Create 12 issues in owner/name", only the fixed words have to be the same.
func pageNames(t *testing.T) func(name string) bool {
	t.Helper()
	exact := map[string]bool{}
	var changing []*regexp.Regexp
	files, err := fs.Glob(web.Files, "*.mjs")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range append(files, "index.html") {
		data, err := web.Files.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if file == "index.html" {
			for _, found := range htmlText.FindAllStringSubmatch(string(data), -1) {
				exact[strings.TrimSpace(found[1])] = true
			}
			continue
		}
		for _, found := range jsText.FindAllStringSubmatch(string(data), -1) {
			exact[found[1]] = true
			fixed := jsChanging.Split(found[2], -1)
			if len(fixed) < 2 || len(letters.FindAllString(strings.Join(fixed, " "), -1)) < 2 {
				continue // too few words to recognize it
			}
			for i := range fixed {
				fixed[i] = regexp.QuoteMeta(fixed[i])
			}
			changing = append(changing, regexp.MustCompile("^"+strings.Join(fixed, ".+")+"$"))
		}
	}
	return func(name string) bool {
		if exact[name] {
			return true
		}
		for _, one := range changing {
			if one.MatchString(name) {
				return true
			}
		}
		return false
	}
}

func TestPageNames(t *testing.T) {
	known := pageNames(t)
	for name, want := range map[string]bool{
		"Send": true, "Use this repo": true, "Create 12 issues in owner/name": true,
		"Create the private repo owner/name and 12 issues in it": true,
		"Send it": false, "Make 12 issues in owner/name": false, "Create 12 tickets": false,
	} {
		if known(name) != want {
			t.Errorf("%q: known is %v, want %v", name, !want, want)
		}
	}
}

// stepsOfRecordedRun lets a Quick start run with the recorded answers and returns the names that the chat gives its steps.
func stepsOfRecordedRun(t *testing.T) []string {
	t.Helper()
	t.Setenv("IDEAMILL_GITHUB_TOKEN", "") // the stand-in needs no token of a person
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	hub, stopHub, err := demo.NewGitHub().Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stopHub(); err != nil {
			t.Error(err)
		}
	}()
	stop, end := context.WithCancel(ctx)
	out, in := io.Pipe()
	done := make(chan error, 1)
	cfg := server.Config{Listen: "127.0.0.1:0", Data: t.TempDir(), LLM: "fake", Model: quickGuideAnswers(t), GitHubURL: hub}
	go func() {
		err := server.Run(stop, cfg, in)
		in.CloseWithError(err)
		done <- err
	}()
	defer func() {
		end()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	}()
	address, _ := demotest.Listen(t, out)
	w := &demotest.Walker{T: t, Ctx: ctx, Base: address}

	var created session.Session
	w.Post("/api/sessions", map[string]string{"title": demo.Title, "mode": "autonomous"}, &created)
	path := "/api/sessions/" + created.ID + "/quick"
	w.Post(path, map[string]string{"text": demo.Idea, "repo": demo.Repo}, nil)
	look := time.NewTicker(20 * time.Millisecond)
	defer look.Stop()
	var run session.Quick
	for w.Get(path, &run); run.State == session.QuickRunning; w.Get(path, &run) {
		select {
		case <-look.C:
		case <-ctx.Done():
			t.Fatalf("the run does not end: %+v", run.Steps)
		}
	}
	if run.State != session.QuickReady {
		t.Fatalf("the run is %q: %s", run.State, run.Reason)
	}

	rules, err := web.Files.ReadFile("quick.mjs")
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string]string{}
	for _, found := range stepName.FindAllStringSubmatch(string(rules), -1) {
		shown[found[1]] = found[2]
	}
	var names []string
	for _, step := range run.Steps {
		if shown[step.Name] == "" {
			t.Errorf("quick.mjs has no name for the step %q", step.Name)
			continue
		}
		names = append(names, shown[step.Name])
	}
	return names
}

// quickGuideAnswers writes the recorded answers of the demo as a run needs them. It asks nothing, so the answer without a
// question comes first. As the first one of a session it also needs the argument against the idea.
func quickGuideAnswers(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "answers.json")
	if err := demo.WriteAnswers(file); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var answers []map[string]any
	if err := json.Unmarshal(data, &answers); err != nil {
		t.Fatal(err)
	}
	answers[1]["against"] = answers[0]["against"]
	if data, err = json.Marshal(answers[1:]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}
