package make

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestTicketsPromptHasCriterionRule(t *testing.T) {
	model := fake(t,
		outlineOf([]string{"m1"}, epicOf("box", "m1", "list receipts")),
		ticketList{[]plan.Ticket{ticket("list", "box", "list receipts")}},
		changes{},
	)
	run(t, model, briefOf("list receipts"), 3)

	// The second question is the one for the tickets. Line breaks in the file do not matter.
	system := model.requests[1].System
	if !strings.HasSuffix(system, ticketsPrompt) {
		t.Fatal("the second question is not the one for the tickets")
	}
	system = strings.Join(strings.Fields(system), " ")
	for _, want := range []string{
		`"When <one condition>, <one result>" with exactly one comma`,
		`such as "When a job ends without a stop, no message is sent"`,
		`A fact that always holds stays a plain sentence.`,
		`Every ticket has at least one criterion with "When".`,
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions for the tickets do not contain %q", want)
		}
	}
}
