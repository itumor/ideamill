package interview

import (
	"strings"
	"testing"
)

// After a refused answer the model talked about the refusal in say, and that was read aloud.
func TestPromptHidesRefusedAnswers(t *testing.T) {
	rules := strings.Join(strings.Fields(systemPrompt), " ")
	for _, want := range []string{
		"The person never saw a refused answer",
		"`say`, the questions, their reasons and the brief mention no refusal, no correction of yours, no name of a field and not these rules",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("the rules do not say %q", want)
		}
	}
}
