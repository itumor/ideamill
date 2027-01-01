package session

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

const assumedText = "The list shows 20 plants on a page"

// assuming returns a session with the scope item S1 and the assumption S2.
func assuming() *Session {
	s := &Session{Brief: Brief{InScope: []string{"A list of plants"}, Assumptions: []string{assumedText}}}
	s.NumberStatements(0, nil)
	return s
}

// decide puts a decision in the place of the assumption.
func decide(s *Session, what string, replaced ...Replacement) {
	s.Brief.Assumptions, s.Brief.Decisions = nil, []Decision{{What: what}}
	s.NumberStatements(1, replaced)
}

func TestConfirmedAssumptionIsFollowed(t *testing.T) {
	s := assuming()
	decide(s, "The list shows  20 plants\non a page") // only spaces do not count
	if s.Followed["S2"] != "S3" || !s.Statements["S2"].Gone || s.Statements["S3"].Kind != KindDecision {
		t.Fatalf("followed %v, statements %+v", s.Followed, s.Statements)
	}
	stored := plan.Spec{Requirements: []plan.Requirement{{ID: "R1", From: []int{1, 2, 3}}, {ID: "R2", From: []int{1}}, {ID: "R3"}}}
	got := s.FollowSpec(stored)
	if !slices.Equal(got.Requirements[0].From, []int{1, 3}) || !slices.Equal(got.Requirements[1].From, []int{1}) || got.Requirements[2].From != nil {
		t.Errorf("the sources are %+v", got.Requirements)
	}
	if !slices.Equal(stored.Requirements[0].From, []int{1, 2, 3}) {
		t.Errorf("the stored requirement changed: %v", stored.Requirements[0].From)
	}
}

func TestRewordedAssumptionIsFollowed(t *testing.T) {
	for name, c := range map[string]struct {
		old, next string
		want      bool
	}{
		"articles and be":     {"A mail is sent to the owner.", "The mail will be sent to an owner", true},
		"without reason":      {"Mails are sent at night. Why: People sleep then", "Mails are sent at night", true},
		"capitals and signs":  {`The list shows "20 plants"`, "the list shows 20 plants.", true},
		"German form":         {"Die Mail ist nachts da", "Die Mail ist nachts da.", true},
		"fewer words":         {"The list shows 20 plants on a page, sorted by name", "The list shows 20 plants on a page", false},
		"somebody more":       {"Admins can delete plants", "Admins and guests can delete plants", false},
		"a condition more":    {"Mails are sent", "Mails are sent before login", false},
		"turned round":        {"The owner notifies the guest", "The guest notifies the owner", false},
		"German turned round": {"Der Besitzer benachrichtigt den Gast", "Den Besitzer benachrichtigt der Gast", false},
		"other direction":     {"Data is sent to the server", "Data is sent by the server", false},
		"a name":              {"Group A sees the list", "Group sees the list", false},
		"other time":          {"Mails are sent", "Mails were sent", false},
		"other number":        {"The list shows 20 plants", "The list shows 30 plants", false},
		"below zero":          {"It warns at 5 degrees", "It warns at -5 degrees", false},
		"number in words":     {"Two people see the list", "People see the list", false},
		"negation":            {"Guests see the list", "Guests do not see the list", false},
		"short negation":      {"Guests can see the list", "Guests can't see the list", false},
		"only":                {"The owner sees the list", "Only the owner sees the list", false},
		"other unit":          {"It costs 5 €", "It costs 5 %", false},
		"German negation":     {"Gäste sehen die Liste", "Gäste sehen keine Liste", false},
		"other word":          {"Mails are sent at night", "Letters are sent at night", false},
		"no word in both":     {"The", "A", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := &Session{Brief: Brief{Assumptions: []string{c.old}}}
			s.NumberStatements(0, nil)
			decide(s, c.next, Replacement{Old: c.old, New: c.next})
			if _, ok := s.Followed["S1"]; ok != c.want {
				t.Errorf("followed %v, want %v", s.Followed, c.want)
			}
		})
	}
	s := assuming()
	decide(s, "The list shows 20 plants")
	if len(s.Followed) != 0 {
		t.Errorf("another text without an entry in replaced is followed: %v", s.Followed)
	}
}

func TestCorrectedAssumptionIsGone(t *testing.T) {
	const next = "The list shows 50 plants on a page"
	s := assuming()
	decide(s, next, Replacement{Old: assumedText, New: next, Quote: "50"})
	if len(s.Followed) != 0 || !s.Statements["S2"].Gone {
		t.Errorf("followed %v, S2 is %+v", s.Followed, s.Statements["S2"])
	}
	if got := s.Sources([]int{2}); !slices.Equal(got, []int{2}) {
		t.Errorf("the source is %v, want the old number", got)
	}
}

func TestFollowedHoldsAfterReopening(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.Create("Plants", "guided", "")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Followed == nil {
		t.Error("the map of a new session is nil")
	}
	for _, edit := range []func(*Session){
		func(v *Session) { v.Brief.Assumptions = []string{assumedText} },
		func(v *Session) { v.Brief.Assumptions, v.Brief.Decisions = nil, []Decision{{What: assumedText}} },
		func(v *Session) { v.Title = "A later change" },
	} {
		if _, err := store.Update(sess.ID, func(v *Session) error { edit(v); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	again, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := again.Get(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if from := got.Sources([]int{1}); !slices.Equal(from, []int{2}) || got.Statements["S2"].Gone {
		t.Errorf("S1 leads to %v, statements %+v", from, got.Statements)
	}
}

func TestFollowedOverSeveralSteps(t *testing.T) {
	s := &Session{Followed: map[string]string{"S1": "S2", "S2": "S5", "S7": "S8", "S8": "S7"}}
	if got := s.Sources([]int{1, 2, 3}); !slices.Equal(got, []int{5, 3}) {
		t.Errorf("sources %v, want S5 once and S3", got)
	}
	s.Sources([]int{7}) // a circle in a broken file ends
}
