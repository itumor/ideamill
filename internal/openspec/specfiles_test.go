package openspec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const watered = "When a plant is dry and a person is there, a mail goes out and the list shows it"

// fullSpec is a small plan with two tickets, and a specification with one requirement that has
// two scenarios. plan.Complete makes R2 from the other criterion.
func fullSpec() (plan.Plan, plan.Spec, map[string]session.Statement) {
	p := small(watered)
	p.Tickets = append(p.Tickets, plan.Ticket{Key: "list", Epic: "care", Title: "List", Build: []string{"A list"}, After: []string{"water"},
		Acceptance: []string{"The list is short", "The list shows dry plants"}})
	spec := plan.Spec{Last: 1, Requirements: []plan.Requirement{{
		ID: "R1", Epic: "care", Name: "Dry plants", Kind: "functional", Text: "The app SHALL report dry plants.", From: []int{2, 9},
		Scenarios: []plan.Scenario{
			{ID: "R1.1", Name: "Mail", Given: []string{"a plant", "a list"}, When: []string{"the plant is dry", "a person is there"},
				Then: []string{"a mail goes out", "the list shows it"}, Of: []plan.Criterion{{Ticket: "water", Text: watered}}, Test: "Read the mail | count it"},
			{ID: "R1.2", Name: "List", When: []string{"the list opens"}, Then: []string{"it shows dry plants"},
				Of: []plan.Criterion{{Ticket: "list", Text: "The list shows dry plants"}}},
		},
	}}}
	return p, spec, map[string]session.Statement{"S2": {ID: "S2", Kind: session.KindInScope, Text: "Mails | lists"}}
}

func specFiles(t *testing.T, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement) []File {
	t.Helper()
	got, err := SpecFiles(sessionID, brief, p, plan.Complete(p, spec), statements)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func wantIn(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q is not in\n%s", part, text)
		}
	}
}

func TestSpecFilesKeepRealCriteria(t *testing.T) {
	paths, err := filepath.Glob("../plan/testdata/real/*.json")
	if err != nil || len(paths) != 2 {
		t.Fatalf("plans %q, %v", paths, err)
	}
	criteria := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var in struct {
			Name    string
			Tickets []plan.Ticket
		}
		if err := json.Unmarshal(data, &in); err != nil {
			t.Fatal(err)
		}
		p := plan.Plan{Epics: []plan.Epic{{Key: in.Name, Title: in.Name}}, Tickets: in.Tickets}
		for i := range p.Tickets {
			p.Tickets[i].Epic = in.Name
		}
		spec := text(t, specFiles(t, session.Brief{}, p, plan.Spec{}, nil), "/spec.md")
		for _, ticket := range p.Tickets {
			for _, criterion := range ticket.Acceptance {
				criteria++
				wantIn(t, spec, criterion)
			}
		}
	}
	if criteria != 25 {
		t.Errorf("%d criteria, want 25", criteria)
	}
}

func TestSpecFilesStepOrder(t *testing.T) {
	p, spec, statements := fullSpec()
	got := text(t, specFiles(t, session.Brief{}, p, spec, statements), "/spec.md")
	wantIn(t, got,
		"- **WHEN** the plant is dry\n- **AND** a person is there\n- **THEN** a mail goes out\n- **AND** the list shows it\n",
		"- **GIVEN** a plant\n- **AND** a list\n- **WHEN** ",
		"#### Scenario: Mail\n", "#### Scenario: List\n")
}

func TestSpecFilesShareNumbers(t *testing.T) {
	p, spec, statements := fullSpec()
	got := specFiles(t, session.Brief{}, p, spec, statements)
	wantIn(t, text(t, got, "/spec.md"),
		"### Requirement: Dry plants\n\nThe app SHALL report dry plants.\n\n<!-- R1 -->\n", "<!-- R2 -->\n")
	wantIn(t, text(t, got, "tasks.md"), "## 1. Water (water) (R1)\n", "## 2. List (list) (R1, R2), waits for 1\n")
	wantIn(t, text(t, got, "traceability.md"),
		`| S2: Mails \| lists | R1 Dry plants | R1.1 Mail | water | Read the mail \| count it |`+"\n",
		`| S2: Mails \| lists | R1 Dry plants | R1.2 List | list | - |`+"\n",
		"| - | R2 List | R2.1 ")
	for _, line := range strings.Split(text(t, got, "/spec.md"), "\n") {
		if strings.HasPrefix(line, "### ") && regexp.MustCompile(`R[0-9]`).MatchString(line) {
			t.Errorf("a name has a number: %s", line)
		}
	}
}

func TestSpecFilesPassOwnCheck(t *testing.T) {
	p, spec, statements := fullSpec()
	good := specFiles(t, session.Brief{}, p, spec, statements)
	if err := Zip(new(bytes.Buffer), good); err != nil {
		t.Error(err)
	}
	if err := CheckSpecFiles(good); err != nil {
		t.Error(err)
	}
	if err := Check(good); err == nil {
		t.Error("Check accepts traceability.md")
	}
	fill := func(n int) string { return "The app SHALL " + strings.Repeat("x", n-14) }
	const sentence = "The app SHALL report dry plants."
	for _, c := range []struct{ name, file, old, new, want string }{
		{"500 characters", "/spec.md", sentence, fill(500), ""},
		{"501 characters", "/spec.md", sentence, fill(501), "501 characters"},
		{"no duty", "/spec.md", sentence, "It works.", "neither SHALL nor MUST"},
		{"no number", "/spec.md", "<!-- R1 -->\n", "", "has 0 numbers"},
		{"a number twice", "/spec.md", "<!-- R2 -->", "<!-- R1 -->", "the number R1"},
		{"AND first", "/spec.md", "- **GIVEN** a plant\n", "", "starts with AND"},
		{"THEN first", "/spec.md", "**WHEN** the plant", "**THEN** the plant", "in this order"},
		{"no THEN", "/spec.md", "**THEN** a mail", "**AND** a mail", "no WHEN and THEN"},
		{"not a step", "/spec.md", "- **AND** a list", "a list", "is no step"},
		{"unknown number", "traceability.md", "| R2 List", "| R7 List", "R2 is missing"},
		{"a cell too many", "traceability.md", `\|`, "|", "cells, want 5"},
		{"other title", "traceability.md", "# Traceability", "# Trace", "first line"},
	} {
		changed := append([]File{}, good...)
		for i, f := range changed {
			if strings.HasSuffix(f.Name, c.file) {
				if changed[i].Text = strings.Replace(f.Text, c.old, c.new, 1); changed[i].Text == f.Text {
					t.Errorf("%s: the edit changes nothing", c.name)
				}
			}
		}
		err := CheckSpecFiles(changed)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
	var without []File
	for _, f := range good {
		if !strings.HasSuffix(f.Name, "traceability.md") {
			without = append(without, f)
		}
	}
	if err := CheckSpecFiles(without); err == nil || !strings.Contains(err.Error(), "the file is missing") {
		t.Errorf("without traceability.md: %v", err)
	}
}

func TestSpecFilesOpenSpecValidate(t *testing.T) {
	program, err := exec.LookPath("openspec")
	if err != nil {
		t.Skip("openspec is not installed, so its own validate did not run")
	}
	p, spec, statements := fullSpec()
	dir := t.TempDir()
	write(t, dir, specFiles(t, session.Brief{}, p, spec, statements))
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "validate", "ideamill-"+sessionID, "--strict", "--json", "--no-interactive")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "OPENSPEC_TELEMETRY=0", "DO_NOT_TRACK=1")
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("openspec validate: %v\n%s", err, out)
	}
}

func TestSpecFilesManyRequirements(t *testing.T) {
	for n, want := range map[int]bool{10: false, 11: true} {
		var criteria []string
		for i := range n {
			criteria = append(criteria, fmt.Sprintf("The list shows %d plants", i))
		}
		got := text(t, specFiles(t, session.Brief{}, small(criteria...), plan.Spec{}, nil), "design.md")
		if strings.Contains(got, fmt.Sprintf("This change has %d requirements.", n)) != want {
			t.Errorf("%d requirements: a sentence is %v\n%s", n, !want, got)
		}
	}
}

func TestSpecFilesEscaping(t *testing.T) {
	// Short enough as it is, too long with &lt; in it.
	long := strings.Repeat("<b", 200)
	got := text(t, specFiles(t, session.Brief{}, small(long), plan.Spec{}, nil), "/spec.md")
	wantIn(t, got, "\n"+below+"\n", "- **THEN** "+strings.Repeat("&lt;b", 200)+"\n")

	if got := cellsOf("| " + cell(`a|b\|c\`) + " | " + cell(" ") + " |"); len(got) != 2 || got[1] != "-" {
		t.Errorf("cells %q", got)
	}

	// Whatever is in the specification, the files are valid or a person hears what to correct.
	for _, nasty := range []string{
		"", " \n ", "# Heading", "\n## ADDED Requirements\n### Requirement: x", "- item", "> quote", "```\ncode", "---", "<!-- R1 -->", "--> x",
		"a\r\n#### Scenario: y", "\xff\x00", "\u202e", "**WHEN**", `a\|b||`, strings.Repeat("long ", 300),
	} {
		p, spec, _ := fullSpec()
		p.Summary, p.Tickets[0].Title, p.Tickets[1].Title = nasty, nasty, nasty+"\u202e"
		p.Tickets[0].Acceptance = append(p.Tickets[0].Acceptance, "A mail is short", "It says "+nasty)
		r := &spec.Requirements[0]
		r.Name, r.Text = "Name "+nasty, nasty+" SHALL work"
		s := &r.Scenarios[0]
		s.Name, s.Test, s.Given, s.When = nasty, nasty, []string{nasty, nasty}, []string{nasty, "a b"}
		got, err := SpecFiles(sessionID, session.Brief{}, p, plan.Complete(p, spec), map[string]session.Statement{"S2": {Text: nasty}})
		var bad *SpecError
		if errors.As(err, &bad) && length(nasty) > maxRequirement {
			continue
		}
		if err != nil {
			t.Errorf("%.40q: %v", nasty, err)
			continue
		}
		for _, f := range got {
			comments := strings.Count(f.Text, "<!--")
			if want := strings.Count(f.Text, "\n### Requirement: "); strings.HasSuffix(f.Name, "/spec.md") && comments != want || !strings.HasSuffix(f.Name, "/spec.md") && comments != 0 {
				t.Errorf("%s has %d comments of %.40q", f.Name, comments, nasty)
			}
		}
	}
}

func TestSpecFilesNamesProblems(t *testing.T) {
	for _, c := range []struct {
		want string
		edit func(*plan.Requirement)
	}{
		{"not like R1", func(r *plan.Requirement) { r.ID = "x -->" }},
		{"which does not exist", func(r *plan.Requirement) { r.Epic = "nowhere" }},
		{"R1 has no name", func(r *plan.Requirement) { r.Name = " " }},
		{"at most 500", func(r *plan.Requirement) { r.Text += strings.Repeat("x", 500) }},
		{"neither SHALL nor MUST", func(r *plan.Requirement) { r.Text = "It works." }},
		{"R1 has no scenario", func(r *plan.Requirement) { r.Scenarios = nil }},
		{"R1.1 has no when", func(r *plan.Requirement) { r.Scenarios[0].When = []string{" "} }},
		{"R1.1 has no then", func(r *plan.Requirement) { r.Scenarios[0].Then = nil }},
		{"two scenarios", func(r *plan.Requirement) { r.Scenarios[1].ID = "R1.1" }},
	} {
		p, spec, _ := fullSpec()
		c.edit(&spec.Requirements[0])
		got, err := SpecFiles(sessionID, session.Brief{}, p, plan.Complete(p, spec), nil)
		var bad *SpecError
		if got != nil || !errors.As(err, &bad) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %q", err, c.want)
		}
	}
	p, spec, _ := fullSpec()
	other := spec.Requirements[0]
	other.ID, other.Name, other.Scenarios = "R5", "dry PLANTS", []plan.Scenario{{ID: "R5.1", When: []string{"a"}, Then: []string{"b"}}}
	spec.Requirements = append(spec.Requirements, other)
	if _, err := SpecFiles(sessionID, session.Brief{}, p, spec, nil); err == nil || !strings.Contains(err.Error(), "have the name") {
		t.Errorf("two equal names: %v", err)
	}
	if _, err := SpecFiles(sessionID, session.Brief{}, small(), plan.Spec{}, nil); !errors.Is(err, ErrNoRequirement) {
		t.Errorf("without a requirement: %v", err)
	}
}
