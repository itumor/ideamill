package trace

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// unnamed returns the trace of the example without any source, with an entry for each statement. edit changes the entries.
func unnamed(edit func(map[string]session.NoRequirement)) Trace {
	return traced(func(sess *session.Session, r []plan.Requirement) []plan.Requirement {
		sess.NoRequirement = map[string]session.NoRequirement{}
		for id, st := range sess.Statements {
			sess.NoRequirement[id] = session.NoRequirement{Text: st.Text, Reason: "It is not about the program."}
		}
		if edit != nil {
			edit(sess.NoRequirement)
		}
		for i := range r {
			r[i].From = nil
		}
		return r
	})
}

// unspecified returns the statements with a gap.
func unspecified(got Trace) []string {
	ids := []string{}
	for _, g := range got.Gaps {
		if g.Kind == NotSpecified {
			ids = append(ids, g.Numbers...)
		}
	}
	return ids
}

func TestNoRequirementIsNoGap(t *testing.T) {
	got := unnamed(nil)
	if slices.Contains(unspecified(got), "S4") {
		t.Errorf("a gap for S4: %+v", got.Gaps)
	}
	if got.Needed != 3 || slices.ContainsFunc(got.Links, func(l Link) bool { return l.Statement == "S4" }) {
		t.Errorf("%d statements need a requirement, links %+v", got.Needed, got.Links)
	}
}

func TestNoRequirementKeepsOtherGaps(t *testing.T) {
	if got := unspecified(unnamed(nil)); !slices.Equal(got, []string{"S1", "S2", "S3"}) {
		t.Errorf("gaps for %v, want the outcome, the scope and the constraint", got)
	}
}

func TestNoRequirementOfOldText(t *testing.T) {
	for name, entry := range map[string]session.NoRequirement{
		"other text":          {Text: "Mail and letters", Reason: "It is not about the program."},
		"no reason":           {Text: "Mail only"},
		"the person wants it": {Text: "Mail only", Reason: "It is not about the program.", Needed: true},
	} {
		got := unnamed(func(all map[string]session.NoRequirement) { all["S4"] = entry })
		if !slices.Contains(unspecified(got), "S4") || got.Needed != 4 {
			t.Errorf("%s: no gap for S4 in %+v", name, got.Gaps)
		}
	}
}
