package loop

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

// extra is a new requirement whose only scenario names these criteria.
func extra(name string, criteria []plan.Criterion) requirement {
	return requirement{
		Epic: "mails", Name: name, Kind: "functional", Text: "The system SHALL stay quiet about " + name + ".",
		Scenarios: []scenario{{Name: name, When: []string{"a plant is wet"}, Then: []string{"no mail is sent"}, Of: criteria, Test: "Go test"}},
	}
}

func sourceless(name string) scenario {
	return scenario{Name: name, When: []string{"a plant is new"}, Then: []string{"no mail is sent"}, Test: "Go test"}
}

func names(spec plan.Spec) []string {
	list := []string{}
	for _, r := range spec.Requirements {
		list = append(list, r.Name)
		for _, s := range r.Scenarios {
			list = append(list, s.Name)
		}
	}
	return list
}

func wantKept(t *testing.T, s *session.Session, got *Result) {
	t.Helper()
	if got.Changed || plan.Hash(got.Plan) != plan.Hash(*s.Plan) || plan.HashSpec(got.Spec) != plan.HashSpec(specOf(s)) {
		t.Errorf("something changed: %q", names(got.Spec))
	}
}

// wantNothingLost wants every criterion, statement and scenario of the old specification in the new one.
func wantNothingLost(t *testing.T, s *session.Session, got *Result) {
	t.Helper()
	old, after := specOf(s), carried(got.Spec)
	for one := range carried(old) {
		if !after[one] {
			t.Errorf("no scenario names %q any more", one.Text)
		}
	}
	for _, was := range old.Requirements {
		now, ok := requirementOf(got.Spec, was.ID)
		if !ok {
			t.Errorf("%s is gone", was.ID)
			continue
		}
		for _, n := range was.From {
			if !slices.Contains(now.From, n) {
				t.Errorf("%s lost the statement %d", was.ID, n)
			}
		}
		for _, x := range was.Scenarios {
			if !slices.ContainsFunc(now.Scenarios, func(y plan.Scenario) bool { return y.ID == x.ID }) {
				t.Errorf("the scenario %s is gone", x.ID)
			}
		}
		if lost := lostStatements(s.ConfirmedStatements(), textsOf(was), textsOf(now)); len(lost) > 0 {
			t.Errorf("%s lost %q", was.ID, lost[0].Text)
		}
	}
	for i, was := range s.Plan.Tickets {
		for _, text := range was.Acceptance {
			if !slices.Contains(got.Plan.Tickets[i].Acceptance, text) {
				t.Errorf("the ticket %s lost %q", was.Key, text)
			}
		}
	}
}

func TestKeepsGoodPartOfRefusedImprovement(t *testing.T) {
	s := good()
	bad := improved(extra("Good", of(wet)), returned(s, func(r *requirement) { r.Scenarios = append(r.Scenarios, sourceless("Bad")) }))
	got, model := run(t, s, 1, lost(3), bad, bad, lost(0))
	if !got.Changed || got.Problem != nil {
		t.Errorf("stopped by %q, changed %v: %v", got.Revision.Stop, got.Changed, got.Problem)
	}
	if list := names(got.Spec); !slices.Contains(list, "Good") || slices.Contains(list, "Bad") {
		t.Errorf("the specification has %q", list)
	}
	if got.Refused != "Ideamill could not use 1 of 2 changes, because it did not fit the rules for a specification." {
		t.Errorf("says %q", got.Refused)
	}
	if !strings.Contains(model.prompts[2], "the scenario has no source") {
		t.Error("the model was not asked again first")
	}
	wantNothingLost(t, s, got)
}

// A new requirement goes as a whole only if no scenario is left, and each other fault takes the whole entry out.
func TestLeavesOutOnlyWhatTheReasonsName(t *testing.T) {
	half := extra("Half", of(wet))
	half.Scenarios = append(half.Scenarios, sourceless("Bad"))
	wordy := extra("Wordy", of(wet))
	wordy.Text = "The system stays quiet." // only the check of the whole finds it
	s := good()
	for name, c := range map[string]struct {
		bad     answer
		in, out []string
		left    string
	}{
		"half of a new one":       {improved(half), []string{"Half"}, []string{"Bad"}, "1 of 2"},
		"all scenarios":           {improved(extra("Good", of(wet)), extra("Empty", nil)), []string{"Good"}, []string{"Empty"}, "1 of 2"},
		"unknown criterion":       {improved(extra("Wrong", of("Nobody wrote it")), extra("Good", of(wet))), []string{"Good"}, []string{"Wrong"}, "1 of 2"},
		"text without SHALL":      {improved(wordy, extra("Good", of(wet))), []string{"Good"}, []string{"Wordy"}, "1 of 2"},
		"text and scenario":       {improved(wordy, half, extra("Good", of(wet))), []string{"Good", "Half"}, []string{"Wordy", "Bad"}, "2 of 4"},
		"lost number in old":      {improved(returned(s, func(r *requirement) { r.Scenarios[0].Then = []string{"a mail is sent"} }), extra("Good", of(wet))), []string{"Good"}, nil, "1 of 2"},
		"name of an old one":      {improved(extra("Mail about a dry plant", of(wet)), extra("Good", of(wet))), []string{"Good"}, nil, "1 of 2"},
		"wrong take_out":          {answer{Requirements: []requirement{extra("Good", of(wet))}, TakeOut: []double{{"R9", "R1"}}}, []string{"Good"}, nil, "1 of 2"},
		"part of the design":      {answer{Requirements: []requirement{extra("Good", of(wet))}, Design: design{Parts: []plan.DesignPart{{Topic: "weather", Text: "Sun."}}}}, []string{"Good"}, nil, "1 of 2"},
		"decision without reason": {answer{Requirements: []requirement{extra("Good", of(wet))}, Design: design{Decisions: []plan.DesignDecision{{What: "A queue"}}}}, []string{"Good"}, nil, "1 of 2"},
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := run(t, s, 1, lost(3), c.bad, c.bad, lost(0))
			list := names(got.Spec)
			for _, one := range c.in {
				if !slices.Contains(list, one) {
					t.Errorf("%q is missing in %q: %v", one, list, got.Problem)
				}
			}
			for _, one := range c.out {
				if slices.Contains(list, one) {
					t.Errorf("%q is in %q", one, list)
				}
			}
			if !strings.Contains(got.Refused, " "+c.left+" changes") {
				t.Errorf("says %q, want %s", got.Refused, c.left)
			}
			wantNothingLost(t, s, got)
		})
	}
}

// A full ticket can get no criterion. The change of the ticket goes, and the good requirement stays.
func TestLeavesOutTicketOverLimit(t *testing.T) {
	s := sized(1, readiness.MaxAcceptance)
	bad := changed(s, func(k *ticket) { k.Acceptance = append(k.Acceptance, "When it rains, no mail is sent") })
	bad.Requirements = []requirement{extra("Good", of(wet))}
	got, _ := run(t, s, 1, lost(3), bad, bad, lost(0))
	if n := len(got.Plan.Tickets[0].Acceptance); n != readiness.MaxAcceptance || !slices.Contains(names(got.Spec), "Good") {
		t.Errorf("the ticket has %d criteria, and the specification %q: %v", n, names(got.Spec), got.Problem)
	}
	wantNothingLost(t, s, got)
}

func TestRefusedWholeKeepsSpecification(t *testing.T) {
	s := good()
	full := sized(1, readiness.MaxAcceptance)
	const rain = "When it rains, no mail is sent"
	rest := changed(full, func(k *ticket) { k.Acceptance = append(k.Acceptance, rain) })
	rest.Requirements = []requirement{extra("Rain", of(rain))} // without the ticket it names nothing
	for name, c := range map[string]struct {
		s   *session.Session
		bad any
	}{
		"nothing is left":      {s, improved(extra("Empty", nil))},
		"only what was there":  {s, improved(returned(s, func(r *requirement) { r.Scenarios = append(r.Scenarios, sourceless("Bad")) }))},
		"the rest is refused":  {full, rest},
		"an answer not to use": {s, "no object"},
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := run(t, c.s, 3, lost(3), c.bad, c.bad)
			wantStop(t, got, session.StopNoGain, 1, 88)
			wantKept(t, c.s, got)
			if got.Problem == nil || !strings.Contains(got.Refused, "could not use the last improvement") {
				t.Errorf("says %q, problem %v", got.Refused, got.Problem)
			}
		})
	}
	// Only the second answer counts, so nothing of a readable first one is taken.
	got, _ := run(t, s, 3, lost(3), improved(extra("Good", of(wet)), extra("Empty", nil)), "no object")
	wantKept(t, s, got)
}

// A question changes nothing in the specification, but it is a good part too.
func TestKeepsQuestionOfRefusedImprovement(t *testing.T) {
	s := good()
	ask := func(findings ...int) map[string]any {
		questions := []map[string]any{}
		for i, n := range findings {
			text := []string{"Who reads them?", "How often?", "In which language?"}[i]
			questions = append(questions, map[string]any{"finding": n, "title": "Open", "text": text, "recommended": "As today."})
		}
		return map[string]any{"requirements": []requirement{extra("Empty", nil)}, "questions": questions}
	}
	for name, c := range map[string]struct {
		bad  map[string]any
		stop string
		want int // questions
		left string
	}{
		"other findings are left": {ask(1), session.StopNoGain, 1, "1 of 1"},
		"only questions are left": {ask(1, 2, 3), session.StopQuestions, 3, "1 of 1"},
		"a bad question too":      {ask(1, 9), session.StopNoGain, 1, "2 of 2"},
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := run(t, s, 3, lost(3), c.bad, c.bad)
			wantKept(t, s, got)
			if got.Revision.Stop != c.stop || got.Problem != nil {
				t.Errorf("stopped by %q: %v", got.Revision.Stop, got.Problem)
			}
			if len(got.Questions) != c.want || got.Questions[0].Text != "Who reads them?" {
				t.Errorf("questions %+v", got.Questions)
			}
			if !strings.Contains(got.Refused, " "+c.left+" changes") {
				t.Errorf("says %q, want %s", got.Refused, c.left)
			}
		})
	}
}

func TestPartLeftOutLosesNothing(t *testing.T) {
	s := good()
	// R1.2 comes without its criterion and with other words, and the name of R1 is new.
	bad := improved(returned(s, func(r *requirement) {
		r.Name = "Better"
		r.Scenarios[1].Name, r.Scenarios[1].Of = "Other words", nil
	}))
	got, _ := run(t, s, 1, lost(3), bad, bad, lost(0))
	wantNothingLost(t, s, got)
	if list := names(got.Spec); !slices.Equal(list, []string{"Better", "Dry", "Wet"}) {
		t.Errorf("the specification has %q: %v", list, got.Problem)
	}

	// The scenario, the statement and the criterion that are missing in R1 stay with the old R1.
	for name, edit := range map[string]func(*requirement){
		"scenario":  func(r *requirement) { r.Scenarios = r.Scenarios[:1] },
		"statement": func(r *requirement) { r.From = nil },
		"words":     func(r *requirement) { r.Text = strings.Replace(r.Text, decision, "Mails go anywhere", 1) },
		"criterion": func(r *requirement) { r.Scenarios[1].Of = of(dry) },
	} {
		t.Run(name, func(t *testing.T) {
			bad := improved(returned(s, edit), extra("Good", of(dry)))
			got, _ := run(t, s, 1, lost(3), bad, bad, lost(0))
			wantNothingLost(t, s, got)
			if !slices.Contains(names(got.Spec), "Good") {
				t.Errorf("the good part was lost: %v", got.Problem)
			}
		})
	}
}

func TestFewerPointsIsNotRefused(t *testing.T) {
	s := good()
	got, _ := run(t, s, 3, lost(3), named(s, "Worse"), lost(4))
	wantStop(t, got, session.StopNoGain, 1, 88)
	wantKept(t, s, got)
	if got.Refused != "" {
		t.Errorf("says %q", got.Refused)
	}

	// The same after an earlier improvement of which a part was refused: that is not why the run ended.
	bad := named(s, "Good")
	bad.Requirements = append(bad.Requirements, extra("Empty", nil))
	got, _ = run(t, s, 3, lost(4), bad, bad, lost(3), named(s, "Worse"), lost(4))
	if got.Revision.Stop != session.StopNoGain || got.Revision.Rounds != 2 || got.Refused != "" {
		t.Errorf("stopped by %q after %d rounds, says %q", got.Revision.Stop, got.Revision.Rounds, got.Refused)
	}
	// If the run ended for another reason, it is told.
	got, _ = run(t, s, 3, lost(4), bad, bad, lost(3), named(s, "Best"), lost(0))
	if got.Revision.Stop != session.StopPassed || !strings.Contains(got.Refused, " 1 of 3 changes") {
		t.Errorf("stopped by %q, says %q", got.Revision.Stop, got.Refused)
	}
}

func TestRulesWantCriterionForEveryScenario(t *testing.T) {
	text := strings.Join(strings.Fields(rules), " ")
	for _, want := range []string{
		"Every scenario, also a new one of an old requirement, names at least one criterion",
		"copied character by character",
		"It may be a criterion that exists already",
		"If none fits and the ticket has room",
		"If none fits and the ticket is full, leave the finding",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("improve.md does not say %q", want)
		}
	}
}
