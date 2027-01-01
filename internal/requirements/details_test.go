package requirements

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// replyDetailed is an answer with these requirements, and with raw JSON in details unless it is empty.
func replyDetailed(t *testing.T, list string, all ...plan.Requirement) string {
	t.Helper()
	answer := strings.TrimSuffix(reply(t, all...), "}")
	if list != "" {
		answer += `, "details": ` + list
	}
	return answer + "}"
}

// detailed returns the requirements and the details that count after they were noted in the session.
func detailed(t *testing.T, m *model, sess *session.Session) (plan.Spec, map[string]session.Detail) {
	t.Helper()
	spec, _, details, err := WriteWithDetails(t.Context(), m, sess)
	if err != nil {
		t.Fatal(err)
	}
	store(sess, spec)
	sess.NoteDetails(details)
	return spec, sess.CarefulDetails(spec)
}

func TestDetailsAreStoredByNumber(t *testing.T) {
	// The first entry is refused twice and left out, so the places of the answer are not the numbers.
	bad := requirement("Songs", "Each plant can sing.")
	sourced := requirement("Names", named)
	sourced.From = []int{3}
	answer := replyDetailed(t, `[{"requirement": "1", "statement": 3, "reason": "Songs."}, {"requirement": "2", "statement": 3, "reason": "Names."},
{"requirement": 3, "statement": 3, "reason": "A place\n must stay."}, {"requirement": "9", "statement": 3, "reason": "None."}]`,
		bad, sourced, requirement("Places", placed))
	m := &model{answers: []string{answer, answer}}
	sess := sessionWith(named, placed)
	spec, got := detailed(t, m, sess)
	r, _ := scenarioOf(t, spec, placed)
	if one := got[r.ID]; len(got) != 1 || one.Text != r.Text || one.Statement != "S3" || one.Reason != "A place must stay." {
		t.Fatalf("got %+v, want only %s", got, r.ID)
	}

	// A requirement that exists already is named by its number, and the model hears which ones have no source.
	sess = sessionWith(named, placed)
	old := requirement("Places", placed)
	old.ID, old.Epic, old.Scenarios[0].ID = "R4", "water", "R4.1"
	store(sess, plan.Spec{Last: 4, Requirements: []plan.Requirement{old}})
	m = &model{answers: []string{replyDetailed(t, `[{"requirement": "R4", "statement": 3, "reason": "A place must stay."}]`, sourced)}}
	if _, got := detailed(t, m, sess); len(got) != 1 || got["R4"].Text != old.Text {
		t.Errorf("got %+v, want only R4", got)
	}
	if seen := m.asked(t, 0).Requirements; len(seen) != 1 || seen[0].ID != "R4" || !seen[0].NoSource || seen[0].NoDetail {
		t.Errorf("the model sees %+v", seen)
	}
}

func TestModelHearsOfRefusedDetail(t *testing.T) {
	sess := sessionWith(named, placed)
	old := requirement("Places", placed)
	old.ID, old.Epic, old.Scenarios[0].ID = "R4", "water", "R4.1"
	store(sess, plan.Spec{Last: 4, Requirements: []plan.Requirement{old}})
	sess.Details = map[string]session.Detail{"R4": {Text: old.Text, Statement: "S3", Reason: "No.", Refused: true}}
	m := &model{answers: []string{replyDetailed(t, `[{"requirement": "R4", "statement": 3, "reason": "Again."}]`, requirement("Names", named))}}
	if _, got := detailed(t, m, sess); len(got) != 0 {
		t.Errorf("the model put it back: %+v", got)
	}
	if seen := m.asked(t, 0).Requirements; len(seen) != 1 || !seen[0].NoDetail {
		t.Errorf("the model sees %+v", seen)
	}
}

func TestAnswerWithoutDetails(t *testing.T) {
	want := write(t, &model{answers: []string{reply(t, requirement("Names", named))}}, sessionWith(named))
	for _, list := range []string{"", "null", "[]", `"no"`, `{"R1": "no"}`, `[7, {"requirement": "1", "statement": 3}, {"requirement": "1", "statement": "x", "reason": "No."},
{"requirement": "0", "statement": 3, "reason": "No."}, {"statement": 3, "reason": "No."}]`} {
		m := &model{answers: []string{replyDetailed(t, list, requirement("Names", named))}}
		spec, got := detailed(t, m, sessionWith(named))
		if len(got) != 0 || len(m.prompts) != 1 || plan.HashSpec(spec) != plan.HashSpec(want) {
			t.Errorf("%s gives %+v after %d questions", list, got, len(m.prompts))
		}
	}
	// Strict schemas need every field in required.
	for _, form := range []string{schema, changeSchema} {
		var sent struct {
			Required   []string
			Properties map[string]json.RawMessage
		}
		if err := json.Unmarshal([]byte(askingForDetails(askingForNoRequirement(form))), &sent); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"requirements", "sizes", "no_requirement", "details"} {
			if !slices.Contains(sent.Required, name) || sent.Properties[name] == nil {
				t.Errorf("the schema does not ask for %s", name)
			}
		}
	}
}

func TestRulesForbidVisibleDetails(t *testing.T) {
	for _, words := range []string{"`details`", "adds something that a person can see and decide never stands here", "a new button", "limit"} {
		if !strings.Contains(oneLine(rules), words) {
			t.Errorf("requirements.md does not say %q", words)
		}
	}
}
