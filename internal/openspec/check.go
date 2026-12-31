package openspec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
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
func Check(files []File) error { return checkFiles(files, nil) }

// checkFiles is Check for a repo that has these specifications.
func checkFiles(files []File, known existingSpecs) error {
	return checkChange(files, fileName, known, func(f File, folder string, add report) int {
		if _, exists := known[folder]; exists {
			found, _ := checkDelta(f, folder, known, proposalOf(files), plainRules, add)
			return found
		}
		return checkSpec(f, folder, plainRules, add)
	})
}

// checkChange checks what holds for every change. names says how a file can be called, with the
// groups of fileName, known has the specifications of the repo, spec checks the spec.md of a folder
// and returns the number of its requirements, and each of more checks something else after that.
func checkChange(files []File, names *regexp.Regexp, known existingSpecs, spec func(f File, folder string, add report) int, more ...func(report)) error {
	var problems []error
	add := func(name, format string, args ...any) {
		problems = append(problems, fmt.Errorf("%s: %s", name, fmt.Sprintf(format, args...)))
	}
	texts := map[string]string{}
	folder := ""
	var specs, listed, modified []string // folders with a spec.md, and what proposal.md lists as new and as modified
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
				if kind == "proposal" && strings.Contains(f.Text, "\n"+modifiedHeading+"\n") {
					want = slices.Insert(slices.Clone(want), slices.Index(want, "### New Capabilities")+1, modifiedHeading)
				}
				checkHeadings(f, want, add)
			}
			switch kind {
			case "proposal":
				listed, modified = checkCapabilities(f, add)
			case "tasks":
				checkTasks(f, add)
			}
			continue
		}
		specs = append(specs, parts[3])
		requirements += spec(f, parts[3], add)
	}
	for _, kind := range []string{"proposal", "design", "tasks"} {
		if _, ok := texts[folder+kind+".md"]; !ok {
			add(kind+".md", "the file is missing")
		}
	}
	var fresh, existing []string
	for _, folder := range specs {
		if _, exists := known[folder]; exists {
			existing = append(existing, folder)
		} else {
			fresh = append(fresh, folder)
		}
	}
	for _, list := range [][]string{fresh, existing, listed, modified} {
		slices.Sort(list)
	}
	if !slices.Equal(fresh, listed) {
		add("proposal.md", "the new capabilities are %q, but there is a spec.md for %q", listed, fresh)
	}
	if !slices.Equal(existing, modified) {
		add("proposal.md", "the modified capabilities are %q, but there is a spec.md for %q", modified, existing)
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

// checkCapabilities returns the capabilities that proposal.md lists as new and as modified.
func checkCapabilities(f File, add report) (news, modified []string) {
	_, rest, _ := strings.Cut(f.Text, "\n### New Capabilities\n")
	rest, _, _ = strings.Cut(rest, "\n## ")
	rest, changed, ok := strings.Cut(rest, "\n"+modifiedHeading+"\n")
	if ok && strings.TrimSpace(rest) == noCapability {
		rest = ""
	}
	return capabilitiesIn(f, rest, add), capabilitiesIn(f, changed, add)
}

func capabilitiesIn(f File, rest string, add report) []string {
	var keys []string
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

// checkSpec checks the spec.md of a new capability and returns the number of requirements.
func checkSpec(f File, folder string, rules specRules, add report) int {
	if !strings.HasPrefix(f.Text, "# Spec Delta\n") {
		add(f.Name, "the first line is not %q", "# Spec Delta")
	}
	parts := sections(f.Text, "## ")
	for _, part := range parts {
		if !slices.Contains([]string{modifiedPart, removedPart, renamedPart}, part.title) {
			continue
		}
		for _, name := range targetsIn(part) {
			add(f.Name, "the requirement %q does not exist: the repo has no %s", name, fileOf(folder))
		}
	}
	if len(parts) != 2 || parts[0].title != "Purpose" || parts[1].title != addedPart {
		add(f.Name, "the parts are not Purpose and ADDED Requirements")
		return 0
	}
	if n := length(parts[0].body); n < minPurpose {
		add(f.Name, "the purpose has %d characters and needs %d", n, minPurpose)
	}
	return len(checkRequirements(f, parts[1].body, map[string]bool{}, rules, add))
}

// checkRequirements checks whole requirements and returns them with their names. names has those that were there before.
func checkRequirements(f File, part string, names map[string]bool, rules specRules, add report) []section {
	found := sections(part, "### ")
	if len(found) == 0 {
		add(f.Name, "there is no requirement")
	}
	for i, r := range found {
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
		found[i].title = name
		text, scenarios := splitSections(r.body, "#### ")
		text = rules.text(f, name, text, add)
		switch n := length(text); {
		case n == 0:
			add(f.Name, "the requirement %q is empty", name)
		case n > maxRequirement:
			add(f.Name, "the requirement %q has %d characters, at most %d are allowed", name, n, maxRequirement)
		}
		if !duty.MatchString(text) {
			add(f.Name, "the requirement %q has neither SHALL nor MUST", name)
		}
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
	return found
}

// The parts of the spec.md of a change.
const (
	addedPart    = "ADDED Requirements"
	modifiedPart = "MODIFIED Requirements"
	removedPart  = "REMOVED Requirements"
	renamedPart  = "RENAMED Requirements"
)

var (
	removedReason    = regexp.MustCompile(`(?m)^\*\*Reason\*\*: \S`)
	removedMigration = regexp.MustCompile(`(?m)^\*\*Migration\*\*: \S`)
	renamedLine      = regexp.MustCompile("^- (FROM|TO): `### Requirement: (\\S.*)`$")
)

// targetsIn returns the names of the existing requirements that a part changes.
func targetsIn(part section) []string {
	var names []string
	if part.title == renamedPart {
		for line := range strings.Lines(part.body) {
			if parts := renamedLine.FindStringSubmatch(strings.TrimSpace(line)); parts != nil && parts[1] == "FROM" {
				names = append(names, parts[2])
			}
		}
		return names
	}
	for _, r := range sections(part.body, "### ") {
		names = append(names, strings.TrimSpace(strings.TrimPrefix(r.title, "Requirement:")))
	}
	return names
}

func proposalOf(files []File) string {
	for _, f := range files {
		if strings.HasSuffix(f.Name, "/proposal.md") {
			return f.Text
		}
	}
	return ""
}

// checkDelta checks the spec.md of a capability that the repo has. It returns the number of requirements, and the names
// of those that stand there without a text: the removed ones and the ones that only get a new name.
func checkDelta(f File, folder string, known existingSpecs, proposal string, rules specRules, add report) (count int, silent []string) {
	if !strings.HasPrefix(f.Text, "# Spec Delta\n") {
		add(f.Name, "the first line is not %q", "# Spec Delta")
	}
	if why := known[folder].Unread; why != "" {
		add(f.Name, "nobody can check the change, because %s was not read: %s", fileOf(folder), why)
	}
	bodies := map[string]string{}
	for _, part := range sections(f.Text, "## ") {
		switch _, twice := bodies[part.title]; {
		case part.title == "Purpose":
			add(f.Name, "the capability exists already, so it gets no Purpose")
			continue
		case !slices.Contains([]string{addedPart, modifiedPart, removedPart, renamedPart}, part.title):
			add(f.Name, "%q is no part of a specification", part.title)
			continue
		case twice:
			add(f.Name, "the part %q is there twice", part.title)
			continue
		}
		bodies[part.title] = part.body
	}
	if len(bodies) == 0 {
		add(f.Name, "there is no part with requirements")
	}
	// Each name stands in one part. Only the new name of a renamed requirement can stand below MODIFIED too.
	parts := map[string]string{}
	take := func(name, part string) {
		key := scenarioKey(name)
		if was, taken := parts[key]; taken && was != part {
			add(f.Name, "the requirement %q stands in two parts: %s and %s", name, was, part)
		}
		parts[key] = part
	}
	target := func(name string) (session.ExistingRequirement, bool) {
		old, ok := known.find(folder, name)
		if !ok {
			add(f.Name, "the requirement %q does not exist in %s", name, fileOf(folder))
		}
		return old, ok
	}

	from := map[string]string{} // new name -> old name
	var renamed []string
	if body, ok := bodies[renamedPart]; ok {
		old := ""
		for line := range strings.Lines(body) {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			parts := renamedLine.FindStringSubmatch(line)
			if parts == nil || (parts[1] == "TO") != (old != "") {
				add(f.Name, "%q is not one of a pair of FROM and TO", line)
				old = ""
				continue
			}
			name := parts[2]
			if parts[1] == "FROM" {
				old = name
				target(name)
				take(name, renamedPart)
				if slices.ContainsFunc(renamed, func(n string) bool { return from[n] == name }) {
					add(f.Name, "the requirement %q is renamed twice", name)
				}
				continue
			}
			switch {
			case name == old:
				add(f.Name, "the requirement %q is renamed to its own name", name)
			case !sameName(name, old) && known.has(folder, name):
				add(f.Name, "the new name %q exists already in %s", name, fileOf(folder))
			}
			if _, twice := from[name]; twice {
				add(f.Name, "two requirements get the name %q", name)
			}
			from[name] = old
			renamed = append(renamed, name)
			old = ""
		}
		if old != "" {
			add(f.Name, "the requirement %q is renamed, but there is no new name", old)
		}
		if len(renamed) == 0 {
			add(f.Name, "there is no requirement below %q", renamedPart)
		}
	}

	whole := map[string]bool{}
	if body, ok := bodies[modifiedPart]; ok {
		for _, r := range checkRequirements(f, body, map[string]bool{}, rules, add) {
			count++
			whole[r.title] = true
			name := r.title
			if old, ok := from[name]; ok {
				name = old
			} else {
				take(name, modifiedPart)
			}
			old, ok := target(name)
			if !ok {
				continue
			}
			var scenarios []string
			for _, s := range sections(r.body, "#### ") {
				scenarios = append(scenarios, strings.TrimPrefix(s.title, "Scenario:"))
			}
			for _, lost := range lostScenarios(old, scenarios) {
				if !strings.Contains(proposal, "\n- "+goesAway(folder, r.title, lost)) {
					add(f.Name, "the requirement %q loses the scenario %q, and proposal.md gives no reason", r.title, lost)
				}
			}
		}
	}
	for _, name := range renamed {
		count++
		if !whole[name] {
			silent = append(silent, name)
			take(name, renamedPart)
		} else {
			count-- // it was counted below MODIFIED
			parts[scenarioKey(name)] = modifiedPart
		}
	}
	if body, ok := bodies[addedPart]; ok {
		for _, r := range checkRequirements(f, body, map[string]bool{}, rules, add) {
			count++
			take(r.title, addedPart)
			if known.has(folder, r.title) {
				add(f.Name, "the requirement %q is added, but exists already in %s", r.title, fileOf(folder))
			}
		}
	}
	if body, ok := bodies[removedPart]; ok {
		found := sections(body, "### ")
		if len(found) == 0 {
			add(f.Name, "there is no requirement below %q", removedPart)
		}
		for i, name := range targetsIn(section{removedPart, body}) {
			count++
			silent = append(silent, name)
			if slices.Index(silent, name) < len(silent)-1 {
				add(f.Name, "the requirement %q is removed twice", name)
			}
			target(name)
			take(name, removedPart)
			if !removedReason.MatchString(found[i].body) || !removedMigration.MatchString(found[i].body) {
				add(f.Name, "the requirement %q is removed without a Reason and a Migration", name)
			}
		}
	}
	return count, silent
}

type section struct{ title, body string }

// sections returns what stands below each line that starts with mark.
func sections(text, mark string) []section {
	_, out := splitSections(text, mark)
	return out
}

// splitSections also returns what stands before the first of these lines. A line in a block of code is no heading.
func splitSections(text, mark string) (before string, out []section) {
	var code codeBlock
	var body []string
	flush := func() {
		if part := strings.TrimSpace(strings.Join(body, "\n")); len(out) > 0 {
			out[len(out)-1].body = part
		} else {
			before = part
		}
		body = nil
	}
	for _, line := range strings.Split(text, "\n") {
		if !code.has(line) && strings.HasPrefix(line, mark) {
			flush()
			out = append(out, section{title: strings.TrimSpace(strings.TrimPrefix(line, mark))})
			continue
		}
		body = append(body, line)
	}
	flush()
	return before, out
}
