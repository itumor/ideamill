package plan

import (
	"strings"
	"testing"
)

// "When" in a criterion is only an instruction for the model, not a rule for a plan.
func TestCheckAcceptsPlanWithoutWhen(t *testing.T) {
	p := validPlan()
	for i := range p.Tickets {
		p.Tickets[i].Acceptance = []string{
			"A job that does not stop for a person sends 0 messages.",
			"The message holds the ticket key and exactly one sentence of what is needed.",
		}
		for _, criterion := range p.Tickets[i].Acceptance {
			if strings.Contains(strings.ToLower(criterion), "when") {
				t.Fatalf("the criterion %q has a \"When\"", criterion)
			}
		}
	}
	if problems := Check(p, validInput()); len(problems) > 0 {
		t.Errorf("a plan without \"When\" has problems: %v", problems)
	}
}
