package quality

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestDetailDoesNotStopTheTraceCheck(t *testing.T) {
	s, r := good(), rubric(t)
	const text = "The system SHALL write a plant name with signs of HTML as plain text."
	setSpec(s, func(spec *plan.Spec) {
		first := spec.Requirements[0]
		second := plan.Requirement{ID: "R2", Epic: first.Epic, Name: "Plain names", Kind: "security", Critical: true, Text: text, Scenarios: first.Scenarios[1:]}
		second.Scenarios = []plan.Scenario{second.Scenarios[0]}
		second.Scenarios[0].ID = "R2.1"
		first.Scenarios = first.Scenarios[:1]
		spec.Last, spec.Requirements = 2, []plan.Requirement{first, second}
	})
	if got := failed(MandatoryChecks(s, &r)); !slices.Contains(got, MustTrace) {
		t.Fatalf("without an entry %q failed, want the trace among them", got)
	}
	statement := s.ConfirmedStatements()[0].ID
	s.Details = map[string]session.Detail{"R2": {Text: text, Statement: statement, Reason: "A name could break the mail."}}
	for _, check := range MandatoryChecks(s, &r) {
		if check.Name == MustTrace && !check.OK {
			t.Errorf("the detail stops all tickets: %+v", check.Reasons)
		}
	}
	for _, f := range Check(Input{Session: s}, r, nil).Findings {
		if f.Category == Trace {
			t.Errorf("the detail costs points: %+v", f)
		}
	}
}
