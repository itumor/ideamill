package compare

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func decision(what, why string, alternatives ...string) plan.DesignDecision {
	return plan.DesignDecision{What: what, Why: why, Alternatives: alternatives}
}

func newDesign(decisions ...plan.DesignDecision) *plan.Design {
	return &plan.Design{
		Depth:     plan.DepthSmall,
		Parts:     []plan.DesignPart{{Topic: plan.TopicCurrentState, Text: "There is a list.", Evidence: []string{"E1"}}, {Topic: plan.TopicData, Text: "A plant has a name."}},
		Decisions: decisions,
		NotNeeded: []plan.DesignSkip{{Topic: plan.TopicMigration, Why: "Nothing is stored."}},
	}
}

func compareDesigns(a, b *plan.Design) Design {
	return Reports(session.Report{Spec: plan.Spec{Design: a}}, session.Report{Spec: plan.Spec{Design: b}}).Design
}

// namesOf returns the topic or the text of each entry.
func namesOf(list []DesignEntry) []string {
	out := []string{}
	for _, e := range list {
		if e.Kind == KindDecision {
			out = append(out, e.Text)
		} else {
			out = append(out, e.Kind+" "+e.Topic)
		}
	}
	return out
}

func TestOneDecisionOfTheDesignChanged(t *testing.T) {
	stays := decision("No cache", "It is fast", "A cache")
	old := decision("A file", "It is small", "A database")
	for name, c := range map[string]struct {
		now   plan.DesignDecision
		parts []string
	}{
		"what":         {decision("SQLite", "It is small", "A database"), []string{"text"}},
		"why":          {decision("A file", "Nobody runs a server", "A database"), []string{"why"}},
		"alternatives": {decision("A file", "It is small", "A server"), []string{"alternatives"}},
		"what and why": {decision("SQLite", "It is safe", "A database"), []string{"text", "why"}},
		"everything":   {decision("SQLite", "It is safe", "A file"), []string{"text", "why", "alternatives"}},
	} {
		t.Run(name, func(t *testing.T) {
			// The order of the decisions says nothing.
			got := compareDesigns(newDesign(old, stays), newDesign(stays, c.now))
			if len(got.Added) != 0 || len(got.Removed) != 0 || len(got.Changed) != 1 {
				t.Fatalf("got %+v", got)
			}
			one := got.Changed[0]
			if one.Kind != KindDecision || !slices.Equal(one.Parts, c.parts) {
				t.Errorf("changed %s %q", one.Kind, one.Parts)
			}
			if one.Before.Text != old.What || one.Before.Why != old.Why || one.After.Text != c.now.What || one.After.Why != c.now.Why {
				t.Errorf("before %+v, after %+v", one.Before, one.After)
			}
		})
	}
}

func TestEqualDesignsHaveNoChange(t *testing.T) {
	empty := newDesign(decision("A file", "It is small", "A database"))
	empty.Parts[1].Evidence = []string{} // the same as a missing list
	for name, pair := range map[string][2]*plan.Design{
		"equal":   {newDesign(decision("A file", "It is small", "A database")), empty},
		"without": {nil, nil},
	} {
		got := compareDesigns(pair[0], pair[1])
		if len(got.Added)+len(got.Changed)+len(got.Removed) != 0 {
			t.Errorf("%s: got %+v", name, got)
		}
		if data, err := json.Marshal(got); err != nil || strings.Contains(string(data), "null") {
			t.Errorf("%s: a list is nil: %s, %v", name, data, err)
		}
	}
}

func TestPartsOfTheDesign(t *testing.T) {
	before, after := newDesign(decision("A file", "It is small", "A database")), newDesign()
	after.Parts[0].Text = "There are two lists."
	after.Parts[1] = plan.DesignPart{Topic: plan.TopicMigration, Text: "The list moves."}
	after.NotNeeded = nil
	got := compareDesigns(before, after)
	if added := namesOf(got.Added); !slices.Equal(added, []string{"part migration"}) {
		t.Errorf("added %q", added)
	}
	if removed := namesOf(got.Removed); !slices.Equal(removed, []string{"part data_and_states", "A file", "not_needed migration"}) {
		t.Errorf("removed %q", removed)
	}
	if len(got.Changed) != 1 || got.Changed[0].Before.Text != "There is a list." || got.Changed[0].After.Text != "There are two lists." {
		t.Errorf("changed %+v", got.Changed)
	}
	if first := compareDesigns(nil, before); len(first.Added) != 4 || len(first.Changed) != 0 || len(first.Removed) != 0 {
		t.Errorf("a first design: %+v", first)
	}
}
