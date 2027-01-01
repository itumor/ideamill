package evidence

import (
	"os"
	"strings"
	"testing"
)

func TestRulesSayWhatIsAChoice(t *testing.T) {
	file, err := os.ReadFile("assumptions.md") // the file that is embedded
	if err != nil {
		t.Fatal(err)
	}
	words := strings.Join(strings.Fields(string(file)), " ")
	for _, want := range []string{
		"An assumption about something that the plan creates is a choice and not technical",
		"Only what exists already can be confirmed or refuted by the code.",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("assumptions.md does not say %q", want)
		}
	}
}
