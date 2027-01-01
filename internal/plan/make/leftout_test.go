package make

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

const tapWords = "Make a second epic for the tap, and log in with a link"

var tapEpic = LeftOut{Wish: "Make a second epic for the tap", Why: "Epics cannot be changed here."}

// instructFully wants one question to the model and a list that is not nil.
func instructFully(t *testing.T, instruction string, answer any) ([]plan.Change, []LeftOut) {
	t.Helper()
	model := fake(t, answer)
	changes, left, err := InstructFully(context.Background(), model, planned(), instruction)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.requests) != 1 {
		t.Errorf("%d questions to the model, want 1", len(model.requests))
	}
	if changes == nil || left == nil {
		t.Errorf("changes %#v, left out %#v: want no nil", changes, left)
	}
	return changes, left
}

func wantLoginChange(t *testing.T, changes []plan.Change) {
	t.Helper()
	if len(changes) != 1 || changes[0].Key != "login" {
		t.Errorf("changes %+v, want the one of login", changes)
	}
}

func TestInstructLeftOut(t *testing.T) {
	answer := instructedFully{answerOf(loginChange("")), []LeftOut{tapEpic}}
	changes, left := instructFully(t, tapWords, answer)
	wantLoginChange(t, changes)
	if !slices.Equal(left, []LeftOut{tapEpic}) {
		t.Errorf("left out %+v", left)
	}
	wantLoginChange(t, instruct(t, planned(), tapWords, 1, answer)) // Instruct takes such an answer too

	changes, left = instructFully(t, tapWords, instructedFully{answerOf(), []LeftOut{tapEpic}})
	if len(changes) != 0 || !slices.Equal(left, []LeftOut{tapEpic}) {
		t.Errorf("without changes: %+v, left out %+v", changes, left)
	}
}

func TestInstructLeftOutAbsent(t *testing.T) {
	changes, left := instructFully(t, tapWords, answerOf(loginChange("")))
	wantLoginChange(t, changes)
	if len(left) != 0 {
		t.Errorf("left out %+v", left)
	}

	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(instructSchema), &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties["left_out"] == nil || slices.Contains(schema.Required, "left_out") {
		t.Errorf("left_out must be an optional part of the schema, required are %q", schema.Required)
	}
	if !strings.Contains(instructPrompt, "`left_out`") {
		t.Error("the rules do not ask for left_out")
	}
}

func TestInstructLeftOutNotQuoted(t *testing.T) {
	for _, wish := range []string{"", "  ", "Make a third epic", "make a second EPIC"} {
		changes, left := instructFully(t, tapWords,
			instructedFully{answerOf(loginChange("")), []LeftOut{{Wish: wish, Why: "No."}, tapEpic}})
		wantLoginChange(t, changes)
		if !slices.Equal(left, []LeftOut{tapEpic}) {
			t.Errorf("%q: left out %+v, want only the quote", wish, left)
		}
	}
	spaced := tapEpic
	spaced.Wish = " " + spaced.Wish + "\n"
	if _, left := instructFully(t, tapWords, instructedFully{answerOf(), []LeftOut{spaced}}); !slices.Equal(left, []LeftOut{tapEpic}) {
		t.Errorf("spaces around the quote: left out %+v", left)
	}
}
