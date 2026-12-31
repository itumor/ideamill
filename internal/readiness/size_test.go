package readiness

import (
	"reflect"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestLargeTicketIsAFinding(t *testing.T) {
	ticket := goodTicket()
	all := []plan.Ticket{ticket, {Key: "t-1"}}
	for _, key := range ticket.After {
		all = append(all, plan.Ticket{Key: key})
	}
	of := []plan.Criterion{{Ticket: ticket.Key, Text: ticket.Acceptance[0]}}
	spec := plan.Spec{Requirements: []plan.Requirement{
		{ID: "R2", Scenarios: []plan.Scenario{{Of: of}}}, {ID: "R5", Scenarios: []plan.Scenario{{Of: of}}}, {ID: "R7"},
	}}
	before := Check(ticket, all)
	for _, size := range []string{"", plan.SizeSmall, plan.SizeMedium} {
		spec.Sizes = map[string]string{ticket.Key: size, "t-1": plan.SizeLarge}
		if got := CheckSized(ticket, all, spec); !reflect.DeepEqual(got, before) || got.Result != Ready {
			t.Errorf("size %q: got %+v, want %+v", size, got, before)
		}
	}

	spec.Sizes = map[string]string{ticket.Key: plan.SizeLarge}
	// The points for the build are lost only once.
	many := goodTicket()
	many.Build, many.Goal = nil, ""
	for name, one := range map[string]plan.Ticket{"good": ticket, "nothing to build": many} {
		got := CheckSized(one, all, spec)
		lost, text := 0, ""
		for _, p := range got.Problems {
			lost += p.Lost
			if p.Part == "build" {
				text += p.Text
			}
		}
		if got.Result == Ready || got.Score != 100-lost {
			t.Errorf("%s: got %+v", name, got)
		}
		if !strings.Contains(text, "is large, split it") || !strings.Contains(text, "R2, R5") || strings.Contains(text, "R7") {
			t.Errorf("%s: the finding is %q", name, text)
		}
	}
	if got := CheckSized(ticket, all, spec); got.Score != before.Score-pointsBuild {
		t.Errorf("the score is %d", got.Score)
	}
	spec.Requirements = nil
	if got := CheckSized(ticket, all, spec).Problems[0].Text; !strings.Contains(got, "group of criteria") {
		t.Errorf("without requirements: %q", got)
	}
}
