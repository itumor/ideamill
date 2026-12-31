package openspec

import (
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

var (
	// specFileName is fileName with traceability.md, and has the same groups.
	specFileName = regexp.MustCompile(`^(openspec/changes/[a-z0-9-]+/)(?:(proposal|design|tasks|traceability)\.md|specs/([a-z0-9-]+)/spec\.md)$`)

	numberLine = regexp.MustCompile(`^<!-- (R[1-9][0-9]*) -->$`)
	step       = regexp.MustCompile(`^- \*\*(GIVEN|WHEN|THEN|AND)\*\* \S`)
	inCell     = regexp.MustCompile(`^(R[1-9][0-9]*) \S`)
)

// CheckSpecFiles checks the files of a plan with a specification. It has the limits of Check, and
// also wants a number below the text of each requirement, all steps in order and traceability.md.
func CheckSpecFiles(files []File) error { return CheckSpecFilesWithExisting(files, nil) }

// CheckSpecFilesWithExisting is CheckSpecFiles for a repo that has these specifications. A change of one of them can add,
// modify, remove and rename requirements. Refused are a name in two of these parts, a target that does not exist, an
// added name that exists, and a scenario that gets lost while proposal.md does not say why.
func CheckSpecFilesWithExisting(files []File, existing []session.Capability) error {
	known := byName(existing)
	numbers := map[string]bool{}
	var silent []string // requirements without a number in a spec.md
	rules := specRules{
		text: func(f File, name, text string, add report) string {
			var rest []string
			found := 0
			var code codeBlock // an example in it can have a number too
			for _, line := range strings.Split(text, "\n") {
				parts := numberLine.FindStringSubmatch(strings.TrimRight(line, " "))
				if code.has(line) || parts == nil {
					rest = append(rest, line)
					continue
				}
				found++
				if numbers[parts[1]] {
					add(f.Name, "two requirements have the number %s", parts[1])
				}
				numbers[parts[1]] = true
			}
			if found != 1 {
				add(f.Name, "the requirement %q has %d numbers, want 1", name, found)
			}
			return strings.TrimSpace(strings.Join(rest, "\n"))
		},
		steps: checkSteps,
	}
	spec := func(f File, folder string, add report) int {
		if _, exists := known[folder]; !exists {
			return checkSpec(f, folder, rules, add)
		}
		count, names := checkDelta(f, folder, known, proposalOf(files), rules, add)
		silent = append(silent, names...)
		return count
	}
	return checkChange(files, specFileName, known, spec, func(add report) { checkTraceability(files, numbers, silent, add) })
}

// checkSteps wants GIVEN, WHEN and THEN in this order, each once. Only GIVEN can be missing.
func checkSteps(f File, name, body string, add report) {
	var kinds []string
	for line := range strings.Lines(body) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		parts := step.FindStringSubmatch(line)
		switch {
		case parts == nil:
			add(f.Name, "%q in a scenario of %q is no step", line, name)
		case parts[1] != "AND":
			kinds = append(kinds, parts[1])
		case len(kinds) == 0:
			add(f.Name, "a scenario of %q starts with AND", name)
		}
	}
	if len(kinds) > 0 && kinds[0] == "GIVEN" {
		kinds = kinds[1:]
	}
	if !slices.Equal(kinds, []string{"WHEN", "THEN"}) {
		add(f.Name, "a scenario of %q has no WHEN and THEN in this order", name)
	}
}

// checkTraceability wants a table with five cells in each row that names exactly these requirements: those with a number
// by it, and the silent ones, which have none in a spec.md, by their name.
func checkTraceability(files []File, numbers map[string]bool, silent []string, add report) {
	i := slices.IndexFunc(files, func(f File) bool { return strings.HasSuffix(f.Name, "/traceability.md") })
	if i < 0 {
		add("traceability.md", "the file is missing")
		return
	}
	f := files[i]
	if !strings.HasPrefix(f.Text, "# Traceability\n") {
		add(f.Name, "the first line is not %q", "# Traceability")
	}
	named := map[string]bool{}
	row := 0
	for line := range strings.Lines(f.Text) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "|") {
			continue
		}
		row++
		cells := cellsOf(line)
		if len(cells) != 5 {
			add(f.Name, "the row %q has %d cells, want 5", line, len(cells))
			continue
		}
		if row <= 2 { // the names of the columns and the line below them
			continue
		}
		parts := inCell.FindStringSubmatch(cells[1])
		if parts != nil && !numbers[parts[1]] {
			_, name, _ := strings.Cut(cells[1], " ")
			if slices.ContainsFunc(silent, func(s string) bool { return cell(s) == name }) {
				named[name] = true
				continue
			}
		}
		if parts == nil || !numbers[parts[1]] {
			add(f.Name, "the row %q names no requirement of a spec.md", line)
			continue
		}
		named[parts[1]] = true
	}
	for number := range numbers {
		if !named[number] {
			add(f.Name, "the requirement %s is missing", number)
		}
	}
	for _, name := range silent {
		if !named[cell(name)] {
			add(f.Name, "the requirement %q is missing", name)
		}
	}
}

// cellsOf splits a row of a table at each pipe without a backslash.
func cellsOf(row string) []string {
	var cells []string
	start := 1
	for i := 1; i < len(row); i++ {
		switch row[i] {
		case '\\':
			i++
		case '|':
			cells = append(cells, strings.TrimSpace(row[start:i]))
			start = i + 1
		}
	}
	return cells
}
