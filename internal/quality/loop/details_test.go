package loop

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

const quiet = "The system SHALL stay quiet about wet plants."

// unsourced returns the good session with the critical requirement R2, which nobody asked for. So only the trace fails.
func unsourced() *session.Session {
	s := good()
	hash := plan.Hash(*s.Plan)
	spec := s.Specs[hash]
	spec.Last = 2
	wetCase := spec.Requirements[0].Scenarios[1]
	wetCase.ID = "R2.1"
	spec.Requirements[0].Scenarios = spec.Requirements[0].Scenarios[:1]
	spec.Requirements = append(spec.Requirements, plan.Requirement{
		ID: "R2", Epic: "mails", Name: "Quiet", Kind: "functional", Critical: true, Text: quiet, From: []int{}, Scenarios: []plan.Scenario{wetCase},
	})
	s.Specs[hash] = spec
	return s
}

// scopeNumber returns the number of a confirmed statement.
func scopeNumber(s *session.Session) int { return numberOf(s.ConfirmedStatements()[0]) }

func listed(t *testing.T, requirement string, statement int) json.RawMessage {
	t.Helper()
	data, err := json.Marshal([]map[string]any{{"requirement": requirement, "statement": statement, "reason": "Too many mails are ignored."}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func failsTrace(got *Result) bool {
	return strings.Contains(strings.Join(got.Revision.Report.Failed, " "), quality.MustTrace)
}

func TestImprovementAddsOnlyDetails(t *testing.T) {
	s := unsourced()
	n := scopeNumber(s)
	got, model := run(t, s, 3, lost(0), answer{Details: listed(t, "R2", n)}, lost(0))
	wantStop(t, got, session.StopPassed, 1, 100)
	if one := got.Details["R2"]; len(got.Details) != 1 || one.Text != quiet || one.Statement != s.ConfirmedStatements()[0].ID || one.Reason == "" {
		t.Errorf("details %+v", got.Details)
	}
	if got.Changed || plan.HashSpec(got.Spec) != plan.HashSpec(s.Specs[plan.Hash(*s.Plan)]) {
		t.Error("the texts changed, so the approval would go back")
	}
	if !strings.Contains(model.prompts[2], "Too many mails are ignored.") {
		t.Error("the reviewer does not get the new entry")
	}

	// The entry travels with its revision, so a review that objects too much takes it back.
	got, _ = run(t, s, 3, lost(0), answer{Details: listed(t, "R2", n)}, lost(4))
	if len(got.Details) != 0 {
		t.Errorf("details %+v", got.Details)
	}
}

func TestDetailTravelsWithNewRequirement(t *testing.T) {
	s := good()
	sourceless := extra("Without a criterion", nil)
	fresh := extra("Dry again", []plan.Criterion{{Ticket: "send-mail", Text: dry}})
	fresh.Text = "The system SHALL write signs of HTML as plain text."
	fresh.From = nil
	bad := improved(sourceless, fresh)
	bad.Details = listed(t, "2", scopeNumber(s))
	got, _ := run(t, s, 1, lost(3), bad, bad, lost(0))
	var id string
	for _, r := range got.Spec.Requirements {
		if r.Text == fresh.Text {
			id = r.ID
		}
	}
	if one := got.Details[id]; id == "" || len(got.Details) != 1 || one.Text != fresh.Text {
		t.Errorf("the entry of %q is not there: %+v in %+v", id, got.Details, got.Spec.Requirements)
	}
}

func TestImprovementWithoutDetails(t *testing.T) {
	s := unsourced()
	n := scopeNumber(s)
	for name, one := range map[string]answer{
		"nothing":      {},
		"empty list":   {Details: json.RawMessage(`[]`)},
		"no list":      {Details: json.RawMessage(`"no"`)},
		"no statement": {Details: listed(t, "R2", 99)},
		"has a source": {Details: listed(t, "R1", n)},
	} {
		got, _ := run(t, s, 3, lost(0), one)
		if got.Revision.Stop != session.StopNoGain || got.Changed || len(got.Details) != 0 || !failsTrace(got) {
			t.Errorf("%s: stopped by %q with %+v, failed %v", name, got.Revision.Stop, got.Details, got.Revision.Report.Failed)
		}
	}
	// What was there before stays.
	s.Details = map[string]session.Detail{"R2": {Text: quiet, Statement: s.ConfirmedStatements()[0].ID, Reason: "Too many mails are ignored."}}
	got, _ := run(t, s, 1, lost(3), named(s, "Better"), lost(0))
	if len(got.Details) != 1 || !got.Changed {
		t.Errorf("an improvement without the list lost the entry: %+v", got.Details)
	}
}

func TestImprovementKeepsRefusal(t *testing.T) {
	s := unsourced()
	s.Details = map[string]session.Detail{"R2": {Text: quiet, Statement: s.ConfirmedStatements()[0].ID, Reason: "No.", Refused: true}}
	got, model := run(t, s, 3, lost(0), answer{Details: listed(t, "R2", scopeNumber(s))})
	if len(got.Details) != 0 || !failsTrace(got) {
		t.Errorf("the model put it back: %+v", got.Details)
	}
	if !strings.Contains(model.prompts[1], `"no_detail":true`) {
		t.Error("the model does not hear that nobody needs it")
	}
}

func TestRulesForbidVisibleDetails(t *testing.T) {
	text := strings.Join(strings.Fields(rules), " ")
	for _, words := range []string{"`details`", "adds something that a person can see and decide never stands here", "a new button", "limit"} {
		if !strings.Contains(text, words) {
			t.Errorf("improve.md does not say %q", words)
		}
	}
	var sent struct{ Properties map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(schema), &sent); err != nil || sent.Properties["details"] == nil {
		t.Errorf("the schema has no details: %v", err)
	}
}
