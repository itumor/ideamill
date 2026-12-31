package make

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

func TestMakeOpenPointsNeverReady(t *testing.T) {
	const point = "Who may see the receipts?"
	scope := []string{"add a receipt", "list receipts"}
	brief := briefOf(scope...)
	brief.Risks = []string{session.OpenPointMark + point, "Nobody uses it"}

	// The model forgets the open point at first, so the check sends the plan back.
	list := ticket("list", "box", scope[1], "add")
	asked := list
	asked.Open = []string{point}
	model := fake(t,
		outlineOf([]string{"m1"}, epicOf("box", "m1", scope...)),
		ticketList{[]plan.Ticket{ticket("add", "box", scope[0]), list}},
		changes{},
		changes{Tickets: []plan.Ticket{asked}},
	)
	result := run(t, model, brief, 4)
	wantGood(t, result)
	if !strings.Contains(model.requests[3].Prompt, "no ticket has the open point") {
		t.Errorf("the repair does not name the open point: %s", model.requests[3].Prompt)
	}

	for _, made := range result.Plan.Tickets {
		got := readiness.Check(made, result.Plan.Tickets).Result
		if depends := slices.Contains(made.Open, point); depends != (made.Key == "list") || depends == (got == readiness.Ready) {
			t.Errorf("the ticket %s with the open questions %q is %s", made.Key, made.Open, got)
		}
	}
}

func TestMakeNamesALostOpenPoint(t *testing.T) {
	const point = "Who may see the receipts?"
	brief := briefOf("add a receipt")
	brief.Risks = []string{session.OpenPointMark + point}
	model := fake(t,
		outlineOf([]string{"m1"}, epicOf("box", "m1", brief.InScope...)),
		ticketList{[]plan.Ticket{ticket("add", "box", brief.InScope[0])}},
		changes{}, changes{}, changes{},
	)
	result := run(t, model, brief, 5)
	if len(result.Problems) != 1 || !strings.Contains(result.Problems[0].Text, point) {
		t.Errorf("problems %+v", result.Problems)
	}
}
