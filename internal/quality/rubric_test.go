package quality

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBadRubricIsRefused(t *testing.T) {
	file := func(text string) string {
		path := filepath.Join(t.TempDir(), "rubric.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	text := string(embedded)
	if _, err := Load(file(text)); err != nil {
		t.Fatalf("a copy of the embedded rubric is refused: %v", err)
	}
	for _, tt := range []struct{ name, old, new, says string }{
		{"sum", `"scope": 10`, `"scope": 5`, "95"},
		{"unknown category", `"scope"`, `"beauty"`, "beauty"},
		{"negative points", `"scope": 10`, `"scope": -10`, "negative"},
		{"negative that adds up", `"scope": 10,`, `"scope": -5, `, "negative"},
		{"negative deduction", `"minor": 1`, `"minor": -1`, "negative"},
		{"other text as deduction", `"all"`, `"some"`, "deduction"},
		{"no deduction", `"minor": 1`, `"minor": null`, "deduction"},
		{"unknown severity", `"minor"`, `"tiny"`, "tiny"},
		{"missing severity", `"major": 4,`, ``, "major"},
		{"missing threshold", `"threshold": 90,`, ``, "threshold"},
		{"high threshold", `90`, `101`, "threshold"},
		{"unknown field", `"threshold"`, `"limit": 1, "threshold"`, "limit"},
		{"huge points", `"scope": 10`, `"scope": 9223372036854775807`, "more than 100"},
		{"no JSON", `{`, ``, "rubric"},
	} {
		bad := strings.Replace(text, tt.old, tt.new, 1)
		if bad == text {
			t.Fatalf("%s: nothing was replaced", tt.name)
		}
		if _, err := Load(file(bad)); err == nil || !strings.Contains(err.Error(), tt.says) {
			t.Errorf("%s: error %v, want one with %q", tt.name, err, tt.says)
		}
	}
	for _, all := range []string{text + "{}", `{"threshold": 90, "points": {"repository": 100}, "deductions": {"blocker": "all", "major": 4, "minor": 1}}`} {
		if _, err := Load(file(all)); err == nil {
			t.Errorf("%s was accepted", all)
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("a missing file was accepted")
	}
}

func TestOwnRubricCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rubric.json")
	text := `{"threshold": 50, "points": {"design": 60, "tasks": 40}, "deductions": {"blocker": 30, "major": 7, "minor": 2}}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	report := Check(Input{good()}, r, []Finding{{Category: Design, Severity: Blocker}, {Category: Tasks, Severity: Major}, {Category: Tasks, Severity: Minor}})
	if report.Score != 61 || report.Threshold != 50 {
		t.Errorf("score %d of the threshold %d, want 61 of 50", report.Score, report.Threshold)
	}
}
