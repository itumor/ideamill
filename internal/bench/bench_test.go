package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
)

func allCases(t *testing.T) []Case {
	t.Helper()
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

func run(t *testing.T, cases ...Case) Report {
	t.Helper()
	report, err := Run(t.Context(), cases, nil)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestRunsWithRecordedAnswersAreEqual(t *testing.T) {
	var reports [2][]byte
	for i := range reports {
		report := run(t, allCases(t)...)
		for j := range report.Cases {
			if report.Cases[j].Measures.Millis == nil {
				t.Errorf("%s has no time", report.Cases[j].Name)
			}
			report.Cases[j].Measures.Millis = nil
		}
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		reports[i] = data
	}
	if !bytes.Equal(reports[0], reports[1]) {
		t.Errorf("two runs differ:\n%s\n%s", reports[0], reports[1])
	}
}

func TestAllCasesRunWithRecordedAnswers(t *testing.T) {
	start := time.Now()
	report := run(t, allCases(t)...)
	if took := time.Since(start); took >= 20*time.Second {
		t.Errorf("the cases took %s, want less than 20 seconds", took)
	}
	var names []string
	for _, c := range report.Cases {
		names = append(names, c.Name)
		if c.Error != "" {
			t.Errorf("%s failed: %s", c.Name, c.Error)
		}
		if len(c.Missing) > 0 || len(c.Forbidden) > 0 || len(c.NotAsked) > 0 {
			t.Errorf("%s: missing %q, forbidden %q, not asked %q", c.Name, c.Missing, c.Forbidden, c.NotAsked)
		}
	}
	for _, name := range []string{"open-ideas", "stop-alerts"} {
		if !slices.Contains(names, name) {
			t.Errorf("the case %s did not run", name)
		}
	}
}

func TestReportNamesMissingWords(t *testing.T) {
	c := allCases(t)[0]
	c.Expect = append(slices.Clone(c.Expect), []string{"unicorn", "rainbow"})
	report := run(t, c)
	m := report.Cases[0].Measures.Expected
	if m == nil || m.Count != m.Of-1 {
		t.Errorf("the expected contents are %+v, want one fewer than all", m)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `["unicorn","rainbow"]`) {
		t.Errorf("the JSON does not name the group: %s", data)
	}
	var out bytes.Buffer
	if err := report.Print(&out); err != nil {
		t.Fatal(err)
	}
	if want := c.Name + `: no requirement has ["unicorn" "rainbow"]`; !strings.Contains(out.String(), want) {
		t.Errorf("the output does not contain %q:\n%s", want, out.String())
	}
}

func TestUnknownMeasureIsNull(t *testing.T) {
	// A brief needs no interview, so nobody knows whether it would ask the right questions.
	data, err := json.Marshal(run(t, allCases(t)[0]).Cases[0].Measures)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"questions_asked":null`) {
		t.Errorf("questions_asked is not null: %s", data)
	}

	// While Go writes every scenario, no version can say how a requirement is tested.
	p := plan.Plan{Tickets: []plan.Ticket{{Key: "a", Acceptance: []string{"Each plant has a name."}}}}
	spec := plan.Complete(p, plan.Spec{})
	if ticket, test := traced(p, spec); ticket == nil || ticket.Count != 1 || test != nil {
		t.Errorf("plain scenarios: got ticket %+v and test %+v, want 1 of 1 and nil", ticket, test)
	}
	spec.Requirements[0].Scenarios[0].Plain = false
	if _, test := traced(p, spec); test == nil || test.Count != 0 {
		t.Errorf("a written scenario without a test: got %+v, want 0 of 1", test)
	}
	spec.Requirements[0].Scenarios[0].Test = "a table test"
	if _, test := traced(p, spec); test == nil || test.Count != 1 {
		t.Errorf("a written scenario with a test: got %+v, want 1 of 1", test)
	}
}

func TestFailedCaseHasNoMeasures(t *testing.T) {
	full := allCases(t)[0]
	short, long := full, full
	short.Answers = full.Answers[:1]
	long.Answers = append(slices.Clone(full.Answers), json.RawMessage(`{}`))
	for _, c := range []Case{short, long} {
		report := run(t, c)
		if got := report.Cases[0]; got.Error == "" || got.Measures != (Measures{}) {
			t.Errorf("%d answers: got the error %q and the measures %+v", len(c.Answers), got.Error, got.Measures)
		}
		if len(report.Failed()) != 1 {
			t.Errorf("%d answers: Failed does not name the case", len(c.Answers))
		}
	}
}

// interviewCase starts from what a person says. The brief of its interview is that of a real case.
func interviewCase(t *testing.T) Case {
	t.Helper()
	c := allCases(t)[0]
	brief, err := json.Marshal(c.Brief)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(brief, &fields); err != nil {
		t.Fatal(err)
	}
	fields["decisions"] = []any{}
	round, err := json.Marshal(map[string]any{
		"say": "Good.", "against": "A sorted list may be enough.", "verdict": "ask",
		"questions": []any{map[string]string{"title": "Closing", "text": "May an idea be closed unfinished?", "recommended": "Yes."}},
		"brief":     fields,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.Brief, c.Messages = nil, []string{"I forget my ideas. List the open ones."}
	c.Answers = append([]json.RawMessage{round}, c.Answers...)
	return c
}

func TestQuestionsThatHadToBeAsked(t *testing.T) {
	c := interviewCase(t)
	c.MustAsk = [][]string{{"closed", "unfinished"}, {"budget"}}
	got := run(t, c).Cases[0]
	if got.Error != "" {
		t.Fatal(got.Error)
	}
	if m := got.Measures.Asked; m == nil || *m != (Share{1, 2}) {
		t.Errorf("got %+v, want 1 of 2", m)
	}
	if len(got.NotAsked) != 1 || got.NotAsked[0][0] != "budget" {
		t.Errorf("not asked: %q, want budget", got.NotAsked)
	}
}

func TestMeasureForbiddenAndOpenSpec(t *testing.T) {
	p := plan.Plan{Tickets: []plan.Ticket{{Key: "a", Epic: "e", Acceptance: []string{
		"When a <b>plant</b> is dry, the page shows a drop.", "Each plant has a name.",
	}}}}
	made := product{plan: p, spec: plan.Complete(p, plan.Spec{}), files: []openspec.File{{
		Name: "openspec/changes/x/specs/e/spec.md",
		Text: "# Spec Delta\n\n## Purpose\n\nEach plant has a name.\n\n## ADDED Requirements\n\n### Requirement: A\n\n" +
			"It SHALL: When a &lt;b>plant&lt;/b> is dry, the page shows a drop.\n",
	}}}
	c := Case{Name: "x", Forbid: [][]string{{"drop"}, {"rain"}}}
	got := measure(c, made)
	if m := got.Measures.CriteriaKept; m == nil || *m != (Share{1, 2}) {
		t.Errorf("criteria kept: got %+v, want 1 of 2: a purpose is no requirement", m)
	}
	if m := got.Measures.Forbidden; m == nil || *m != (Share{1, 2}) || got.Forbidden[0][0] != "drop" {
		t.Errorf("forbidden: got %+v %q", m, got.Forbidden)
	}
	if m := got.Measures.OpenSpec; m == nil || !*m {
		t.Error("the files are not valid")
	}
	made.files, made.filesErr = nil, errors.New("broken")
	got = measure(c, made)
	if m := got.Measures.OpenSpec; m == nil || *m || got.OpenSpecError != "broken" {
		t.Error("the error of the files is not in the report")
	}
}

func TestTextHas(t *testing.T) {
	text := textOf("The closed idea is archived, with its START-date.")
	for _, tt := range []struct {
		group []string
		want  bool
	}{
		{[]string{"archiv", "closed"}, true},
		{[]string{"start date"}, true},
		{[]string{"chive"}, false},
		{[]string{"closed", "deleted"}, false},
	} {
		if got := text.has(tt.group); got != tt.want {
			t.Errorf("%q: got %v", tt.group, got)
		}
	}
}

func TestParseCaseRefuses(t *testing.T) {
	for name, data := range map[string]string{
		"misspelled field":     `{"name":"a","kind":"real","brief":{},"forbidden":[]}`,
		"no beginning":         `{"name":"a","kind":"real"}`,
		"two beginnings":       `{"name":"a","kind":"real","brief":{},"messages":["x"]}`,
		"question of a brief":  `{"name":"a","kind":"real","brief":{},"must_ask":[["x"]]}`,
		"empty group":          `{"name":"a","kind":"real","brief":{},"expect":[[]]}`,
		"word without letters": `{"name":"a","kind":"real","brief":{},"expect":[["-"]]}`,
		"name with a path":     `{"name":"../a","kind":"real","brief":{}}`,
	} {
		if _, err := parseCase([]byte(data)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestCompare(t *testing.T) {
	of := func(m Measures) Report { return Report{Cases: []Result{{Name: "a", Measures: m}}} }
	number := func(n int) *int { return &n }
	millis := func(n int64) *int64 { return &n }
	yes, no := true, false
	for _, tt := range []struct {
		name         string
		older, newer Report
		worse        bool
		want         string
	}{
		{"equal", of(Measures{ModelCalls: number(3)}), of(Measures{ModelCalls: number(3)}), false, "No measure changed."},
		{"fewer kept", of(Measures{CriteriaKept: &Share{3, 4}}), of(Measures{CriteriaKept: &Share{2, 4}}), true, "a: criteria_kept 3 of 4 -> 2 of 4 (worse)"},
		{"more kept", of(Measures{CriteriaKept: &Share{2, 4}}), of(Measures{CriteriaKept: &Share{3, 4}}), false, "(better)"},
		{"all of fewer", of(Measures{CriteriaKept: &Share{4, 4}}), of(Measures{CriteriaKept: &Share{3, 3}}), false, "4 of 4 -> 3 of 3\n"},
		{"more forbidden", of(Measures{Forbidden: &Share{0, 2}}), of(Measures{Forbidden: &Share{1, 2}}), true, "(worse)"},
		{"files broke", of(Measures{OpenSpec: &yes}), of(Measures{OpenSpec: &no}), true, "yes -> no (worse)"},
		{"more calls", of(Measures{ModelCalls: number(3)}), of(Measures{ModelCalls: number(4)}), true, "model_calls 3 -> 4 (worse)"},
		{"slower", of(Measures{Millis: millis(1)}), of(Measures{Millis: millis(9)}), false, "milliseconds 1 -> 9\n"},
		{"now known", of(Measures{}), of(Measures{WithTest: &Share{0, 2}}), false, "unknown -> 0 of 2\n"},
		{"not known any more", of(Measures{WithTest: &Share{0, 2}}), of(Measures{}), true, "0 of 2 -> unknown (worse)"},
		{"case is gone", of(Measures{}), Report{Cases: []Result{{Name: "b"}}}, true, "a: missing in the newer report (worse)\nb: only in the newer report"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			worse, err := Compare(&out, tt.older, tt.newer)
			if err != nil {
				t.Fatal(err)
			}
			if worse != tt.worse || !strings.Contains(out.String(), tt.want) {
				t.Errorf("got worse %v and %q, want %v and %q", worse, out.String(), tt.worse, tt.want)
			}
		})
	}
}

func TestParseReportRefuses(t *testing.T) {
	for _, data := range []string{
		`x`, `{}`, `{"cases":[{"name":"a"},{"name":"a"}]}`,
		`{"cases":[{"name":"a","measures":{"criteria_kept":{"count":0,"of":0}}}]}`,
	} {
		if _, err := ParseReport([]byte(data)); err == nil {
			t.Errorf("%s was accepted", data)
		}
	}
}
