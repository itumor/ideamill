package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sortedText = "The list is sorted by name. Why: People look for a name."

// choosing returns a session with a small choice, which is S1, and an assumption of the interview, which is S2.
func choosing() *Session {
	s := &Session{
		Brief:        Brief{Assumptions: []string{sortedText, "The team is small"}},
		Settled:      map[string]Settled{"q": {Question: "How is it sorted?", Answer: "The list is sorted by name", By: ByIdeamill}},
		SmallChoices: map[string]string{"q": sortedText},
	}
	s.NumberStatements(NoMessage, nil)
	return s
}

func TestSmallChoicesAreNeverNil(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	made, err := store.Create("Plants", "autonomous", "")
	if err != nil {
		t.Fatal(err)
	}
	if made.SmallChoices == nil {
		t.Error("nil after creating")
	}
	path := filepath.Join(dir, "sessions", made.ID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"small_choices": {}`) {
		t.Error("the file does not have the empty map")
	}
	// A file of an older version does not have the field.
	older := strings.Replace(string(data), `"small_choices"`, `"something_else"`, 1)
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(made.ID); err != nil || got.SmallChoices == nil {
		t.Errorf("an older file: %v, error %v", got, err)
	}
	got, err := store.Update(made.ID, func(s *Session) error { s.SmallChoices = nil; return nil })
	if err != nil || got.SmallChoices == nil {
		t.Errorf("after writing: %v, error %v", got, err)
	}
}

func TestSmallChoiceRule(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*Session)
		want bool
	}{
		"as it was settled": {func(*Session) {}, true},
		"other spaces":      {func(s *Session) { s.SmallChoices["q"] = strings.ReplaceAll(sortedText, " ", "  ") }, true},
		"an older session":  {func(s *Session) { s.SmallChoices = nil }, false},
		"another entry":     {func(s *Session) { s.SmallChoices["q"] = "Something else" }, false},
		"not settled":       {func(s *Session) { s.Settled = nil }, false},
		"by the person":     {func(s *Session) { s.Settled["q"] = Settled{Answer: "The list is sorted by name", By: ByPerson} }, false},
		"another answer":    {func(s *Session) { s.Settled["q"] = Settled{Answer: "The list is sorted by date", By: ByIdeamill} }, false},
		"no answer":         {func(s *Session) { s.Settled["q"] = Settled{By: ByIdeamill} }, false},
		"about the code":    {func(s *Session) { s.Checks = map[string]Check{"S1": {State: CheckUnknown}} }, false},
	} {
		s := choosing()
		c.edit(s)
		if got := s.SmallChoice(s.Statements["S1"]); got != c.want {
			t.Errorf("%s: %t, want %t", name, got, c.want)
		}
		if s.SmallChoice(s.Statements["S2"]) {
			t.Errorf("%s: an assumption of the interview is a choice", name)
		}
	}
}

func TestDropCorrectedChoices(t *testing.T) {
	const (
		button = "This assumption is not right: " + sortedText + "\nInstead: Sort it by date."
		quote  = "Sort it by date"
	)
	byDate := Decision{What: "The list is sorted by date"}
	for name, c := range map[string]struct {
		message   string
		replaced  []Replacement
		assumed   []string
		decisions []Decision
		gone      bool
	}{
		"corrected with the button":    {button, nil, nil, []Decision{byDate}, true},
		"named in replaced":            {quote, []Replacement{{Old: sortedText, New: byDate.What, Quote: quote}}, nil, []Decision{byDate}, true},
		"its answer named in replaced": {quote, []Replacement{{Old: "The list is sorted by name.", Quote: quote}}, nil, nil, true},
		"replaced without a quote":     {"Add a title", []Replacement{{Old: sortedText, New: byDate.What, Quote: quote}}, nil, []Decision{byDate}, false},
		"replaced has something else":  {quote, []Replacement{{Old: "The team is small", Quote: quote}}, nil, nil, false},
		"it stays":                     {button, nil, []string{sortedText}, []Decision{byDate}, false},
		"left out in another round":    {"Add a title", nil, nil, []Decision{{What: "The list has a title"}}, false},
		"reworded in another round":    {"Add a title", nil, []string{"Names sort the list. Why: It helps."}, nil, false},
		"made a decision":              {"Yes, this assumption is right: " + sortedText, nil, nil, []Decision{{What: "The list is sorted by name.", Why: "People look for a name."}}, false},
		"named, but nothing new":       {button, nil, nil, nil, false},
	} {
		s := choosing()
		old := s.Brief
		s.Brief.Assumptions, s.Brief.Decisions = c.assumed, c.decisions
		s.DropCorrectedChoices(old, c.message, c.replaced)
		_, noted := s.SmallChoices["q"]
		if _, settled := s.Settled["q"]; noted == c.gone || settled == c.gone {
			t.Errorf("%s: noted %t, settled %t, want gone: %t", name, noted, settled, c.gone)
		}
	}

	s := choosing()
	old := s.Brief
	s.Settled["q"] = Settled{Answer: "The list is sorted by name", By: ByPerson}
	s.Brief.Assumptions, s.Brief.Decisions = nil, []Decision{byDate}
	s.DropCorrectedChoices(old, button, nil)
	if s.Settled["q"].By != ByPerson {
		t.Error("an answer of the person is gone")
	}
}
