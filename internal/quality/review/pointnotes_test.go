package review

import (
	"strings"
	"testing"
)

func TestReviewPromptWantsQuestionByItself(t *testing.T) {
	text := strings.Join(strings.Fields(rules), " ")
	for _, want := range []string{"can be understood by itself", "names the thing", `never begins with a word such as "this"`, "Numbers of tasks such as 2.1 do not stand in it"} {
		if !strings.Contains(text, want) {
			t.Errorf("review.md does not say %q", want)
		}
	}
}
