package openspec

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const sessionID = "0123456789abcdef"

var update = flag.Bool("update", false, "write the files of the example into testdata")

func example(t *testing.T) (session.Brief, plan.Plan) {
	t.Helper()
	data, err := os.ReadFile("testdata/example.json")
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		Brief session.Brief
		Plan  plan.Plan
	}
	if err := json.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	if problems := plan.Check(in.Plan, plan.Input{InScope: in.Brief.InScope, OpenPoints: in.Brief.OpenPoints()}); len(problems) > 0 {
		t.Fatalf("the example has errors: %v", problems)
	}
	return in.Brief, in.Plan
}

func files(t *testing.T, brief session.Brief, p plan.Plan) []File {
	t.Helper()
	got, err := Files(sessionID, brief, p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// write puts the files below dir.
func write(t *testing.T, dir string, files []File) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f.Text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func text(t *testing.T, files []File, ending string) string {
	t.Helper()
	for _, f := range files {
		if strings.HasSuffix(f.Name, ending) {
			return f.Text
		}
	}
	t.Fatalf("there is no %s", ending)
	return ""
}

// small is a plan with one epic and one ticket that has these criteria.
func small(criteria ...string) plan.Plan {
	return plan.Plan{
		Epics:   []plan.Epic{{Key: "care", Title: "Care", Goal: "Short"}},
		Tickets: []plan.Ticket{{Key: "water", Epic: "care", Title: "Water", Goal: "Wet", Build: []string{"A can"}, Acceptance: criteria}},
	}
}

func TestExampleFiles(t *testing.T) {
	brief, p := example(t)
	got := files(t, brief, p)
	const root = "testdata/example"
	if *update {
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		write(t, root, got)
	}
	want := map[string]string{}
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		want[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		if text, ok := want[f.Name]; !ok {
			t.Errorf("%s is not in %s", f.Name, root)
		} else if text != f.Text {
			t.Errorf("%s is\n%s\nwant\n%s", f.Name, f.Text, text)
		}
		delete(want, f.Name)
	}
	for name := range want {
		t.Errorf("%s was not written", name)
	}
}

func TestCheckRules(t *testing.T) {
	brief, p := example(t)
	good := files(t, brief, p)
	if err := Check(good); err != nil {
		t.Fatal(err)
	}
	const requirement = "\n### Requirement: Extra\n\nIt SHALL work.\n\n#### Scenario: One\n\n- **WHEN** a b\n- **THEN** c d\n"
	extra := func(old, new string) func(string) string {
		return func(s string) string { return s + strings.Replace(requirement, old, new, 1) }
	}
	replace := func(old, new string) func(string) string {
		return func(s string) string { return strings.Replace(s, old, new, 1) }
	}
	const spec = "specs/remind/spec.md"
	for _, c := range []struct {
		name, file string
		edit       func(string) string
		want       string // empty: no error
	}{
		{"one more requirement", spec, extra("", ""), ""},
		{"500 characters", spec, extra("It SHALL work.", "SHALL "+strings.Repeat("ä", 494)), ""},
		{"501 characters", spec, extra("It SHALL work.", "SHALL "+strings.Repeat("ä", 495)), "501 characters"},
		{"counted like JavaScript", spec, extra("It SHALL work.", "SHALL "+strings.Repeat("😀", 248)), "502 characters"},
		{"MUST", spec, extra("SHALL", "MUST"), ""},
		{"no SHALL", spec, extra("SHALL", "shall"), "neither SHALL nor MUST"},
		{"empty requirement", spec, extra("It SHALL work.\n", ""), "is empty"},
		{"no scenario", spec, extra("#### Scenario: One\n", ""), "has no scenario"},
		{"scenario without a name", spec, extra("Scenario: One", "Scenario:"), "does not name a scenario"},
		{"no WHEN", spec, extra("- **WHEN** a b\n", ""), "no WHEN and THEN"},
		{"no THEN", spec, extra("- **THEN** c d\n", ""), "no WHEN and THEN"},
		{"empty THEN", spec, extra("**THEN** c d", "**THEN**"), "no WHEN and THEN"},
		{"requirement without a name", spec, extra("Requirement: Extra", "Requirement:"), "does not name a requirement"},
		{"same name", spec, extra("Extra", "send THE reminder"), "two requirements"},
		{"short purpose", spec, replace(purposeEnd, "Short."), "the purpose has"},
		{"no requirement in a file", spec, func(s string) string { return s[:strings.Index(s, "### ")] }, "there is no requirement"},
		{"other parts", spec, replace("## ADDED", "## MODIFIED"), "not Purpose and ADDED"},
		{"other title", spec, replace("# Spec Delta", "# Spec"), "first line"},
		{"missing heading", "proposal.md", replace("## Impact", "Impact"), "the headings are"},
		{"empty part", "design.md", replace("## Decisions\n", "## Decisions\n\n## More\n"), "nothing stands below"},
		{"capability without a file", "proposal.md", replace("- `remind`", "- `other`"), "new capabilities are"},
		{"not a capability", "proposal.md", replace("- `remind`:", "- remind:"), "does not name a capability"},
		{"task without a number", "tasks.md", replace("- [ ] 1.1 ", "- [ ] "), "neither a group nor an item"},
	} {
		t.Run(c.name, func(t *testing.T) {
			changed := append([]File{}, good...)
			for i := range changed {
				if strings.HasSuffix(changed[i].Name, c.file) {
					before := changed[i].Text
					if changed[i].Text = c.edit(before); changed[i].Text == before {
						t.Fatal("the edit changes nothing")
					}
				}
			}
			err := Check(changed)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
	for name, list := range map[string][]File{
		"no requirement":      good[:3],
		"the file is missing": good[1:],
		"there twice":         append(append([]File{}, good...), good[0]),
	} {
		if err := Check(list); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("got %v, want %q", err, name)
		}
	}
}

func TestEveryResultIsChecked(t *testing.T) {
	const good = "When a person adds a plant, the list shows it"
	// Nothing but Check refuses this key, so its error shows that Files calls it.
	bad := small(good)
	bad.Epics[0].Key, bad.Tickets[0].Epic = "Not a key", "Not a key"
	if got, err := Files(sessionID, session.Brief{}, bad); err == nil || got != nil || !strings.Contains(err.Error(), "check the OpenSpec files") {
		t.Errorf("a bad result was returned: %v, %v", got, err)
	}

	// Whatever a model writes, the files hold the rules.
	for _, nasty := range []string{
		"", " \n ", "# Heading", "\n## ADDED Requirements\n### Requirement: x", "- item", "* item", "1. item", "2) item", "> quote", "```\ncode", "~~~", "---", "===",
		"<!-- open", "<script>x</script>", "a\r\n#### Scenario: y", "a\u2028## b", "\xff\x00", strings.Repeat("long ", 300), "\u202e# x", "**WHEN**",
	} {
		list := []string{nasty, nasty}
		brief := session.Brief{
			Problem: nasty, Users: nasty, Outcome: nasty, InScope: list, OutOfScope: list, Constraints: list, Assumptions: list, Risks: list,
			Decisions: []session.Decision{{What: nasty, Why: nasty}}, Terms: []session.Term{{Name: nasty, Meaning: nasty}},
		}
		p := small(good, good, nasty, "When "+nasty+" comes, the list shows it", "The list grows when "+nasty+" comes")
		p.Summary, p.Epics[0].Title, p.Epics[0].Goal = nasty, nasty, nasty
		ticket := &p.Tickets[0]
		ticket.Title, ticket.Goal, ticket.Build, ticket.Tests, ticket.NotIn, ticket.Open, ticket.Risk = nasty, nasty, list, list, list, list, "high"
		p.Tickets = append(p.Tickets, plan.Ticket{Key: "second", Epic: "care", Title: nasty + " (2)", Acceptance: []string{good}})
		got, err := Files(sessionID, brief, p)
		if err != nil {
			t.Errorf("%.40q: %v", nasty, err)
			continue
		}
		if err := Check(got); err != nil {
			t.Errorf("%.40q: %v", nasty, err)
		}
		for _, f := range got {
			if strings.Contains(f.Text, "<!--") || strings.Contains(f.Text, "<script") {
				t.Errorf("%s has HTML of %.40q", f.Name, nasty)
			}
			for line := range strings.Lines(f.Text) {
				if strings.HasPrefix(line, "# Heading") || strings.HasPrefix(line, "- # ") || strings.HasPrefix(line, "- - ") || strings.HasPrefix(line, "```") {
					t.Errorf("%s has a line %.40q", f.Name, line)
				}
			}
		}
	}

	if _, err := Files(sessionID, session.Brief{}, small("It is nice")); !errors.Is(err, ErrNoRequirement) {
		t.Errorf("without a requirement: %v", err)
	}
	lost := small(good)
	lost.Tickets[0].Epic = "nowhere"
	if _, err := Files(sessionID, session.Brief{}, lost); err == nil {
		t.Error("a ticket got lost")
	}
}

func TestOpenSpecValidate(t *testing.T) {
	program, err := exec.LookPath("openspec")
	if err != nil {
		t.Skip("openspec is not installed, so its own validate did not run")
	}
	brief, p := example(t)
	dir := t.TempDir()
	write(t, dir, files(t, brief, p))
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

func TestNamesStayInFolder(t *testing.T) {
	const good = "When a person adds a plant, the list shows it"
	for _, name := range []string{"..", "../../x", "/etc", "a/b", `a\b`, `..\x`, "C:", "a\x00b", "a\n", "", ".", "A", "ä"} {
		p := small(good)
		p.Epics[0].Key, p.Tickets[0].Epic = name, name
		if got, err := Files(sessionID, session.Brief{}, p); err == nil {
			t.Errorf("the epic %q became %s", name, got[len(got)-1].Name)
		}
		if name != "" {
			if _, err := Files(name, session.Brief{}, small(good)); err == nil {
				t.Errorf("the session %q was taken", name)
			}
		}
		if err := Zip(new(bytes.Buffer), []File{{Name: "openspec/changes/x/specs/" + name + "/spec.md"}}); err == nil {
			t.Errorf("the name %q was packed", name)
		}
	}

	brief, p := example(t)
	want := files(t, brief, p)
	var b bytes.Buffer
	if err := Zip(&b, want); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != len(want) {
		t.Errorf("%d files were packed, want %d", len(z.File), len(want))
	}
	for _, f := range z.File {
		if !filepath.IsLocal(f.Name) || !strings.HasPrefix(f.Name, "openspec/changes/ideamill-"+sessionID+"/") {
			t.Errorf("%q leaves the folder", f.Name)
		}
	}
}

func TestOtherCriteriaAreNamed(t *testing.T) {
	long := "When a person writes " + strings.Repeat("very ", 100) + "much, the page shows all of it"
	others := []string{"The mail is friendly", "The list shows when a plant got water", "A person can set when the reminder is sent", "Sort by `name`, then by date", long}
	p := small(append([]string{"When a person adds a plant, the list shows it", " "}, others...)...)
	p.Epics = append(p.Epics, plan.Epic{Key: "docs", Title: "Help"})
	p.Tickets = append(p.Tickets, plan.Ticket{Key: "page", Epic: "docs", Title: "Page", Acceptance: []string{"It is short"}})
	got := files(t, session.Brief{}, p)

	_, risks, _ := strings.Cut(text(t, got, "design.md"), "## Risks / Trade-offs")
	for _, one := range others {
		if !strings.Contains(risks, "\n- `water`: "+one+"\n") {
			t.Errorf("design.md does not name %.60q", one)
		}
		if strings.Contains(text(t, got, "specs/care/spec.md"), one) {
			t.Errorf("spec.md has %.60q", one)
		}
	}
	if !strings.Contains(risks, "\n- `page`: It is short\n") || !strings.Contains(risks, "\n- `docs`: Help\n") {
		t.Errorf("the epic without a spec.md is not named:\n%s", risks)
	}
	if strings.Count(risks, "\n- `") != len(others)+2 {
		t.Errorf("design.md names something else:\n%s", risks)
	}
	if len(got) != 4 {
		t.Errorf("%d files, want 4", len(got))
	}
}

func TestSplit(t *testing.T) {
	for _, c := range []struct{ in, when, then string }{
		{"When the limit is reached, no job starts.", "the limit is reached", "no job starts"},
		{"If the file is gone, then the page says so", "the file is gone", "the page says so"},
		{"WHEN a job ends THEN a mail goes out", "a job ends", "a mail goes out"},
		{"After a restart, the list is the same", "a restart", "the list is the same"},
		{"The page shows an error when the file is missing", "the file is missing", "The page shows an error"},
		{"No job starts, if the limit is reached", "the limit is reached", "No job starts"},
		{`When a person types "a, b", the list has 1,000 plants`, `a person types "a, b"`, "the list has 1,000 plants"},
		{"Given 3 plants, when one is removed, then 2 are left", "one is removed, given 3 plants", "2 are left"},
		{"When a person saves, the page thanks and then closes", "a person saves", "the page thanks and then closes"},
		// Each of these could be understood in another way, or has no condition.
		{"The list shows 3 plants", "", ""},
		{"The list shows when a plant got water", "", ""},
		{"The list shows for each plant when it got water", "", ""},
		{"The page asks the person if it may go on", "", ""},
		{"The page has the date when it was made", "", ""},
		// "when" and "if" can start the object of any verb.
		{"A person can set when the reminder is sent", "", ""},
		{"A person can change when the reminder is sent", "", ""},
		{"A person can pick when the reminder is sent", "", ""},
		{"The app remembers when the reminder was sent", "", ""},
		{"A person can configure if the reminder is sent", "", ""},
		{"A person can set in the settings when the reminder is sent", "", ""},
		{"A person can set with a button when the reminder is sent", "", ""},
		{"The app remembers for the plant when it got water", "", ""},
		{"A person can pick the evening when the reminder is sent", "", ""},
		{"The page shows the person when the reminder is sent", "", ""},
		{"The page shows a gardener when the reminder is sent", "", ""},
		{"It is configurable when the reminder is sent", "", ""},
		{"It is shown when the plant got water", "", ""},
		{"The page explains how a job starts when the limit is reached", "", ""},
		{"Mails only go out when a person agreed", "", ""},
		// Here the words before it are complete.
		{"No second mail goes out if the job runs again", "the job runs again", "No second mail goes out"},
		{"The button is disabled when the list is empty", "the list is empty", "The button is disabled"},
		{"The app deletes the file when a person agrees", "a person agrees", "The app deletes the file"},
		{"The page shows an empty list when no plant exists", "no plant exists", "The page shows an empty list"},
		{"Mails go out only if a person agreed", "", ""},
		{"The page looks as if nothing happened", "", ""},
		{"When letters, digits or hyphens are used, the name is good", "", ""},
		{"When a job ends then a mail goes out, and the page says so", "", ""},
		{"The list is empty when no plant exists, and the page says so", "", ""},
		{"The list is sorted. It is empty when no plant exists", "", ""},
		{"If possible, the list is sorted", "", ""},
		{"When does it end, and who ends it?", "", ""},
		{"If and only if it rains, the job stops", "", ""},
		{`The page says "stop when the limit is reached"`, "", ""},
		{"When", "", ""},
		{"", "", ""},
	} {
		when, then, ok := split(c.in)
		if when != c.when || then != c.then || ok != (c.when != "") {
			t.Errorf("%q: got %q and %q, %v", c.in, when, then, ok)
		}
	}
}
