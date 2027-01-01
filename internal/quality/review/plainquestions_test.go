package review

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestReviewPromptWantsPlainWords(t *testing.T) {
	text := strings.Join(strings.Fields(rules), " ")
	for _, want := range []string{"plain words", "language in which the person wrote their idea", "R14", "S45", "no keys of tickets", "no SHALL", `"Add a requirement"`, "`plain_title`", "`plain_answer`"} {
		if !strings.Contains(text, want) {
			t.Errorf("review.md does not say %q", want)
		}
	}
}

func TestPlainFieldsAreOptional(t *testing.T) {
	var s struct {
		Properties struct {
			Findings struct {
				Items struct {
					Required   []string                   `json:"required"`
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"items"`
			} `json:"findings"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(schema), &s); err != nil {
		t.Fatal(err)
	}
	items := s.Properties.Findings.Items
	for _, name := range []string{"plain_title", "plain_answer"} {
		if _, ok := items.Properties[name]; !ok || slices.Contains(items.Required, name) {
			t.Errorf("%s: in the schema %v, required %v", name, ok, items.Required)
		}
	}

	one := finding(func(f *session.ReviewFinding) { f.Asks = "When does the night begin?" })
	recorded := strings.TrimSuffix(reply(t, one), "}]}") // as it was before there were plain words
	for name, test := range map[string]struct {
		more string
		want int
	}{
		"none":  {``, 0},
		"title": {`, "plain_title": "The night"`, 0},
		"blank": {`, "plain_title": "The night", "plain_answer": " "`, 0},
		"both":  {`, "plain_title": " The night ", "plain_answer": "It begins at ten."`, 1},
	} {
		model := &asked{answers: []string{fmt.Sprintf("%s%s}]}", recorded, test.more)}}
		found, questions, err := WithPlainQuestions(t.Context(), model, written(), nil)
		if err != nil || len(found) != 1 || len(questions) != test.want {
			t.Errorf("%s: findings %+v, questions %+v, %v", name, found, questions, err)
			continue
		}
		if got := questions[found[0].Key()]; test.want == 1 && (got.Title != "The night" || got.Recommended != "It begins at ten.") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
