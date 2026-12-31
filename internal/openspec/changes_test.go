package openspec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	limitCriterion = "The page names the limit"
	jobsFile       = "/specs/jobs/spec.md"
)

// carrier is a scenario with the only criterion of the plan of changeOf.
func carrier(name string) plan.Scenario {
	return plan.Scenario{Name: name, When: []string{"the cost equals the limit"}, Then: []string{"the page names the limit"},
		Of: []plan.Criterion{{Ticket: "water", Text: limitCriterion}}}
}

// staying is the second scenario of "Daily limit" as it stands in the repo.
func staying() plan.Scenario {
	return plan.Scenario{Name: "Limit", When: []string{"a day begins"}, Then: []string{"the cost is 0"}}
}

func modified() plan.Requirement {
	return plan.Requirement{Name: "Daily limit", Change: plan.Modified, Spec: "jobs",
		Text: "The system SHALL refuse a new job and name the limit.", Scenarios: []plan.Scenario{carrier("Limit reached"), staying()}}
}

func renamed() plan.Requirement {
	r := modified()
	r.Change, r.Was, r.Name = plan.Renamed, "Daily limit", "Limit of the day"
	return r
}

func removed() plan.Requirement {
	return plan.Requirement{Name: "Old list", Change: plan.Removed, Spec: "jobs", Reason: "Nobody reads it.", Migration: "Open the page.",
		Scenarios: []plan.Scenario{carrier("No list")}}
}

// changeOf returns the files of a plan with one criterion and these requirements, which get their numbers here.
func changeOf(list ...plan.Requirement) ([]File, error) {
	p := small(limitCriterion)
	spec := plan.Spec{Requirements: list}
	for i := range list {
		list[i].Epic = "care"
	}
	spec, err := plan.ReplaceSpec(p, plan.Spec{}, spec, nil)
	if err != nil {
		return nil, err
	}
	return SpecFilesWithExisting(sessionID, session.Brief{}, p, spec, nil, nil, nil, jobs())
}

func mustChange(t *testing.T, list ...plan.Requirement) []File {
	t.Helper()
	files, err := changeOf(list...)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func wantNotIn(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(text, part) {
			t.Errorf("%q is in\n%s", part, text)
		}
	}
}

func TestModifiedKeepsBothScenarios(t *testing.T) {
	files := mustChange(t, modified())
	spec := text(t, files, jobsFile)
	_, below, _ := strings.Cut(spec, "## MODIFIED Requirements\n")
	wantIn(t, below, "### Requirement: Daily limit\n", "name the limit.\n", "#### Scenario: Limit reached\n", "#### Scenario: Limit\n",
		"- **WHEN** a day begins\n- **THEN** the cost is 0\n")
	wantNotIn(t, spec, "## Purpose", "## ADDED")

	proposal := text(t, files, "/proposal.md")
	_, listed, _ := strings.Cut(proposal, "### Modified Capabilities\n")
	wantIn(t, listed, "- `jobs`: changes \"Daily limit\"")
	wantNotIn(t, proposal, "loses the scenario")
	wantNotIn(t, text(t, files, "/design.md"), "have no spec.md") // the epic has one, in another folder
}

func TestLostScenarioStandsInTheProposal(t *testing.T) {
	r := modified()
	r.Scenarios, r.Reason = r.Scenarios[:1], "Limit goes away, because a day has no start."
	files := mustChange(t, r)
	wantIn(t, text(t, files, "/proposal.md"), "the requirement \"Daily limit\" loses the scenario \"Limit\". Reason: "+r.Reason)
	wantNotIn(t, text(t, files, jobsFile), "#### Scenario: Limit\n")

	r.Reason = "Limit reached is worded anew." // names only the other one
	if _, err := changeOf(r); err == nil || !strings.Contains(err.Error(), `"Limit"`) {
		t.Errorf("a scenario is lost without a word: %v", err)
	}
}

func TestRemovedAndOnlyRenamed(t *testing.T) {
	only := renamed()
	existing := jobs()[0].Requirements[0]
	only.Text = existing.Text
	for i, s := range existing.Scenarios {
		only.Scenarios[i] = plan.Scenario{Name: s.Name, Given: s.Given, When: s.When, Then: s.Then, Of: only.Scenarios[i].Of}
	}
	files := mustChange(t, only, removed())
	spec := text(t, files, jobsFile)
	wantIn(t, spec, "## REMOVED Requirements\n\n### Requirement: Old list\n\n**Reason**: Nobody reads it.\n\n**Migration**: Open the page.\n",
		"## RENAMED Requirements\n\n- FROM: `### Requirement: Daily limit`\n- TO: `### Requirement: Limit of the day`\n")
	wantNotIn(t, spec, "## MODIFIED", "<!--", "#### ")
	wantIn(t, text(t, files, "traceability.md"), "| R1 Limit of the day |", "| R2 Old list |")
	wantIn(t, text(t, files, "/proposal.md"), "renames \"Daily limit\" to \"Limit of the day\", removes \"Old list\"")
}

func TestUnknownTargetIsRefused(t *testing.T) {
	for name, edit := range map[string]func(r *plan.Requirement){
		"daily limit":                  func(r *plan.Requirement) { r.Name = "daily limit" }, // not the exact name
		"No such":                      func(r *plan.Requirement) { *r = renamed(); r.Was = "No such" },
		"Gone":                         func(r *plan.Requirement) { *r = removed(); r.Name = "Gone" },
		"openspec/specs/other/spec.md": func(r *plan.Requirement) { r.Spec = "other" },
	} {
		r := modified()
		edit(&r)
		files, err := changeOf(r)
		var bad *SpecError
		if files != nil || !errors.As(err, &bad) || !strings.Contains(bad.Problems[0], name) {
			t.Errorf("got %v, want an error that names %q", err, name)
		}
	}
	// Without any specification in the repo there is nothing to change.
	p := small(limitCriterion)
	r := modified()
	r.Epic = "care"
	spec, err := plan.ReplaceSpec(p, plan.Spec{}, plan.Spec{Requirements: []plan.Requirement{r}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SpecFiles(sessionID, session.Brief{}, p, spec, nil); err == nil || !strings.Contains(err.Error(), `"Daily limit"`) {
		t.Errorf("without specifications: %v", err)
	}
}

func TestRenamedAndChangedIsValid(t *testing.T) {
	files := mustChange(t, renamed(), removed())
	spec := text(t, files, jobsFile)
	_, below, _ := strings.Cut(spec, "## MODIFIED Requirements\n")
	below, _, _ = strings.Cut(below, "\n## ")
	wantIn(t, below, "### Requirement: Limit of the day\n")
	wantNotIn(t, below, "Daily limit")
	wantIn(t, spec, "- FROM: `### Requirement: Daily limit`\n- TO: `### Requirement: Limit of the day`\n")
	if err := CheckSpecFilesWithExisting(files, jobs()); err != nil {
		t.Error(err)
	}

	t.Run("openspec", func(t *testing.T) {
		program, err := exec.LookPath("openspec")
		if err != nil {
			t.Skip("openspec is not installed, so its own validate did not run")
		}
		dir := t.TempDir()
		write(t, dir, append(slices.Clone(files), File{fileOf("jobs"), limitsText}))
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, "validate", "ideamill-"+sessionID, "--strict", "--json", "--no-interactive")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "OPENSPEC_TELEMETRY=0", "DO_NOT_TRACK=1")
		cmd.WaitDelay = time.Second
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("openspec validate: %v\n%s", err, out)
		}
	})
}

func TestWithoutSpecificationsFilesStay(t *testing.T) {
	brief, p := example(t)
	got, err := FilesWithExisting(sessionID, brief, p, []session.Capability{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got { // the example was written before a repo could have specifications
		want, err := os.ReadFile(filepath.Join("testdata/example", filepath.FromSlash(f.Name)))
		if err != nil || string(want) != f.Text {
			t.Errorf("%s changed: %v", f.Name, err)
		}
	}

	p, spec, statements := fullSpec()
	want := specFiles(t, session.Brief{}, p, spec, statements)
	got, err = SpecFilesWithExisting(sessionID, session.Brief{}, p, plan.Complete(p, spec), statements, nil, nil, nil)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("the files differ: %v", err)
	}
	file := text(t, got, "/specs/care/spec.md")
	if !strings.HasPrefix(file, "# Spec Delta\n\n## Purpose\n\n") || strings.Count(file, "\n## ") != 2 || !strings.Contains(file, "\n## ADDED Requirements\n") {
		t.Errorf("the parts of spec.md changed:\n%s", file)
	}
	wantNotIn(t, text(t, got, "/proposal.md"), "Modified Capabilities")
}

// An epic can have the key of a capability that the repo has, also in a plan without a specification.
func TestExistingCapabilityGetsNoPurpose(t *testing.T) {
	p := small("When the cost equals the limit, no job starts")
	p.Epics[0].Key, p.Tickets[0].Epic, p.Tickets[0].Title = "jobs", "jobs", "Daily limit"
	got, err := FilesWithExisting(sessionID, session.Brief{}, p, jobs())
	if err != nil {
		t.Fatal(err)
	}
	more, err := SpecFilesWithExisting(sessionID, session.Brief{}, p, plan.Complete(p, plan.Spec{}), nil, nil, nil, jobs())
	if err != nil {
		t.Fatal(err)
	}
	for _, files := range [][]File{got, more} {
		spec := text(t, files, jobsFile)
		wantIn(t, spec, "## ADDED Requirements\n\n### Requirement: Daily limit (2)\n")
		wantNotIn(t, spec, "## Purpose")
		wantIn(t, text(t, files, "/proposal.md"), "### New Capabilities\n\nNone.\n\n### Modified Capabilities\n\n- `jobs`: adds ")
	}
}

func TestCheckRefusesBadChanges(t *testing.T) {
	added := plan.Requirement{Name: "Weekly limit", Spec: "jobs", Text: "The system SHALL have a limit for the week.", Scenarios: []plan.Scenario{carrier("Week")}}
	good := mustChange(t, renamed(), removed(), added)
	if err := CheckSpecFilesWithExisting(good, jobs()); err != nil {
		t.Fatal(err)
	}
	if err := CheckSpecFiles(good); err == nil || !strings.Contains(err.Error(), "Daily limit") {
		t.Errorf("without the specifications of the repo: %v", err)
	}
	for _, c := range []struct{ name, file, old, new, want string }{
		{"a name in two parts", jobsFile, "Requirement: Weekly limit\n", "Requirement: Old list\n", `"Old list" stands in two parts`},
		{"the old name in another part", jobsFile, "Requirement: Weekly limit\n", "Requirement: Daily limit\n", `"Daily limit" stands in two parts`},
		{"an unknown target to modify", jobsFile, "Requirement: Limit of the day\n", "Requirement: Nowhere\n", `"Nowhere" does not exist`},
		{"an unknown target to remove", jobsFile, "Requirement: Old list\n", "Requirement: Nowhere\n", `"Nowhere" does not exist`},
		{"an unknown target to rename", jobsFile, "Requirement: Daily limit`", "Requirement: Nowhere`", `"Nowhere" does not exist`},
		{"a new name that exists", jobsFile, "- TO: `### Requirement: Limit of the day`", "- TO: `### Requirement: Old list`", `"Old list" exists already`},
		{"an added name that exists", jobsFile, "Requirement: Weekly limit\n", "Requirement: OLD list\n", `"OLD list" is added, but exists`},
		{"a lost scenario", jobsFile, "#### Scenario: Limit\n", "#### Scenario: Another\n", `loses the scenario "Limit"`},
		{"no reason", jobsFile, "**Reason**: Nobody reads it.", "", "without a Reason"},
		{"no migration", jobsFile, "**Migration**: Open the page.", "", "a Migration"},
		{"no TO", jobsFile, "\n- TO: `### Requirement: Limit of the day`", "", "there is no new name"},
		{"a purpose", jobsFile, "# Spec Delta\n", "# Spec Delta\n\n## Purpose\n\nText.\n", "no Purpose"},
		{"another part", jobsFile, "## REMOVED Requirements", "## LOST Requirements", `"LOST Requirements" is no part`},
		{"no capability", "/proposal.md", "- `jobs`: ", "- `care`: ", "the modified capabilities"},
		{"a new capability", "/proposal.md", "\n### Modified Capabilities\n", "", "the new capabilities"},
		{"a removed one without a row", "traceability.md", "| R2 Old list", "| R1 Limit of the day", `"Old list" is missing`},
	} {
		changed := slices.Clone(good)
		for i, f := range changed {
			if strings.HasSuffix(f.Name, c.file) {
				if changed[i].Text = strings.Replace(f.Text, c.old, c.new, 1); changed[i].Text == f.Text {
					t.Errorf("%s: the edit changes nothing in\n%s", c.name, f.Text)
				}
			}
		}
		if err := CheckSpecFilesWithExisting(changed, jobs()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}

	// The same mistakes in a specification are a sentence for the person.
	for name, list := range map[string][]plan.Requirement{
		`"Daily limit"`: {modified(), renamed()},
		`"Old list"`:    {{Name: "Old list", Spec: "jobs", Text: added.Text, Scenarios: added.Scenarios}},
	} {
		var bad *SpecError
		if _, err := changeOf(list...); !errors.As(err, &bad) || !strings.Contains(bad.Problems[0], name) {
			t.Errorf("got %v, want a problem with %s", err, name)
		}
	}
}

// The repo has a specification that was not read: nothing about it can be written, and the reason says why.
func TestUnreadSpecificationIsRefused(t *testing.T) {
	unread := []session.Capability{{Name: "jobs", Unread: "At most 12 specifications are read."}}
	p := small("When the cost equals the limit, no job starts")
	p.Epics[0].Key, p.Tickets[0].Epic = "jobs", "jobs"
	change := modified()
	change.Epic, change.Scenarios[0].Of[0].Text = "jobs", p.Tickets[0].Acceptance[0]
	changing, err := plan.ReplaceSpec(p, plan.Spec{}, plan.Spec{Requirements: []plan.Requirement{change}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, write := range map[string]func() ([]File, error){
		"without a specification": func() ([]File, error) { return FilesWithExisting(sessionID, session.Brief{}, p, unread) },
		"added": func() ([]File, error) {
			return SpecFilesWithExisting(sessionID, session.Brief{}, p, plan.Complete(p, plan.Spec{}), nil, nil, nil, unread)
		},
		"modified": func() ([]File, error) {
			return SpecFilesWithExisting(sessionID, session.Brief{}, p, changing, nil, nil, nil, unread)
		},
	} {
		files, err := write()
		var bad *SpecError
		if files != nil || !errors.As(err, &bad) || !strings.Contains(bad.Problems[0], fileOf("jobs")) || !strings.Contains(bad.Problems[0], "At most 12") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if err := CheckSpecFilesWithExisting(mustChange(t, modified()), unread); err == nil || !strings.Contains(err.Error(), "was not read") {
		t.Errorf("the check says %v", err)
	}
	// Another capability is not touched by it.
	if _, err := FilesWithExisting(sessionID, session.Brief{}, small("When the cost equals the limit, no job starts"), unread); err != nil {
		t.Error(err)
	}
}

func TestTextThatStaysKeepsItsForm(t *testing.T) {
	const old = "The system SHALL refuse a new job:\n\n- when the limit is reached\n- at night\n\n```text\n### Requirement: An example\n#### Scenario: Too\n```"
	existing := jobs()
	existing[0].Requirements[0].Text = old
	p := small(limitCriterion)
	files := func(r plan.Requirement) ([]File, error) {
		r.Epic = "care"
		spec, err := plan.ReplaceSpec(p, plan.Spec{}, plan.Spec{Requirements: []plan.Requirement{r}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return SpecFilesWithExisting(sessionID, session.Brief{}, p, spec, nil, nil, nil, existing)
	}
	for _, said := range []string{old, strings.Join(strings.Fields(old), " ")} {
		r := modified()
		r.Text = said
		got, err := files(r)
		if err != nil {
			t.Fatal(err)
		}
		wantIn(t, text(t, got, jobsFile), "### Requirement: Daily limit\n\n"+old+"\n\n<!-- R1 -->\n")
	}

	// A text that only gets a new name stands in no file, so its length does not matter. A changed one stands there.
	existing[0].Requirements[0].Text = "The system SHALL refuse a job. " + strings.Repeat("x", maxRequirement)
	r := renamed()
	r.Text = existing[0].Requirements[0].Text
	if _, err := files(r); err == nil || !strings.Contains(err.Error(), "at most 500") {
		t.Errorf("a long text below MODIFIED: %v", err)
	}
	was := existing[0].Requirements[0].Scenarios[0]
	r.Scenarios[0].Given, r.Scenarios[0].When, r.Scenarios[0].Then = was.Given, was.When, was.Then
	if _, err := files(r); err != nil {
		t.Errorf("only another name: %v", err)
	}
}

func TestLostScenarioIsNamedAsWords(t *testing.T) {
	for _, c := range []struct {
		name, reason string
		named        bool
	}{
		{"New", "The page is renewed", false},
		{"New", "The page is Newer", false},
		{"New", "There is a new page", false},
		{"New", "Newer pages: New goes away", true},
		{"New", `"New" goes away`, true},
		{"Größe", "Übergröße, Größen", false},
		{"No plant (old)", "No plant (old): a shop is never empty", true},
		{"New", "", false},
	} {
		if got := len(unnamed([]string{c.name}, nil, c.reason)) == 0; got != c.named {
			t.Errorf("%q in %q: named is %v", c.name, c.reason, got)
		}
	}
}

// What stays is written as it stands in the repo, also with HTML. New words are still made harmless.
func TestWhatStaysIsNotEscaped(t *testing.T) {
	existing := []session.Capability{Parse("jobs", "## Requirements\n\n### Requirement: Daily limit\n"+
		"The page SHALL have a limit:\n\n```html\n<!-- R1 -->\n<main>\n```\n\n<!-- R7 -->\n\n"+
		"#### Scenario: Limit reached\n- **GIVEN** a `<nav>`\n- **WHEN** a job waits\n- **THEN** it waits\n\n"+
		"#### Scenario: The `<main>` element\n- **WHEN** the page  opens\n- **THEN** it has a `<main>` element and `<!-- x -->`\n")}
	old := existing[0].Requirements[0]
	r := modified()
	r.Epic, r.Text = "care", old.Text
	r.Scenarios[0].Given, r.Scenarios[0].Then = old.Scenarios[0].Given, []string{"the page has a <script>"}
	stays := old.Scenarios[1]
	r.Scenarios[1] = plan.Scenario{Name: stays.Name, When: []string{"the page opens"}, Then: stays.Then}
	p := small(limitCriterion)
	spec, err := plan.ReplaceSpec(p, plan.Spec{}, plan.Spec{Requirements: []plan.Requirement{r}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	files, err := SpecFilesWithExisting(sessionID, session.Brief{}, p, spec, nil, nil, nil, existing)
	if err != nil {
		t.Fatal(err)
	}
	wantIn(t, text(t, files, jobsFile), "```html\n<!-- R1 -->\n<main>\n```\n\n<!-- R1 -->\n",
		"- **GIVEN** a `<nav>`\n", "- **THEN** the page has a &lt;script>\n",
		"#### Scenario: The `<main>` element\n\n- **WHEN** the page  opens\n- **THEN** it has a `<main>` element and `<!-- x -->`\n")
	wantNotIn(t, text(t, files, "/proposal.md"), "loses the scenario")
}
