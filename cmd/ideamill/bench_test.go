package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/bench"
)

func noEnv(string) string { return "" }

// benchReport runs the benchmark with recorded answers and returns the path of its report.
func benchReport(t *testing.T, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.json")
	var errOut bytes.Buffer
	args = append([]string{"--llm", "fake", "--out", path}, args...)
	if code := runBench(t.Context(), args, noEnv, io.Discard, &errOut); code != 0 {
		t.Fatalf("bench ended with %d: %s", code, errOut.String())
	}
	return path
}

func readReport(t *testing.T, path string) bench.Report {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	report, err := bench.ParseReport(data)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestBenchCompareNamesWorseCase(t *testing.T) {
	older := benchReport(t)
	compare := func(newer string) (int, string) {
		var out bytes.Buffer
		return runBench(t.Context(), []string{"--compare", older, newer}, noEnv, &out, io.Discard), out.String()
	}
	if code, out := compare(benchReport(t)); code != 0 {
		t.Errorf("an equal run ends with %d:\n%s", code, out)
	}

	report := readReport(t, older)
	const name = "stop-alerts"
	found := false
	for i := range report.Cases {
		if kept := report.Cases[i].Measures.CriteriaKept; report.Cases[i].Name == name && kept != nil {
			kept.Count--
			found = true
		}
	}
	if !found {
		t.Fatalf("the report has no criteria of %s", name)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	newer := filepath.Join(t.TempDir(), "newer.json")
	if err := os.WriteFile(newer, data, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := compare(newer)
	if code != 1 {
		t.Errorf("one criterion fewer ends with %d, want 1", code)
	}
	if !strings.Contains(out, name+": criteria_kept") || strings.Contains(out, "open-ideas: criteria_kept") {
		t.Errorf("the output does not name only the case %s:\n%s", name, out)
	}
}

func TestBenchRunsOneCase(t *testing.T) {
	report := readReport(t, benchReport(t, "--case", "stop-alerts"))
	if len(report.Cases) != 1 || report.Cases[0].Name != "stop-alerts" {
		t.Errorf("got %d cases, want only stop-alerts", len(report.Cases))
	}
}

func TestBenchRefuses(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing", "report.json")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--llm", "fake", "--case", "nothing"}, "open-ideas"},
		{[]string{"--llm", "fake", "--out", missing}, "--out"},
		{[]string{"--llm", "fake", "rubbish"}, "rubbish"},
		{[]string{"--llm", "anthropic"}, "ANTHROPIC_API_KEY"},
		{[]string{"--compare", "one.json"}, "OLD NEW"},
		{[]string{"--compare", missing, missing}, "missing"},
	} {
		var errOut bytes.Buffer
		if code := runBench(t.Context(), tt.args, noEnv, io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), tt.want) {
			t.Errorf("%v ends with %d and %q, want 2 and %q", tt.args, code, errOut.String(), tt.want)
		}
	}
}
