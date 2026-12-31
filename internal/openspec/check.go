package openspec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	minPurpose     = 50  // characters of a Purpose, at least
	maxRequirement = 500 // characters of a requirement, at most
)

var (
	// fileName is every name that a file of a change can have. None of them leaves the folder.
	fileName = regexp.MustCompile(`^(openspec/changes/[a-z0-9-]+/)(?:(proposal|design|tasks)\.md|specs/([a-z0-9-]+)/spec\.md)$`)

	newCapability = regexp.MustCompile("^- `([a-z0-9-]+)`: \\S")
	taskGroup     = regexp.MustCompile(`^## [0-9]+\. \S`)
	taskItem      = regexp.MustCompile(`^- \[ \] [0-9]+\.[0-9]+ \S`)
	duty          = regexp.MustCompile(`\b(SHALL|MUST)\b`)
	whenStep      = regexp.MustCompile(`(?m)^- \*\*WHEN\*\* \S`)
	thenStep      = regexp.MustCompile(`(?m)^- \*\*THEN\*\* \S`)
)

var headings = map[string][]string{
	"proposal": {"# Proposal", "## Why", "## What Changes", "## Capabilities", "### New Capabilities", "## Impact"},
	"design":   {"# Design", "## Context", "## Goals / Non-Goals", "## Decisions", "## Risks / Trade-offs"},
	"tasks":    {"# Tasks"},
}

// Check checks the files of one change against the rules of docs/reference/openspec-format.md,
// also those of --strict. The error names everything that is wrong.
func Check(files []File) error {
	return checkChange(files, fileName, func(f File, add report) int { return checkSpec(f, plainRules, add) })
}

// checkChange checks what holds for every change. names says how a file can be called, with the
// groups of fileName, spec checks a spec.md and returns the number of its requirements, and each
// of more checks something else after that.
func checkChange(files []File, names *regexp.Regexp, spec func(File, report) int, more ...func(report)) error {
	var problems []error
	add := func(name, format string, args ...any) {
		problems = append(problems, fmt.Errorf("%s: %s", name, fmt.Sprintf(format, args...)))
	}
	texts := map[string]string{}
	folder := ""
	var specs, listed []string
	requirements := 0
	for _, f := range files {
		parts := names.FindStringSubmatch(f.Name)
		if parts == nil {
			add(fmt.Sprintf("%q", f.Name), "this is not the name of a file of a change")
			continue
		}
		if folder == "" {
			folder = parts[1]
		}
		if parts[1] != folder {
			add(f.Name, "the file belongs to another change")
		}
		if _, ok := texts[f.Name]; ok {
			add(f.Name, "the file is there twice")
		}
		texts[f.Name] = f.Text
		if kind := parts[2]; kind != "" {
			if want := headings[kind]; want != nil {
				checkHeadings(f, want, add)
			}
			switch kind {
			case "proposal":
				listed = checkCapabilities(f, add)
			case "tasks":
				checkTasks(f, add)
			}
			continue
		}
		specs = append(specs, parts[3])
		requirements += spec(f, add)
	}
	for _, kind := range []string{"proposal", "design", "tasks"} {
		if _, ok := texts[folder+kind+".md"]; !ok {
			add(kind+".md", "the file is missing")
		}
	}
	slices.Sort(specs)
	slices.Sort(listed)
	if !slices.Equal(specs, listed) {
		add("proposal.md", "the new capabilities are %q, but there is a spec.md for %q", listed, specs)
	}
	if requirements == 0 {
		add("specs", "the change has no requirement")
	}
	for _, check := range more {
		check(add)
	}
	return errors.Join(problems...)
}

type report func(name, format string, args ...any)

// checkHeadings wants each heading once, in this order, and a text below each of the second level.
func checkHeadings(f File, want []string, add report) {
	var got []string
	for line := range strings.Lines(f.Text) {
		if line = strings.TrimSpace(line); slices.Contains(want, line) {
			got = append(got, line)
		}
	}
	if !slices.Equal(got, want) {
		add(f.Name, "the headings are %q, want %q", got, want)
	}
	for _, s := range sections(f.Text, "## ") {
		if s.body == "" {
			add(f.Name, "nothing stands below %q", s.title)
		}
	}
}

func checkCapabilities(f File, add report) []string {
	var keys []string
	_, rest, _ := strings.Cut(f.Text, "\n### New Capabilities\n")
	rest, _, _ = strings.Cut(rest, "\n## ")
	for line := range strings.Lines(rest) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if parts := newCapability.FindStringSubmatch(line); parts != nil {
			keys = append(keys, parts[1])
		} else {
			add(f.Name, "%q does not name a capability", line)
		}
	}
	return keys
}

func checkTasks(f File, add report) {
	items := 0
	for line := range strings.Lines(f.Text) {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || line == "# Tasks" || taskGroup.MatchString(line):
		case taskItem.MatchString(line):
			items++
		default:
			add(f.Name, "%q is neither a group nor an item", line)
		}
	}
	if items == 0 {
		add(f.Name, "there is no task")
	}
}

// specRules is what differs between a plan with and without a specification.
type specRules struct {
	text  func(f File, name, text string, add report) string // returns the text that counts
	steps func(f File, name, body string, add report)        // checks the steps of a scenario
}

var plainRules = specRules{
	text: func(_ File, _, text string, _ report) string { return text },
	steps: func(f File, name, body string, add report) {
		if !whenStep.MatchString(body) || !thenStep.MatchString(body) {
			add(f.Name, "a scenario of %q has no WHEN and THEN", name)
		}
	},
}

// checkSpec returns the number of requirements.
func checkSpec(f File, rules specRules, add report) int {
	if !strings.HasPrefix(f.Text, "# Spec Delta\n") {
		add(f.Name, "the first line is not %q", "# Spec Delta")
	}
	parts := sections(f.Text, "## ")
	if len(parts) != 2 || parts[0].title != "Purpose" || parts[1].title != "ADDED Requirements" {
		add(f.Name, "the parts are not Purpose and ADDED Requirements")
		return 0
	}
	if n := length(parts[0].body); n < minPurpose {
		add(f.Name, "the purpose has %d characters and needs %d", n, minPurpose)
	}
	found := sections(parts[1].body, "### ")
	if len(found) == 0 {
		add(f.Name, "there is no requirement")
	}
	names := map[string]bool{}
	for _, r := range found {
		name, ok := strings.CutPrefix(r.title, "Requirement:")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			add(f.Name, "%q does not name a requirement", r.title)
		}
		if key := strings.ToLower(name); names[key] {
			add(f.Name, "two requirements have the name %q", name)
		} else {
			names[key] = true
		}
		text, _, _ := strings.Cut("\n"+r.body, "\n#### ")
		text = rules.text(f, name, strings.TrimSpace(text), add)
		switch n := length(text); {
		case n == 0:
			add(f.Name, "the requirement %q is empty", name)
		case n > maxRequirement:
			add(f.Name, "the requirement %q has %d characters, at most %d are allowed", name, n, maxRequirement)
		}
		if !duty.MatchString(text) {
			add(f.Name, "the requirement %q has neither SHALL nor MUST", name)
		}
		scenarios := sections(r.body, "#### ")
		if len(scenarios) == 0 {
			add(f.Name, "the requirement %q has no scenario", name)
		}
		for _, s := range scenarios {
			if title, ok := strings.CutPrefix(s.title, "Scenario:"); !ok || strings.TrimSpace(title) == "" {
				add(f.Name, "%q does not name a scenario", s.title)
			}
			rules.steps(f, name, s.body, add)
		}
	}
	return len(found)
}

type section struct{ title, body string }

// sections returns what stands below each line that starts with mark.
func sections(text, mark string) []section {
	var out []section
	for i, part := range strings.Split("\n"+text, "\n"+mark) {
		if i == 0 {
			continue
		}
		title, body, _ := strings.Cut(part, "\n")
		out = append(out, section{strings.TrimSpace(title), strings.TrimSpace(body)})
	}
	return out
}
