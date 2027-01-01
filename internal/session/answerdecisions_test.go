package session

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

// withoutEntries takes answer_decisions out of the file of a session, as in an older version.
func withoutEntries(t *testing.T, s *Store, id string) {
	t.Helper()
	file, err := os.ReadFile(s.path(id))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["answer_decisions"]; !ok {
		t.Fatal("the file has no answer_decisions")
	}
	delete(fields, "answer_decisions")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(id), file, 0o600); err != nil {
		t.Fatal(err)
	}
}

func decisionsOf(s *Session) []string {
	texts := []string{}
	for _, st := range s.LiveStatements() {
		if st.Kind == KindDecision && st.Confirmed {
			texts = append(texts, st.ID+" "+st.Text)
		}
	}
	return texts
}

func TestAnswerDecisionsNeverNil(t *testing.T) {
	s := open(t, t.TempDir())
	made := create(t, s, "Ideas")
	if made.AnswerDecisions == nil {
		t.Error("nil after create")
	}
	withoutEntries(t, s, made.ID)
	if got, err := s.Get(made.ID); err != nil || got.AnswerDecisions == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.AnswerDecisions = nil; return nil }); err != nil || got.AnswerDecisions == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestOldAnswersGetNumbers(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "old").ID
	if _, err := s.Update(id, func(x *Session) error {
		x.Brief.InScope = []string{"A list of plants"}
		x.Settled = map[string]Settled{
			"b": {Question: "How is the list sorted?", Answer: "The list is sorted by name.", By: ByPerson},
			"a": {Question: "May a device on a cable open the page?", Answer: "Yes.", By: ByPerson, Reason: "It is at home too."},
			"c": {Question: "What is the limit?", Answer: "At most 99 plants are allowed.", By: ByIdeamill, Reason: "It is enough."},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	withoutEntries(t, s, id)

	want := []string{"S2 May a device on a cable open the page? Yes.", "S3 The list is sorted by name."}
	first, err := s.Get(id)
	if err != nil || !slices.Equal(decisionsOf(first), want) {
		t.Fatalf("decisions %q, %v", decisionsOf(first), err)
	}
	if first.Quotes["The list is sorted by name."].Said == "" {
		t.Errorf("quotes %+v", first.Quotes)
	}
	second, err := open(t, data).Get(id)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Errorf("the second reading gives %+v, %v\nwant %+v", second, err, first)
	}
	// Also after it was written.
	if _, err := s.Update(id, func(*Session) error { return nil }); err != nil {
		t.Fatal(err)
	}
	third, err := s.Get(id)
	if err != nil || !reflect.DeepEqual(third.Statements, first.Statements) || !reflect.DeepEqual(third.Brief, first.Brief) ||
		!reflect.DeepEqual(third.AnswerDecisions, first.AnswerDecisions) {
		t.Errorf("after a write %+v, %v", third, err)
	}
}

// What the person took back in the interview does not come back with the next reading.
func TestDecisionTakenBackStaysAway(t *testing.T) {
	s := open(t, t.TempDir())
	id := create(t, s, "Ideas").ID
	if _, err := s.Update(id, func(x *Session) error {
		x.Settled["a"] = Settled{Question: "How?", Answer: "The list is sorted by name.", By: ByPerson}
		x.DecideAnswer("a")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(id, func(x *Session) error { x.Brief.Decisions = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(id)
	if err != nil || len(decisionsOf(got)) != 0 || len(got.Brief.Decisions) != 0 || len(got.NewAnswers()) != 0 {
		t.Errorf("decisions %q, %v", decisionsOf(got), err)
	}
}

func TestSameAnswerToTwoQuestions(t *testing.T) {
	const same = "Only the owner may do that."
	s := &Session{Settled: map[string]Settled{
		"a": {Question: "Who may remove a plant?", Answer: same, By: ByPerson},
		"b": {Question: "Who may add a plant", Answer: same, By: ByPerson},
	}}
	s.DecideAnswer("a")
	s.DecideAnswer("b")
	if got := decisionsOf(s); !slices.Equal(got, []string{"S1 " + same, "S2 Who may add a plant: " + same}) {
		t.Errorf("decisions %q", got)
	}
}

// An answer that closes a whole group replaces the older answers to its questions.
func TestAnswerToGroupReplacesOlderOnes(t *testing.T) {
	s := &Session{Settled: map[string]Settled{
		"a": {Question: "A?", Answer: "The list is sorted by name.", By: ByPerson},
		"b": {Question: "B?", Answer: "The list is sorted by place.", By: ByPerson},
	}}
	s.DecideAnswer("a")
	s.DecideAnswer("b")
	s.Settled["c"] = Settled{Question: "C?", Answer: "The list is sorted by age.", By: ByPerson}
	s.DecideAnswer("c", "a", "b")
	s.decideOldAnswers()
	if got := decisionsOf(s); !slices.Equal(got, []string{"S1 The list is sorted by age."}) {
		t.Errorf("decisions %q", got)
	}
}

func TestNewAnswersUntilTheyAreUsed(t *testing.T) {
	s := &Session{Settled: map[string]Settled{"a": {Question: "A?", Answer: "The list is sorted by name.", By: ByPerson}}}
	s.DecideAnswer("a")
	first := s.NewAnswers()
	if len(first) != 1 {
		t.Fatalf("new are %+v", first)
	}
	s.UseAnswers(first)
	if left := s.NewAnswers(); len(left) != 0 {
		t.Errorf("new again: %+v", left)
	}
	s.Settled["a"] = Settled{Question: "A?", Answer: "The list is sorted by place.", By: ByPerson}
	s.DecideAnswer("a")
	if again := s.NewAnswers(); len(again) != 1 || again[0].ID != first[0].ID {
		t.Errorf("after the correction new are %+v", again)
	}
	s.UseAnswers(first) // the model got the old text
	if len(s.NewAnswers()) != 1 {
		t.Error("the new text counts as used")
	}
}
