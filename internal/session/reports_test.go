package session

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
)

func TestReopenKeepsReports(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Reports == nil {
		t.Error("nil after create")
	}

	// A file of an older version has no such field.
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["reports"]) != "{}" {
		t.Errorf("a new file has the reports %s", fields["reports"])
	}
	delete(fields, "reports")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Reports == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Reports = nil; return nil }); err != nil || got.Reports == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := Report{
		Time: now(), Plan: "abc", SpecHash: "def", Spec: plan.Spec{Last: 1, Requirements: []plan.Requirement{{ID: "R1", Text: "a <b> \"text\""}}},
		Score: 88, Threshold: 90, Failed: []string{"score"}, Categories: []CategoryPoints{{Name: "intent", Points: 6, Of: 10, Counted: true}},
		Findings: []ReportFinding{{Category: "intent", Severity: "major", Place: "R1", Evidence: "e", Wrong: "w", Write: "x", Lost: 4}}, Reviewed: true,
	}
	if _, err := s.Update(made.ID, func(x *Session) error { x.AddReport(want); return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !reflect.DeepEqual(got.Reports[want.Key()], want) {
		t.Errorf("after opening again: got %+v, %v", got, err)
	}
}

func TestNewest40ReportsStay(t *testing.T) {
	s := open(t, t.TempDir())
	start := now()
	report := func(i int) Report {
		return Report{Time: start.Add(time.Duration(i) * time.Minute), Plan: "same", SpecHash: fmt.Sprint(i)}
	}
	got, err := s.Update(create(t, s, "Ideas").ID, func(x *Session) error {
		for i := range 43 {
			x.AddReport(report(i))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	keys := got.ReportsByAge()
	if len(keys) != 40 || keys[0] != report(42).Key() || keys[39] != report(3).Key() {
		t.Errorf("%d reports stay", len(keys))
	}
}

func TestReportWithReviewStays(t *testing.T) {
	x := &Session{}
	x.AddReport(Report{Plan: "p", SpecHash: "s", Score: 70})
	x.AddReport(Report{Plan: "p", SpecHash: "s", Score: 60, Reviewed: true})
	x.AddReport(Report{Plan: "p", SpecHash: "s", Score: 90})
	x.AddReport(Report{Plan: "other", SpecHash: "s", Score: 50})
	if got := x.Reports[Report{Plan: "p", SpecHash: "s"}.Key()]; len(x.Reports) != 2 || got.Score != 60 {
		t.Errorf("reports %+v", x.Reports)
	}
	x.AddReport(Report{Plan: "p", SpecHash: "s", Score: 65, Reviewed: true})
	if got := x.Reports[Report{Plan: "p", SpecHash: "s"}.Key()]; got.Score != 65 {
		t.Errorf("a newer review did not win: %+v", got)
	}
}
