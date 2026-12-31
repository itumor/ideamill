package plan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// realPlan reads the criteria of an exported plan and puts its tickets into an epic.
func realPlan(t *testing.T, name string) Plan {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "real", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var p Plan
	if err := json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	p.Epics = []Epic{{Key: "real", Title: "A real plan"}}
	for i := range p.Tickets {
		p.Tickets[i].Epic = "real"
	}
	return p
}

// specPlan has one epic with one ticket.
func specPlan(criteria ...string) Plan {
	return Plan{
		Epics:   []Epic{{Key: "water", Title: "Water the plants"}},
		Tickets: []Ticket{{Key: "remind", Epic: "water", Title: "Remind a person", Acceptance: criteria}},
	}
}

func wantNoProblems(t *testing.T, p Plan, s Spec) {
	t.Helper()
	if problems := CheckSpec(p, s); len(problems) > 0 {
		t.Errorf("CheckSpec finds %v", problems)
	}
}

func TestSpecRealPlans(t *testing.T) {
	for name, want := range map[string]int{"open-ideas": 15, "stop-alerts": 10} {
		t.Run(name, func(t *testing.T) {
			p := realPlan(t, name)
			s := Complete(p, Spec{})
			carried := map[Criterion]bool{}
			for _, r := range s.Requirements {
				for _, one := range r.Scenarios {
					if !one.Plain {
						t.Errorf("%s is not plain", one.ID)
					}
					for _, c := range one.Of {
						carried[c] = true
					}
				}
			}
			n := 0
			for _, ticket := range p.Tickets {
				for _, text := range ticket.Acceptance {
					n++
					if !carried[Criterion{ticket.Key, text}] {
						t.Errorf("no scenario carries %q", text)
					}
				}
			}
			if n != want || len(carried) != want {
				t.Errorf("the plan has %d criteria and the scenarios carry %d, want %d", n, len(carried), want)
			}
			wantNoProblems(t, p, s)
		})
	}
}

func TestSpecLongCriterion(t *testing.T) {
	long := strings.Repeat("ä", 699) + "."
	p := specPlan(long)
	s := Complete(p, Spec{})
	if len(s.Requirements) != 1 {
		t.Fatalf("got %d requirements, want 1", len(s.Requirements))
	}
	r := s.Requirements[0]
	if r.Text != "The system SHALL meet the criterion in the scenario below." {
		t.Errorf("the text is %q", r.Text)
	}
	one := r.Scenarios[0]
	if !slices.Contains(one.Then, long) || !slices.Contains(one.Of, Criterion{"remind", long}) {
		t.Errorf("the whole criterion does not stand in the scenario: %+v", one)
	}
	wantNoProblems(t, p, s)

	// The limit counts the whole text, not only the criterion.
	for _, extra := range []int{0, 1} {
		criterion := strings.Repeat("x", maxRequirement-len(meets)+extra)
		text := Complete(specPlan(criterion), Spec{}).Requirements[0].Text
		if short := strings.Contains(text, criterion); short != (extra == 0) || length(text) > maxRequirement {
			t.Errorf("%d characters over the limit: the text has %d characters", extra, length(text))
		}
	}
}

func TestSpecConditionAndResult(t *testing.T) {
	tests := []struct{ name, criterion, when, then string }{
		{"understood", "When a plant is dry, the page shows a drop.", "a plant is dry", "the page shows a drop"},
		{"two lines", "When a plant is dry,\n  the page shows a drop.", "a plant is dry", "the page shows a drop"},
		{"not understood", "Each plant has a name.", `the ticket "Remind a person" is checked`, "Each plant has a name."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := specPlan(tt.criterion)
			s := Complete(p, Spec{})
			one := s.Requirements[0].Scenarios[0]
			if !slices.Equal(one.When, []string{tt.when}) || !slices.Equal(one.Then, []string{tt.then}) {
				t.Errorf("got when %q, then %q", one.When, one.Then)
			}
			if !slices.Equal(one.Of, []Criterion{{"remind", tt.criterion}}) {
				t.Errorf("the scenario carries %q", one.Of)
			}
			wantNoProblems(t, p, s)
		})
	}
}

func TestSpecCompleteTwice(t *testing.T) {
	for _, name := range []string{"open-ideas", "stop-alerts"} {
		p := realPlan(t, name)
		once := Complete(p, Spec{})
		if twice := Complete(p, once); !reflect.DeepEqual(once, twice) {
			t.Errorf("%s: the second run changed something:\n%+v\n%+v", name, once, twice)
		}
	}
	// The same criterion twice in a ticket and a blank one are no reason for another requirement.
	p := specPlan("Each plant has a name.", " ", "Each plant has a name.")
	s := Complete(p, Spec{})
	if len(s.Requirements) != 1 {
		t.Errorf("got %d requirements, want 1", len(s.Requirements))
	}
	wantNoProblems(t, p, s)
}

func TestSpecNumberIsNotUsedAgain(t *testing.T) {
	p := specPlan("Each plant has a name.", "Each plant has a place.")
	s := Complete(p, Spec{})
	if got := s.Requirements[1].ID; got != "R2" {
		t.Fatalf("the second requirement has the number %q, want R2", got)
	}
	s.Requirements = s.Requirements[:1]
	p.Tickets[0].Acceptance[1] = "Each plant has a picture."
	s = Complete(p, s)
	if got := s.Requirements[1]; got.ID != "R3" || got.Scenarios[0].ID != "R3.1" {
		t.Errorf("the new requirement has the numbers %q and %q, want R3 and R3.1", got.ID, got.Scenarios[0].ID)
	}
	wantNoProblems(t, p, s)

	// A number that is there already counts, even if Last is too low.
	s.Last = 0
	p.Tickets[0].Acceptance = append(p.Tickets[0].Acceptance, "Each plant has a pot.")
	if s = Complete(p, s); s.Requirements[2].ID != "R4" || s.Last != 4 {
		t.Errorf("got the number %q and last %d, want R4 and 4", s.Requirements[2].ID, s.Last)
	}
}

func TestSpecUnknownCriterion(t *testing.T) {
	p := specPlan("Each plant has a name.")
	s := Complete(p, Spec{})
	s.Requirements[0].Scenarios[0].Of = append(s.Requirements[0].Scenarios[0].Of, Criterion{"remind", "Each plant can sing."})
	problems := CheckSpec(p, s)
	if len(problems) != 1 || problems[0].Key != "R1.1" || !strings.Contains(problems[0].Text, "Each plant can sing.") {
		t.Errorf("got %v, want one problem of R1.1 that names the criterion", problems)
	}
}

func TestSpecNamesAreUnique(t *testing.T) {
	p := specPlan("Each plant has a name.", "Each plant has a place.")
	p.Epics = append(p.Epics, Epic{Key: "sun"})
	p.Tickets = append(p.Tickets,
		Ticket{Key: "again", Epic: "water", Title: "remind a PERSON", Acceptance: []string{"Each plant has a pot."}},
		Ticket{Key: "other", Epic: "sun", Title: "Remind a person", Acceptance: []string{"Each plant has a lamp."}},
		Ticket{Key: "untitled", Epic: "sun", Acceptance: []string{"Each lamp has a switch."}})
	s := Complete(p, Spec{})
	var names []string
	for _, r := range s.Requirements {
		names = append(names, r.Name)
	}
	want := []string{"Remind a person", "Remind a person (2)", "remind a PERSON (3)", "Remind a person", "untitled"}
	if !slices.Equal(names, want) {
		t.Errorf("got  %q\nwant %q", names, want)
	}
	wantNoProblems(t, p, s)
}

func TestSpecCompleteKeepsItsInput(t *testing.T) {
	p := specPlan("Each plant has a name.")
	s := Complete(p, Spec{})
	s.Requirements = slices.Grow(s.Requirements, 5) // room that an append could write into
	p.Tickets[0].Acceptance = append(p.Tickets[0].Acceptance, "Each plant has a place.")
	if got := Complete(p, s); len(got.Requirements) != 2 {
		t.Fatalf("got %d requirements, want 2", len(got.Requirements))
	}
	if s.Last != 1 || len(s.Requirements) != 1 || s.Requirements[:2][1].ID != "" {
		t.Errorf("Complete changed the specification that it got: %+v", s)
	}
}

func TestCheckSpecProblems(t *testing.T) {
	tests := []struct {
		name   string
		change func(s *Spec)
		key    string
		want   string
	}{
		{"criterion without a scenario", func(s *Spec) { s.Requirements = s.Requirements[:1] }, "remind", `"Each plant has a place."`},
		{"scenario without a source", func(s *Spec) { s.Requirements[0].Scenarios[0].Of = nil }, "R1.1", "no source"},
		{"requirement without a source", func(s *Spec) { s.Requirements[0].Scenarios[0].Of = nil }, "R1", "no source"},
		{"unknown epic", func(s *Spec) { s.Requirements[0].Epic = "moon" }, "R1", `"moon"`},
		{"unknown ticket", func(s *Spec) { s.Requirements[0].Scenarios[0].Of[0].Ticket = "sing" }, "R1.1", `"sing"`},
		{"equal names", func(s *Spec) { s.Requirements[1].Name = "REMIND a person" }, "R2", "have the name"},
		{"no scenario", func(s *Spec) { s.Requirements[0].Scenarios = nil }, "R1", "no scenario"},
		{"no when", func(s *Spec) { s.Requirements[0].Scenarios[0].When = nil }, "R1.1", "no when"},
		{"blank then", func(s *Spec) { s.Requirements[0].Scenarios[0].Then = []string{" "} }, "R1.1", "no then"},
		{"long text", func(s *Spec) { s.Requirements[0].Text += strings.Repeat("x", 500) }, "R1", "at most 500"},
		{"no duty", func(s *Spec) { s.Requirements[0].Text = "The system shall water." }, "R1", "neither SHALL nor MUST"},
		{"wrong number", func(s *Spec) { s.Requirements[0].ID = "R01" }, "R01", "wrong number"},
		{"number above the last", func(s *Spec) { s.Last = 1 }, "R2", "higher number"},
		{"doubled number", func(s *Spec) { s.Requirements[1].ID = "R1" }, "R1", "two requirements have the number"},
		{"scenario of another number", func(s *Spec) { s.Requirements[0].Scenarios[0].ID = "R2.1" }, "R2.1", "wrong number"},
		{"doubled scenario", func(s *Spec) {
			r := &s.Requirements[0]
			r.Scenarios = append(r.Scenarios, r.Scenarios[0])
		}, "R1.1", "two scenarios have the number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := specPlan("Each plant has a name.", "Each plant has a place.")
			s := Complete(p, Spec{})
			wantNoProblems(t, p, s)
			tt.change(&s)
			problems := CheckSpec(p, s)
			if !slices.ContainsFunc(problems, func(one Problem) bool {
				return one.Key == tt.key && strings.Contains(one.Text, tt.want)
			}) {
				t.Errorf("got %v, want a problem of %q with %q", problems, tt.key, tt.want)
			}
		})
	}
}
