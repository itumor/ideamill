package openspec

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const limitsText = "# jobs Specification\r\n" + `
## Purpose
Jobs cost money, and this capability keeps the cost below what a person wants to pay.

## Requirements

### Requirement: Daily limit
The system SHALL refuse a new job when the limit of the day is reached.

<!-- R7 -->

#### Scenario: Limit reached
- **GIVEN** a limit for the day
- **WHEN** the cost of today equals the limit
- **AND** a job waits
- **THEN** no new job starts,
  and nothing is lost

#### Scenario: Limit
- **WHEN** a day begins
- **THEN** the cost is 0

### Requirement: Old list
The system SHALL list old jobs.

` + "```markdown\n### Requirement: Only an example\n```" + `

#### Scenario: Two cases
- **WHEN** a job is old
- **THEN** it is listed
- **WHEN** a job is new
- **THEN** it is not

## Notes
### Requirement: Not one
Text.
`

func jobs() []session.Capability { return []session.Capability{Parse("jobs", limitsText)} }

func TestParseSpecification(t *testing.T) {
	c := Parse("jobs", limitsText)
	if c.Name != "jobs" || !strings.HasPrefix(c.Purpose, "Jobs cost money") || strings.Contains(c.Purpose, "Requirement") {
		t.Errorf("name %q, purpose %q", c.Name, c.Purpose)
	}
	if len(c.Requirements) != 2 {
		t.Fatalf("%d requirements: %+v", len(c.Requirements), c.Requirements)
	}
	daily, list := c.Requirements[0], c.Requirements[1]
	if daily.Name != "Daily limit" || daily.Text != "The system SHALL refuse a new job when the limit of the day is reached." {
		t.Errorf("got %q with %q", daily.Name, daily.Text)
	}
	if len(daily.Scenarios) != 2 || daily.Scenarios[0].Name != "Limit reached" || daily.Scenarios[1].Name != "Limit" {
		t.Fatalf("scenarios %+v", daily.Scenarios)
	}
	s := daily.Scenarios[0]
	if !slices.Equal(s.Given, []string{"a limit for the day"}) || !slices.Equal(s.When, []string{"the cost of today equals the limit", "a job waits"}) ||
		!slices.Equal(s.Then, []string{"no new job starts, and nothing is lost"}) || s.Text != "" {
		t.Errorf("steps %+v", s)
	}
	if !strings.Contains(list.Text, "Only an example") {
		t.Errorf("a heading in a block of code is not text: %q", list.Text)
	}
	// Two cases in one scenario would mean something else as one list of conditions and one of results.
	if s := list.Scenarios[0]; len(s.When) != 0 || !strings.Contains(s.Text, "a job is new") {
		t.Errorf("two cases: %+v", s)
	}

	for text, want := range map[string]bool{
		"- **When** a\n- **Then** b":            true,
		"* WHEN: a\n* THEN: b":                  true,
		"WHEN a\nTHEN b":                        true,
		"- **WHEN** a":                          false,
		"- **AND** a\n- **WHEN** b":             false,
		"- **THEN** a\n- **WHEN** b":            false,
		"- **WHEN** a\n- **THEN** b:\n  - one":  false,
		"- **WHEN** a\n- **THEN** b\nMore text": false,
	} {
		c := Parse("x", "## Requirements\n### Requirement: A\nIt SHALL.\n#### Scenario: S\n"+text)
		s := c.Requirements[0].Scenarios[0]
		if (s.Text == "") != want || want && (!slices.Equal(s.When, []string{"a"}) || !slices.Equal(s.Then, []string{"b"})) || !want && s.Text != text {
			t.Errorf("%q: %+v", text, s)
		}
	}
	if c := Parse("empty", ""); c.Name != "empty" || len(c.Requirements) != 0 {
		t.Errorf("an empty file: %+v", c)
	}
}

// What only looks like a comment is a part of the requirement, and a change would delete it.
func TestParseKeepsCommentsInCode(t *testing.T) {
	const fenced = "The page SHALL keep comments:\n\n```html\n<!-- a note -->\n\n<!-- R9 -->\n```"
	for name, text := range map[string]string{
		"fence":              fenced,
		"long fence":         "It SHALL:\n\n````md\n```html\n<!-- a -->\n```\n<!-- b -->\n````",
		"tildes":             "It SHALL:\n\n~~~\n```\n<!-- a -->\n~~~",
		"indented":           "It SHALL:\n\n    <!-- a -->",
		"backticks":          "It SHALL drop `<!--` and `-->` and ``a ` <!-- b -->``.",
		"only the start":     "It SHALL drop `<!--` at the end.",
		"start without code": "It SHALL drop <!-- at the end.",
		"start of a line":    "It SHALL drop\n<!-- at the end.",
		"escaped":            `It SHALL drop \<!-- a -->.`,
	} {
		file := "## Requirements\n\n### Requirement: A\n" + text + "\n\n<!-- R1 -->\n\n#### Scenario: S\n- **WHEN** `<!--` a\n- **THEN** b\n\n" +
			"### Requirement: B\nIt SHALL. <!-- why\nnot -->\n\n<!-- R2 -->\n\n<!--\n### Requirement: Later\n\nIt SHALL.\n-->\n#### Scenario: S\n- **WHEN** a\n- **THEN** b --> c\n"
		c := Parse("x", file)
		if len(c.Requirements) != 2 || len(c.Requirements[0].Scenarios) != 1 || len(c.Requirements[1].Scenarios) != 1 {
			t.Errorf("%s: %+v", name, c.Requirements)
			continue
		}
		a, b := c.Requirements[0], c.Requirements[1]
		if a.Text != text || !slices.Equal(a.Scenarios[0].When, []string{"`<!--` a"}) {
			t.Errorf("%s: %q became %q with %+v", name, text, a.Text, a.Scenarios)
		}
		if b.Text != "It SHALL." || !slices.Equal(b.Scenarios[0].Then, []string{"b --> c"}) {
			t.Errorf("%s: the comments of the second one: %+v", name, b)
		}
	}
}
