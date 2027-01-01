package session

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestRecommendationsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Plants")
	if made.Recommendations == nil {
		t.Error("nil after create")
	}

	// A file of an older version has no such field.
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["recommendations"]) != "{}" {
		t.Errorf("a new file has %s", fields["recommendations"])
	}
	delete(fields, "recommendations")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Recommendations == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	if got, err := s.Update(made.ID, func(x *Session) error { x.Recommendations = nil; return nil }); err != nil || got.Recommendations == nil {
		t.Errorf("after a write: nil or %v", err)
	}
}

func TestRecommendationsLapse(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Plants").ID
	update := func(change func(*Session)) {
		t.Helper()
		if _, err := s.Update(id, func(x *Session) error { change(x); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, ids ...string) {
		t.Helper()
		got, err := open(t, data).Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Recommendations) != len(ids) {
			t.Errorf("%s: %+v, want %q", when, got.Recommendations, ids)
		}
		for _, one := range ids {
			if got.Recommendations[one].Answer != "Yes, "+one {
				t.Errorf("%s: %q is %+v", when, one, got.Recommendations[one])
			}
		}
	}

	update(func(x *Session) {
		x.Plan = &plan.Plan{Tickets: []plan.Ticket{{Key: "send", Open: []string{"Who pays?", "???"}}}}
		x.Questions = []Question{{ID: "improve-1", Text: "Which server?"}}
		x.Brief.Risks = []string{OpenPointMark + "How often?", "It rains"}
		for one, text := range map[string]string{
			"ticket": "  who “pays” ", "signs": "???", "question": "which server", "point": "How  often", "risk": "It rains", "gone": "Who knows?",
		} {
			x.Recommendations[one] = Recommendation{Text: text, Answer: "Yes, " + one}
		}
	})
	want("all are open", "ticket", "signs", "question", "point")
	update(func(x *Session) { x.Plan.Tickets[0].Open = []string{"Who pays?"} })
	want("one left the ticket", "ticket", "question", "point")
	update(func(x *Session) { x.Questions = []Question{} })
	want("the question was answered", "ticket", "point")
	update(func(x *Session) { x.Brief.Risks = []string{} })
	want("the point was settled", "ticket")
	update(func(x *Session) { x.Plan = nil })
	want("no plan is left")
}
