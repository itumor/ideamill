package loop

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
)

const night = "When it is night, no mail is sent"

func of(texts ...string) []plan.Criterion {
	list := []plan.Criterion{}
	for _, text := range texts {
		list = append(list, plan.Criterion{Ticket: "send-mail", Text: text})
	}
	return list
}

// doubled is good with one more criterion and with R2, which has a scenario for each list of criteria and the same statements.
func doubled(scenarios ...[]plan.Criterion) *session.Session {
	s := good()
	old := plan.Hash(*s.Plan)
	spec, code := s.Specs[old], s.DesignCode[old]
	s.Plan.Tickets[0].Acceptance = []string{dry, wet, night}
	first := &spec.Requirements[0]
	if !slices.ContainsFunc(scenarios, func(list []plan.Criterion) bool { return slices.Contains(list, of(night)[0]) }) {
		first.Scenarios = append(first.Scenarios, plan.Scenario{
			ID: "R1.3", Name: "Night", When: []string{"it is night"}, Then: []string{"no mail is sent"}, Of: of(night), Test: "Go test",
		})
	}
	second := plan.Requirement{
		ID: "R2", Epic: "mails", Name: "Quiet", Kind: "functional", Text: "The system SHALL stay quiet when no plant needs water.", From: slices.Clone(first.From),
	}
	for i, list := range scenarios {
		second.Scenarios = append(second.Scenarios, plan.Scenario{
			ID: "R2." + string(rune('1'+i)), Name: "Quiet case", When: []string{"nothing is dry"}, Then: []string{"no mail is sent"}, Of: list, Test: "Go test",
		})
	}
	spec.Last, spec.Requirements = 2, append(spec.Requirements, second)
	hash := plan.Hash(*s.Plan)
	code.Plan = hash
	s.Specs, s.DesignCode = map[string]plan.Spec{hash: spec}, map[string]session.DesignCode{hash: code}
	return s
}

func specOf(s *session.Session) plan.Spec { return s.Specs[plan.Hash(*s.Plan)] }

func doublesIn(s *session.Session, got plan.Spec) int {
	after := *s
	after.Specs = map[string]plan.Spec{plan.Hash(*s.Plan): got}
	n := 0
	for _, gap := range trace.Of(&after).Gaps {
		if gap.Kind == trace.Double {
			n++
		}
	}
	return n
}

// returnedSecond is R2 as the model would return it, with an edit.
func returnedSecond(s *session.Session, edit func(*requirement)) requirement {
	only := *s
	spec := specOf(s)
	spec.Requirements = spec.Requirements[1:]
	only.Specs = map[string]plan.Spec{plan.Hash(*s.Plan): spec}
	return returned(&only, edit)
}

func out(id, stays string) answer { return answer{TakeOut: []double{{ID: id, Stays: stays}}} }

// wantOutRefused wants both tries to be refused with these words, and the specification to stay.
func wantOutRefused(t *testing.T, s *session.Session, bad answer, words string) {
	t.Helper()
	got, model := run(t, s, 3, lost(3), bad, bad)
	if got.Revision.Stop != session.StopNoGain || got.Changed || len(got.TakenOut) > 0 || plan.HashSpec(got.Spec) != plan.HashSpec(specOf(s)) {
		t.Errorf("stopped by %q, changed %v, taken out %v", got.Revision.Stop, got.Changed, got.TakenOut)
	}
	if last := model.prompts[len(model.prompts)-1]; !strings.Contains(last, words) {
		t.Errorf("the second try is not told %q: %s", words, last[strings.LastIndex(last, "The reason"):])
	}
}

func TestTakeOutSameCriterionKeptInOne(t *testing.T) {
	inOne := doubled(of(night, wet))
	inTwo := doubled(of(night), of(wet))
	for name, c := range map[string]struct {
		s      *session.Session
		answer answer
	}{
		"out of of": {inOne, improved(returnedSecond(inOne, func(r *requirement) { r.Scenarios[0].Of = of(night) }))},
		"scenario":  {inTwo, out("R2.2", "R1.2")},
		"scenario of a returned requirement": {inTwo, answer{
			Requirements: []requirement{returnedSecond(inTwo, func(r *requirement) { r.Scenarios = r.Scenarios[:1] })}, TakeOut: []double{{"R2.2", "R1.2"}},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			if n := doublesIn(c.s, specOf(c.s)); n != 1 {
				t.Fatalf("%d doubles at the start, want 1", n)
			}
			before, _ := run(t, c.s, 0, lost(3))
			got, _ := run(t, c.s, 1, lost(3), c.answer, lost(3))
			if n := doublesIn(c.s, got.Spec); n != 0 {
				t.Errorf("%d doubles are left", n)
			}
			if a, b := before.Revision.Report.Score, got.Revision.Report.Score; b <= a {
				t.Errorf("%d points before and %d after", a, b)
			}
			if r, ok := requirementOf(got.Spec, "R2"); !ok || len(r.Scenarios) != 1 || !slices.Equal(r.Scenarios[0].Of, of(night)) {
				t.Errorf("R2 became %+v", r)
			}
			if len(got.TakenOut) != 0 {
				t.Errorf("noted %+v, but every requirement stays", got.TakenOut)
			}
		})
	}
}

func TestTakeOutRequirementNamesTheOneThatStays(t *testing.T) {
	s := doubled(of(wet))
	specOf(s).Requirements[1].Critical = true
	a := out("R2", "R1")
	a.TakeOut = append(a.TakeOut, double{"R2.1", "R1.2"}) // a model names the scenarios too
	got, _ := run(t, s, 1, lost(3), a, lost(0))
	if _, ok := requirementOf(got.Spec, "R2"); ok || len(got.Spec.Requirements) != 1 {
		t.Errorf("the specification has %+v", got.Spec.Requirements)
	}
	if !got.Spec.Requirements[0].Critical {
		t.Error("the one that stays is less important than the one that went away")
	}
	if len(got.TakenOut) != 1 || got.TakenOut[0].ID != "R2" || got.TakenOut[0].Stays != "R1" || !slices.Equal(got.TakenOut[0].Criteria, of(wet)) {
		t.Errorf("noted %+v", got.TakenOut)
	}
}

// What went away in an earlier round stays noted after a later one.
func TestTakeOutIsKeptWithTheBestRevision(t *testing.T) {
	s := doubled(of(wet))
	got, _ := run(t, s, 2, lost(5), out("R2", "R1"), lost(4), named(s, "Better"), lost(3))
	if len(got.TakenOut) != 1 || got.Spec.Requirements[0].Name != "Better" {
		t.Errorf("noted %+v", got.TakenOut)
	}
}

func TestTakeOutRefusesLostCriterion(t *testing.T) {
	s := doubled(of(night, wet))
	wantOutRefused(t, s, out("R2", "R1"), "without R2 no scenario names the criterion")
	wantOutRefused(t, doubled(of(wet), of(night)), out("R2.2", "R1.2"), "without R2.2 no scenario names the criterion")

	moved := out("R2", "R1")
	moved.Requirements = []requirement{returned(s, func(r *requirement) { r.Scenarios[1].Of = of(wet, night) })}
	if got, _ := run(t, s, 1, lost(3), moved, lost(0)); len(got.Spec.Requirements) != 1 {
		t.Errorf("the criterion moved to R1, but there are %d requirements", len(got.Spec.Requirements))
	}
}

func TestTakeOutRefusesLostStatement(t *testing.T) {
	s := doubled(of(wet))
	first := &specOf(s).Requirements[0]
	first.From = first.From[1:]
	wantOutRefused(t, s, out("R2", "R1"), "add it there if it says that too")

	s = doubled(of(wet))
	specOf(s).Requirements[0].Text = "The system SHALL send a mail about each dry plant within 5 minutes."
	specOf(s).Requirements[1].Text += " " + decision + "."
	wantOutRefused(t, s, out("R2", "R1"), "changes the confirmed statement")
}

func TestTakeOutRefusesEditedRequirement(t *testing.T) {
	for i, id := range []string{"R1", "R2"} { // the one that stays, and the one that goes
		s := doubled(of(wet))
		specOf(s).Requirements[i].Edited = true
		review := lost(3)
		for j := range review["findings"].([]session.ReviewFinding) {
			review["findings"].([]session.ReviewFinding)[j].Place = []string{"R2", "R1"}[i]
		}
		for _, bad := range []answer{out("R2", "R1"), out("R2.1", "R1.2")} {
			got, model := run(t, s, 3, review, bad, bad)
			if got.Changed || len(got.Spec.Requirements) != 2 || len(got.TakenOut) > 0 {
				t.Errorf("%s is corrected, and the specification became %+v", id, got.Spec.Requirements)
			}
			if !strings.Contains(model.prompts[2], "was corrected by a person") {
				t.Errorf("%s is corrected, and the second try is not told so", id)
			}
		}
	}
}

func TestTakeOutRefusesWrongEntries(t *testing.T) {
	two := answer{TakeOut: []double{{"R2", "R1"}, {"R1", "R2"}}}
	twice := answer{TakeOut: []double{{"R2", "R1"}, {"R2", "R1"}}}
	for name, c := range map[string]struct {
		answer answer
		words  string
	}{
		"unknown":          {out("R9", "R1"), "both have to be numbers"},
		"none that stays":  {out("R2", ""), "both have to be numbers"},
		"itself":           {out("R2", "R2"), "R2 cannot stay for R2"},
		"another kind":     {out("R2", "R1.2"), "R1.2 cannot stay for R2"},
		"each other":       {two, "it is taken out too"},
		"twice":            {twice, "take_out has R2 twice"},
		"only scenario":    {out("R2.1", "R1.2"), "the requirement has no scenario"},
		"without an entry": {improved(returnedSecond(doubled(of(wet)), func(r *requirement) { r.Scenarios = nil })), "lost the scenario R2.1"},
	} {
		t.Run(name, func(t *testing.T) { wantOutRefused(t, doubled(of(wet)), c.answer, c.words) })
	}
}

// A statement that was confirmed during the run has to stand in the requirement that stays.
func TestTakeOutAndConfirmedMeanwhile(t *testing.T) {
	s := doubled(of(wet))
	got, _ := run(t, s, 1, lost(3), out("R2", "R1"), lost(0))
	confirm := func(text string) error {
		return CheckConfirmed(s, got, []session.Statement{{ID: "S99", Kind: session.KindDecision, Text: text, Confirmed: true}})
	}
	if err := confirm("no mail is sent"); err != nil {
		t.Errorf("R1 says it too: %v", err)
	}
	if err := confirm("stay quiet when no plant needs water"); !errors.Is(err, ErrConfirmedMeanwhile) {
		t.Errorf("only R2 said it: %v", err)
	}
}
