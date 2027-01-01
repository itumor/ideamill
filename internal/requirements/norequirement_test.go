package requirements

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// replyWithout is an answer with one requirement for named, and with raw JSON in no_requirement unless it is empty. The
// requirement names the statements from.
func replyWithout(t *testing.T, list string, from ...int) string {
	t.Helper()
	r := requirement("Names", named)
	r.From = from
	answer := strings.TrimSuffix(reply(t, r), "}")
	if list != "" {
		answer += `, "no_requirement": ` + list
	}
	return answer + "}"
}

// judged returns the session of these tests with more kinds of statements.
func judged() *session.Session {
	sess := sessionWith(named)
	sess.Statements["S5"] = session.Statement{ID: "S5", Kind: session.KindConstraint, Text: "No cloud", Confirmed: true}
	sess.Statements["S6"] = session.Statement{ID: "S6", Kind: session.KindDecision, Text: "We do not use Planta", Confirmed: true}
	return sess
}

func decided(t *testing.T, sess *session.Session, answer string) (map[string]session.NoRequirement, *model) {
	t.Helper()
	m := &model{answers: []string{answer}}
	spec, got, err := WriteAll(t.Context(), m, sess)
	if err != nil || len(spec.Requirements) != 1 || len(m.prompts) != 1 {
		t.Fatalf("%d questions, %+v, %v", len(m.prompts), spec, err)
	}
	return got, m
}

func TestNoRequirementOnlyForDecisions(t *testing.T) {
	const all = `[{"statement": 1, "reason": "No."}, {"statement": 3, "reason": "No."}, {"statement": 4, "reason": "It is gone."},
{"statement": 5, "reason": "No."}, {"statement": 9, "reason": "There is none."}, {"statement": 2, "reason": " \n "},
{"statement": 6, "reason": "It is about\n a tool."}]`
	got, _ := decided(t, judged(), replyWithout(t, all))
	if one := got["S6"]; len(got) != 1 || one.Reason != "It is about a tool." || one.Text != "We do not use Planta" {
		t.Errorf("got %+v, want only S6", got)
	}
	if got, _ := decided(t, judged(), replyWithout(t, all, 6)); len(got) != 0 {
		t.Errorf("a requirement names S6, and the list has %+v", got)
	}

	// The model hears what the person said, and its entry does not count.
	sess := judged()
	sess.NoRequirement = map[string]session.NoRequirement{"S6": {Text: "We do not use Planta", Reason: "It is about a tool.", Needed: true}}
	got, m := decided(t, sess, replyWithout(t, all))
	if len(got) != 0 {
		t.Errorf("the person wants a requirement for S6, and the list has %+v", got)
	}
	if !slices.ContainsFunc(m.asked(t, 0).Statements, func(s statement) bool { return s.Number == 6 && s.Needs }) {
		t.Error("the model does not hear that S6 needs a requirement")
	}
}

func TestAnswerWithoutNoRequirement(t *testing.T) {
	for _, list := range []string{"", "null", "[]", `"no"`, `{"S6": "no"}`, `[7, {"statement": "S6", "reason": "No."}, {"statement": 6}]`} {
		if got, _ := decided(t, judged(), replyWithout(t, list)); len(got) != 0 {
			t.Errorf("%s gives %+v", list, got)
		}
	}
	// Strict schemas need every field in required.
	for _, form := range []string{schema, changeSchema} {
		var sent struct {
			Required   []string
			Properties map[string]json.RawMessage
		}
		if err := json.Unmarshal([]byte(askingForNoRequirement(form)), &sent); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"requirements", "sizes", "no_requirement"} {
			if !slices.Contains(sent.Required, name) || sent.Properties[name] == nil {
				t.Errorf("the schema does not ask for %s", name)
			}
		}
	}
}

func TestRulesForbidWrongSource(t *testing.T) {
	if !strings.Contains(oneLine(rules), "Never name a statement as the source of a requirement that says something else") {
		t.Error("requirements.md does not forbid a wrong source")
	}
}
