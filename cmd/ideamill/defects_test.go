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

func TestBenchReportsDefects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	var out, errOut bytes.Buffer
	if code := runBench(t.Context(), []string{"--llm", "fake", "--out", path}, noEnv, &out, &errOut); code != 0 {
		t.Fatalf("bench ended with %d: %s", code, errOut.String())
	}
	report := readReport(t, path)
	if report.Defects == nil {
		t.Fatal("the report has no planted defects")
	}
	kinds := map[string]bench.Defect{}
	for _, d := range report.Defects.Kinds {
		kinds[d.Kind] = d
	}
	for _, kind := range []string{
		bench.RequirementRemoved, bench.CriterionChanged, bench.Contradiction, bench.ScenarioWithoutResult, bench.Double,
		bench.TicketWithoutRequirement, bench.WrongQuote, bench.InventedScope, bench.VagueCriterion, bench.NoWayBack,
	} {
		if kinds[kind].Planted == 0 {
			t.Errorf("the JSON says that no %s was planted", kind)
		}
		if !strings.Contains(out.String(), "\n"+kind+" ") {
			t.Errorf("the table has no line for %s:\n%s", kind, out.String())
		}
	}
	if len(report.Defects.Specifications) == 0 || report.Defects.Specifications[0].FalseFindings == nil {
		t.Error("the report does not say what a good specification gets without a reason")
	}

	if one := readReport(t, benchReport(t, "--case", "stop-alerts")); one.Defects != nil {
		t.Error("a run of one case has planted defects")
	}

	// A report from before the planted defects can still be compared.
	report.Defects = nil
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(t.TempDir(), "older.json")
	if err := os.WriteFile(older, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runBench(t.Context(), []string{"--compare", older, path}, noEnv, io.Discard, &errOut); code != 0 {
		t.Errorf("comparing with an older report ends with %d: %s", code, errOut.String())
	}
}
