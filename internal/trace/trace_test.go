package trace

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// example returns a published session in which everything is linked: S1 to S4 need a requirement, S5 to S8 do not.
func example() *session.Session {
	scenario := func(id, ticket, text string) plan.Scenario {
		return plan.Scenario{ID: id, Of: []plan.Criterion{{Ticket: ticket, Text: text}}, Test: "test of " + id}
	}
	return &session.Session{
		Stage: session.StagePublished,
		Repo:  "octo/shop",
		Statements: map[string]session.Statement{
			"S1": {ID: "S1", Kind: session.KindOutcome, Text: "No plant dies", Confirmed: true},
			"S2": {ID: "S2", Kind: session.KindInScope, Text: "A reminder", Confirmed: true},
			"S3": {ID: "S3", Kind: session.KindConstraint, Text: "Works offline", Confirmed: true},
			"S4": {ID: "S4", Kind: session.KindDecision, Text: "Mail only", Confirmed: true},
			"S5": {ID: "S5", Kind: session.KindOutOfScope, Text: "An app", Confirmed: true},
			"S6": {ID: "S6", Kind: session.KindTerm, Text: "Plant: a thing in a pot"},
			"S7": {ID: "S7", Kind: session.KindProblem, Text: "Plants die"},
			"S8": {ID: "S8", Kind: session.KindInScope, Text: "A shop", Confirmed: true, Gone: true},
		},
		Issues: map[string]session.Issue{
			"plants": {Repo: "octo/shop", Number: 1}, "mail": {Repo: "octo/shop", Number: 2}, "cache": {Repo: "octo/shop", Number: 3},
		},
		Plan: &plan.Plan{
			Epics: []plan.Epic{{Key: "plants"}},
			Tickets: []plan.Ticket{
				{Key: "mail", Epic: "plants", Title: "Mail", Acceptance: []string{"A mail comes", "It names the plant"}},
				{Key: "cache", Epic: "plants", Title: "Cache", Acceptance: []string{"It works offline"}},
			},
		},
		Specs: map[string]plan.Spec{"": {Last: 3, Requirements: []plan.Requirement{
			{ID: "R1", Text: "The system SHALL send a mail", From: []int{1, 2}, Scenarios: []plan.Scenario{scenario("R1.1", "mail", "A mail comes")}},
			{ID: "R2", Text: "The mail SHALL name the plant", From: []int{4}, Scenarios: []plan.Scenario{scenario("R2.1", "mail", "It names the plant")}},
			{ID: "R3", Text: "The system SHALL work offline", From: []int{3}, Scenarios: []plan.Scenario{scenario("R3.1", "cache", "It works offline")}},
		}}},
	}
}

// traced returns the trace of the example after a change. The specification belongs to the changed plan.
func traced(change func(sess *session.Session, requirements []plan.Requirement) []plan.Requirement) Trace {
	sess := example()
	spec := sess.Specs[""]
	if change != nil {
		spec.Requirements = change(sess, spec.Requirements)
	}
	sess.Specs = map[string]plan.Spec{plan.Hash(*sess.Plan): spec}
	return Of(sess)
}

// brief writes a gap as "kind: numbers", with an exclamation mark if it is critical.
func brief(gaps []Gap) []string {
	list := []string{}
	for _, g := range gaps {
		line := g.Kind + ": " + strings.Join(g.Numbers, " ")
		if g.Critical {
			line += " !"
		}
		list = append(list, line)
	}
	return list
}

func wantGaps(t *testing.T, got Trace, want ...string) {
	t.Helper()
	if list := brief(got.Gaps); !slices.Equal(list, want) {
		t.Errorf("gaps %q, want %q", list, want)
	}
	for _, g := range got.Gaps {
		if !strings.HasSuffix(g.Text, ".") {
			t.Errorf("%s %v has no sentence: %q", g.Kind, g.Numbers, g.Text)
		}
	}
}

func TestScopeItemWithoutRequirement(t *testing.T) {
	got := traced(func(_ *session.Session, r []plan.Requirement) []plan.Requirement {
		r[0].From = []int{1}
		return r
	})
	wantGaps(t, got, "not_specified: S2")
	if !slices.Contains(got.Links, Link{Statement: "S2"}) {
		t.Errorf("no link shows S2 alone: %+v", got.Links)
	}
	if got.Needed != 4 || got.Covered != 3 {
		t.Errorf("%d of %d are covered, want 3 of 4", got.Covered, got.Needed)
	}
}

func TestRequirementWithoutTicket(t *testing.T) {
	for name, of := range map[string][]plan.Criterion{"none": nil, "missing": {{Ticket: "gone", Text: "A bell rings"}}} {
		t.Run(name, func(t *testing.T) {
			got := traced(func(_ *session.Session, r []plan.Requirement) []plan.Requirement {
				return append(r, plan.Requirement{ID: "R4", Text: "A bell SHALL ring", Scenarios: []plan.Scenario{{ID: "R4.1", Test: "listen", Of: of}}})
			})
			wantGaps(t, got, "not_built: R4")
			if !slices.Contains(got.Links, Link{Requirement: "R4", Scenario: "R4.1", Test: "listen"}) {
				t.Errorf("the link of R4 is missing: %+v", got.Links)
			}
		})
	}
}

func TestEverythingLinked(t *testing.T) {
	got := traced(nil)
	if got.Gaps == nil || len(got.Gaps) != 0 {
		t.Errorf("gaps %v, want an empty list", brief(got.Gaps))
	}
	for id, want := range map[string]Link{
		"S1": {"S1", "R1", "R1.1", "mail", "test of R1.1", 2},
		"S2": {"S2", "R1", "R1.1", "mail", "test of R1.1", 2},
		"S3": {"S3", "R3", "R3.1", "cache", "test of R3.1", 3},
		"S4": {"S4", "R2", "R2.1", "mail", "test of R2.1", 2},
	} {
		if !slices.Contains(got.Links, want) {
			t.Errorf("%s does not lead to its ticket and its test: %+v", id, got.Links)
		}
	}
	if got.Needed != 4 || got.Covered != 4 {
		t.Errorf("%d of %d are covered, want 4 of 4", got.Covered, got.Needed)
	}
}

func TestDoubleRequirements(t *testing.T) {
	got := traced(func(_ *session.Session, r []plan.Requirement) []plan.Requirement {
		r[2].Text = " the SYSTEM shall\tsend  a mail"
		return r
	})
	wantGaps(t, got, "double: R1 R3 !")

	got = traced(func(_ *session.Session, r []plan.Requirement) []plan.Requirement {
		r[2].Scenarios[0].Of = append(r[2].Scenarios[0].Of, r[1].Scenarios[0].Of...)
		return r
	})
	wantGaps(t, got, "double: R2 R3 !")
}

// Plain requirements of long criteria have one sentence in common, which says nothing.
func TestLongCriteriaAreNotDouble(t *testing.T) {
	for want, second := range map[string]string{"": strings.Repeat("b", 600), "double: R1 R2": strings.Repeat("A", 600)} {
		sess := example()
		sess.Statements, sess.Stage = nil, session.StagePlanned
		sess.Plan.Tickets[0].Acceptance = []string{strings.Repeat("a", 600), second}
		sess.Plan.Tickets = sess.Plan.Tickets[:1]
		sess.Issues = nil
		spec := plan.Complete(*sess.Plan, plan.Spec{})
		if spec.Requirements[0].Text != belowText {
			t.Fatalf("a long criterion becomes %q", spec.Requirements[0].Text)
		}
		sess.Specs = map[string]plan.Spec{plan.Hash(*sess.Plan): spec}
		doubles := slices.DeleteFunc(Of(sess).Gaps, func(g Gap) bool { return g.Kind != Double })
		if got := strings.Join(brief(doubles), ", "); got != want {
			t.Errorf("doubles %q, want %q", got, want)
		}
	}
}

func TestOtherGaps(t *testing.T) {
	type requirements = []plan.Requirement
	for _, test := range []struct {
		name   string
		change func(*session.Session, requirements) requirements
		want   []string
	}{
		{"scenario without a test", func(_ *session.Session, r requirements) requirements {
			r[2].Scenarios[0].Test = " "
			return r
		}, []string{"not_tested: R3.1"}},
		{"critical requirement", func(_ *session.Session, r requirements) requirements {
			r[2].Critical, r[2].Scenarios[0].Test = true, ""
			return r
		}, []string{"not_tested: R3.1 !"}},
		{"outcome and decision", func(_ *session.Session, r requirements) requirements {
			r[0].From, r[1].From = []int{2}, []int{3}
			return r
		}, []string{"not_specified: S1 !", "not_specified: S4 !"}},
		{"requirement without a statement", func(_ *session.Session, r requirements) requirements {
			return append(r[:2], plan.Requirement{ID: "R3", Text: "It SHALL work", Scenarios: r[2].Scenarios})
		}, []string{"not_specified: S3", "without_source: R3"}},
		{"scenario without a criterion", func(_ *session.Session, r requirements) requirements {
			r[2].Scenarios = append(r[2].Scenarios, plan.Scenario{ID: "R3.2", Test: "look"})
			return r
		}, []string{"without_source: R3.2"}},
		{"ticket and criterion without a requirement", func(s *session.Session, r requirements) requirements {
			s.Plan.Tickets[1].Acceptance = append(s.Plan.Tickets[1].Acceptance, "It is fast", " ")
			s.Plan.Tickets = append(s.Plan.Tickets, plan.Ticket{Key: "logo", Acceptance: []string{"It is green", "It is round"}})
			s.Issues["logo"] = session.Issue{Repo: "octo/shop", Number: 4}
			return r
		}, []string{"without_source: cache", "without_source: logo"}},
		{"statement that is missing or gone", func(_ *session.Session, r requirements) requirements {
			r[2].From = []int{3, 8, 99, 99}
			return r
		}, []string{"unknown: R3 S8", "unknown: R3 S99"}},
		{"ticket or criterion that is missing", func(_ *session.Session, r requirements) requirements {
			s := &r[2].Scenarios[0]
			s.Of = append(s.Of, plan.Criterion{Ticket: "gone", Text: "a"}, plan.Criterion{Ticket: "gone", Text: "b"}, plan.Criterion{Ticket: "cache", Text: "c"})
			return r
		}, []string{"unknown: R3.1 gone", "unknown: R3.1 cache"}},
		{"issue without a ticket", func(s *session.Session, r requirements) requirements {
			s.Issues["old"] = session.Issue{Repo: "octo/shop", Number: 9}
			s.Issues["older"] = session.Issue{Repo: "jira:jira.example.org/SHOP", Number: 7}
			return r
		}, []string{"unknown: old #9", "unknown: older SHOP-7"}},
		{"ticket without an issue", func(s *session.Session, r requirements) requirements {
			s.Issues["mail"] = session.Issue{Repo: "octo/shop"} // nobody knows whether it was created
			delete(s.Issues, "cache")
			return r
		}, []string{"not_published: mail !", "not_published: cache"}},
		{"not published yet", func(s *session.Session, r requirements) requirements {
			s.Stage, s.Issues = session.StageApproved, nil
			return r
		}, nil},
		{"ticket left to an old issue", func(s *session.Session, r requirements) requirements {
			delete(s.Issues, "cache")
			s.Doubles = map[string]session.Double{"cache": {Repo: s.Repo, Number: 5, Ticket: session.TicketHash(s.Plan.Tickets[1]), Choice: session.ChoiceLeave}}
			return r
		}, nil},
	} {
		t.Run(test.name, func(t *testing.T) { wantGaps(t, traced(test.change), test.want...) })
	}
}

func TestNothingToTrace(t *testing.T) {
	other := example() // its specification belongs to another plan
	for _, sess := range []*session.Session{{}, other} {
		if got := Of(sess); got.Links == nil || got.Gaps == nil || len(got.Links)+len(got.Gaps) != 0 {
			t.Errorf("trace %+v, want empty lists", got)
		}
	}
}
