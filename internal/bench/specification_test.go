package bench

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
)

func namedCase(t *testing.T, name string) Case {
	t.Helper()
	cases := allCases(t)
	i := slices.IndexFunc(cases, func(c Case) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("there is no case %s", name)
	}
	return cases[i]
}

func TestKeptCriteriaOfRecordedCases(t *testing.T) {
	for name, want := range map[string]Share{"open-ideas": {15, 15}, "stop-alerts": {10, 10}} {
		got := run(t, namedCase(t, name)).Cases[0]
		if got.Error != "" {
			t.Errorf("%s failed: %s", name, got.Error)
			continue
		}
		if m := got.Measures.CriteriaKept; m == nil || *m != want {
			t.Errorf("%s: criteria kept: got %+v, want %+v", name, m, want)
		}
		if m := got.Measures.OpenSpec; m == nil || !*m {
			t.Errorf("%s: the OpenSpec files are not valid: %s", name, got.OpenSpecError)
		}
	}
}

func TestEveryRequirementHasATest(t *testing.T) {
	for _, name := range []string{"open-ideas", "stop-alerts"} {
		got := run(t, namedCase(t, name)).Cases[0]
		if m := got.Measures.WithTest; m == nil || m.Of == 0 || m.Count != m.Of {
			t.Errorf("%s: requirements with a test: got %+v, want all (error %q)", name, m, got.Error)
		}
	}
}

func TestMissingRequirementKeepsNoCriteria(t *testing.T) {
	c := namedCase(t, "open-ideas")
	made, err := produce(t.Context(), c, &recorded{answers: c.Answers})
	if err != nil {
		t.Fatal(err)
	}
	if made.filesErr != nil {
		t.Fatal(made.filesErr)
	}
	all := *measure(c, made).Measures.CriteriaKept

	for _, r := range made.spec.Requirements {
		carried := map[plan.Criterion]bool{}
		for _, s := range r.Scenarios {
			if s.Plain {
				t.Fatalf("Go wrote the scenario %s, want one of the model", s.ID)
			}
			for _, criterion := range s.Of {
				carried[criterion] = true
			}
		}
		without := made
		without.files = withoutRequirement(t, made.files, r.ID)
		want := Share{all.Count - len(carried), all.Of}
		if got := measure(c, without).Measures.CriteriaKept; got == nil || *got != want {
			t.Errorf("without %s in the files: got %+v, want %+v", r.ID, got, want)
		}
	}
}

// withoutRequirement returns the files without the section of one requirement.
func withoutRequirement(t *testing.T, files []openspec.File, id string) []openspec.File {
	t.Helper()
	const heading = "\n### Requirement:"
	files = slices.Clone(files)
	removed := 0
	for i, f := range files {
		if !strings.HasSuffix(f.Name, "/spec.md") {
			continue
		}
		parts := strings.Split(f.Text, heading)
		kept := slices.DeleteFunc(slices.Clone(parts), func(part string) bool {
			return strings.Contains(part, "<!-- "+id+" -->")
		})
		removed += len(parts) - len(kept)
		files[i].Text = strings.Join(kept, heading)
	}
	if removed != 1 {
		t.Fatalf("%s stands %d times in the files, want once", id, removed)
	}
	return files
}

func TestCriterionCountsOnlyByAWrittenScenario(t *testing.T) {
	criterion := plan.Criterion{Ticket: "a", Text: "Each plant has a name."}
	p := plan.Plan{Tickets: []plan.Ticket{{Key: "a", Epic: "e", Acceptance: []string{criterion.Text}}}}
	const spec = "# Spec Delta\n\n## ADDED Requirements\n\n### Requirement: Names\n\nThe list SHALL name all plants.\n\n<!-- R1 -->\n"
	for _, tt := range []struct {
		name  string
		of    plan.Criterion
		plain bool
		file  string
		text  string
		want  int
	}{
		{"written", criterion, false, "specs/e/spec.md", spec, 1},
		{"plain", criterion, true, "specs/e/spec.md", spec, 0},
		{"other words", plan.Criterion{Ticket: "a", Text: "each plant has a name"}, false, "specs/e/spec.md", spec, 0},
		{"other ticket", plan.Criterion{Ticket: "b", Text: criterion.Text}, false, "specs/e/spec.md", spec, 0},
		{"other number", criterion, false, "specs/e/spec.md", strings.Replace(spec, "R1", "R10", 1), 0},
		{"other file", criterion, false, "design.md", spec, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			made := product{
				plan: p,
				spec: plan.Spec{Requirements: []plan.Requirement{{ID: "R1", Epic: "e", Scenarios: []plan.Scenario{
					{ID: "R1.1", Of: []plan.Criterion{tt.of}, Plain: tt.plain},
				}}}},
				files: []openspec.File{{Name: "openspec/changes/x/" + tt.file, Text: tt.text}},
			}
			if got := measure(Case{Name: "x"}, made).Measures.CriteriaKept; got == nil || *got != (Share{tt.want, 1}) {
				t.Errorf("criteria kept: got %+v, want %d of 1", got, tt.want)
			}
		})
	}
}

func TestMissingRequirementAnswersFailTheCase(t *testing.T) {
	for _, name := range []string{"open-ideas", "stop-alerts"} {
		c := namedCase(t, name)
		c.Answers = c.Answers[:len(c.Answers)-1] // the last one words the requirements
		got := run(t, c).Cases[0]
		if !strings.Contains(got.Error, "write the requirements") {
			t.Errorf("%s: got the error %q, want that of the requirements", name, got.Error)
		}
		if got.Measures != (Measures{}) {
			t.Errorf("%s: a failed case has the measures %+v", name, got.Measures)
		}
	}
}
