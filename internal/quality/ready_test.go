package quality

import (
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// replan changes the plan and keeps its specification and the code of its design.
func replan(s *session.Session, change func(*plan.Plan)) {
	old := plan.Hash(*s.Plan)
	change(s.Plan)
	hash := plan.Hash(*s.Plan)
	s.Specs = map[string]plan.Spec{hash: s.Specs[old]}
	s.DesignCode = map[string]session.DesignCode{hash: s.DesignCode[old]}
}

// assume adds an assumption on which R1 rests, and returns its number.
func assume(s *session.Session, critical bool) string {
	s.Brief.Assumptions = []string{"The list has a date"}
	s.NumberStatements(session.NoMessage, nil)
	id := s.Assumptions()[0].ID
	setSpec(s, func(spec *plan.Spec) {
		spec.Requirements[0].Critical = critical
		spec.Requirements[0].From = append(spec.Requirements[0].From, int(id[1]-'0'))
	})
	return id
}

func failed(checks []Mandatory) []string {
	names := []string{}
	for _, check := range checks {
		if !check.OK {
			names = append(names, check.Name)
		}
	}
	return names
}

func TestReadyNamesEachFailedCheck(t *testing.T) {
	scenario := func(change func(*plan.Scenario)) func(*session.Session) {
		return func(s *session.Session) {
			setSpec(s, func(spec *plan.Spec) { change(&spec.Requirements[0].Scenarios[0]) })
		}
	}
	check := func(state string) func(*session.Session) {
		return func(s *session.Session) {
			id := assume(s, false)
			s.Checks = map[string]session.Check{id: {State: state, Critical: true, Evidence: []session.Proof{}}}
		}
	}
	for name, one := range map[string]struct {
		edit  func(*session.Session)
		want  string
		words string
	}{
		"no specification": {func(s *session.Session) { s.Specs = nil }, MustSpecification, "Write the specification"},
		"score": {func(s *session.Session) {
			for _, text := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"} {
				s.Brief.Assumptions = append(s.Brief.Assumptions, "People like "+text)
			}
			s.NumberStatements(session.NoMessage, nil)
		}, MustScore, "89 of 100"},
		"statement": {func(s *session.Session) {
			s.Brief.Constraints = append(s.Brief.Constraints, "No cloud")
			s.NumberStatements(session.NoMessage, nil)
		}, MustRequirements, "No cloud"},
		"test":    {scenario(func(one *plan.Scenario) { one.Test = " " }), MustScenarios, "a test"},
		"plain":   {scenario(func(one *plan.Scenario) { one.Plain = true }), MustScenarios, "plain"},
		"success": {func(s *session.Session) { delete(s.Proposal, session.PartSuccess) }, MustSuccess, "success"},
		"no success": {func(s *session.Session) {
			s.Proposal[session.PartSuccess] = []session.ProposalEntry{{Text: session.NoneText}}
		}, MustSuccess, "success"},
		"question": {func(s *session.Session) {
			s.Questions = []session.Question{{ID: "q", Title: "When", Text: "How often?"}}
		}, MustOpen, "How often?"},
		"open point": {func(s *session.Session) { s.Brief.Risks = []string{session.OpenPointMark + "Who pays?"} }, MustOpen, "Who pays?"},
		"open in a ticket": {func(s *session.Session) {
			replan(s, func(p *plan.Plan) { p.Tickets[0].Open = []string{"Which server?"} })
		}, MustOpen, "Which server?"},
		"refuted":      {check(session.CheckRefuted), MustAssumptions, "refutes"},
		"unknown":      {check(session.CheckUnknown), MustAssumptions, "nobody knows"},
		"not compared": {func(s *session.Session) { assume(s, true) }, MustAssumptions, "nobody knows"},
		"trace": {func(s *session.Session) {
			setSpec(s, func(spec *plan.Spec) { spec.Requirements[0].From = append(spec.Requirements[0].From, 99) })
		}, MustTrace, "S99"},
		"plan": {func(s *session.Session) { replan(s, func(p *plan.Plan) { p.Epics[0].Milestone = "m9" }) }, MustPlan, "m9"},
		"files": {func(s *session.Session) {
			code := s.Code[s.Repo]
			code.Specs = []session.Capability{{Name: "mails", Unread: "it is too large"}}
			s.Code[s.Repo] = code
		}, MustFiles, "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			s, r := good(), rubric(t)
			one.edit(s)
			if name == "files" || name == "refuted" { // a blocker takes a whole category, and this is about the check alone
				r.Threshold = 0
			}
			checks := MandatoryChecks(s, &r)
			if got := failed(checks); !slices.Equal(got, []string{one.want}) {
				t.Fatalf("failed %q, want only %q: %+v", got, one.want, Ready(s, &r))
			}
			reasons := Ready(s, &r)
			if len(reasons) != 1 || !strings.Contains(reasons[0].Text, one.words) || reasons[0].Place == "" {
				t.Errorf("reasons %+v, want one with %q", reasons, one.words)
			}
		})
	}
}

func TestReadyPasses(t *testing.T) {
	r := rubric(t)
	for name, edit := range map[string]func(*session.Session){
		"good":                         func(*session.Session) {},
		"an assumption without weight": func(s *session.Session) { assume(s, false) },
	} {
		s := good()
		edit(s)
		if reasons := Ready(s, &r); len(reasons) != 0 {
			t.Errorf("%s: %+v", name, reasons)
		}
	}
}

func TestReadyNeedsPlanAndRubric(t *testing.T) {
	r := rubric(t)
	if reasons := Ready(&session.Session{}, &r); len(reasons) != 1 {
		t.Errorf("without a plan: %+v", reasons)
	}
	if reasons := Ready(good(), nil); len(reasons) != 1 || !strings.Contains(reasons[0].Text, "--rubric") {
		t.Errorf("without a rubric: %+v", reasons)
	}
	s := good()
	s.Specs = nil
	s.Questions = []session.Question{{Text: "How often?"}}
	if reasons := Ready(s, &r); len(reasons) != 2 {
		t.Errorf("without a specification, and with a question: %+v", reasons)
	}
}

// A point of the brief that a ticket repeats is one reason.
func TestReadyNamesAnOpenPointOnce(t *testing.T) {
	s, r := good(), rubric(t)
	s.Brief.Risks = []string{session.OpenPointMark + "Who pays?"}
	replan(s, func(p *plan.Plan) { p.Tickets[0].Open = []string{"Who pays?"} })
	if reasons := Ready(s, &r); len(reasons) != 1 || reasons[0].Place != "send-mail" {
		t.Errorf("reasons %+v", reasons)
	}
}

// A scenario that stays as it stands in the repo needs no criterion, and its steps count without being repeated.
func TestReadyKeepsScenariosOfTheRepo(t *testing.T) {
	s, r := good(), rubric(t)
	code := s.Code[s.Repo]
	code.Specs = []session.Capability{{Name: "plants", Purpose: "Plants", Requirements: []session.ExistingRequirement{{
		Name: "Mail about a dry plant", Text: "The system SHALL send a mail.",
		Scenarios: []session.ExistingScenario{{Name: "Two plants", When: []string{"two plants are dry"}, Then: []string{"one mail is sent"}}},
	}}}}
	s.Code[s.Repo] = code
	setSpec(s, func(spec *plan.Spec) {
		one := &spec.Requirements[0]
		one.Change, one.Spec = plan.Modified, "plants"
		one.Scenarios = append(one.Scenarios, plan.Scenario{
			ID: "R1.3", Name: "Two plants", When: []string{"two plants are dry"}, Then: []string{"one mail is sent"}, Test: "Go test",
		})
	})
	if reasons := Ready(s, &r); len(reasons) != 0 {
		t.Errorf("reasons %+v", reasons)
	}
	setSpec(s, func(spec *plan.Spec) {
		one := &spec.Requirements[0].Scenarios[2]
		one.When, one.Then = nil, nil
	})
	if got := failed(MandatoryChecks(s, &r)); slices.Contains(got, MustScenarios) {
		t.Errorf("the steps of the repo do not count: %+v", Ready(s, &r))
	}
}

// Only what stays as it stands in the repo needs no criterion: a new scenario and a changed one need it.
func TestReadyWantsSourceOfNewScenarios(t *testing.T) {
	stays := plan.Scenario{ID: "R1.3", Name: "Two plants", When: []string{"two  plants are dry"}, Then: []string{"one mail is sent", " "}, Test: "Go test"}
	edited := func(change func(*plan.Scenario)) plan.Scenario {
		one := stays
		change(&one)
		return one
	}
	again := edited(func(one *plan.Scenario) { one.ID = "R1.4" })
	for name, one := range map[string]struct {
		change string
		more   []plan.Scenario
		want   []string // places of the reasons of the trace
	}{
		"stays":               {plan.Modified, []plan.Scenario{stays}, nil},
		"stays, renamed":      {plan.Renamed, []plan.Scenario{stays}, nil},
		"new":                 {plan.Modified, []plan.Scenario{edited(func(one *plan.Scenario) { one.Name = "Three plants" })}, []string{"R1.3"}},
		"new, renamed":        {plan.Renamed, []plan.Scenario{edited(func(one *plan.Scenario) { one.Name = "Three plants" })}, []string{"R1.3"}},
		"other result":        {plan.Modified, []plan.Scenario{edited(func(one *plan.Scenario) { one.Then = []string{"no mail is sent"} })}, []string{"R1.3"}},
		"more conditions":     {plan.Modified, []plan.Scenario{edited(func(one *plan.Scenario) { one.Given = []string{"it is night"} })}, []string{"R1.3"}},
		"the same name twice": {plan.Modified, []plan.Scenario{stays, again}, []string{"R1.4"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, r := good(), rubric(t)
			code := s.Code[s.Repo]
			code.Specs = []session.Capability{{Name: "plants", Purpose: "Plants", Requirements: []session.ExistingRequirement{{
				Name: "Mail about a dry plant", Text: "The system SHALL send a mail.",
				Scenarios: []session.ExistingScenario{{Name: "Two plants", When: []string{"two plants are dry"}, Then: []string{"one mail is sent"}}},
			}}}}
			s.Code[s.Repo] = code
			setSpec(s, func(spec *plan.Spec) {
				changed := &spec.Requirements[0]
				changed.Change, changed.Spec = one.change, "plants"
				if one.change == plan.Renamed {
					changed.Was, changed.Name = changed.Name, "Mail about dry plants"
				}
				changed.Scenarios = append(changed.Scenarios, one.more...)
			})
			var places []string
			for _, check := range MandatoryChecks(s, &r) {
				if check.Name == MustTrace {
					for _, reason := range check.Reasons {
						places = append(places, reason.Place)
					}
				}
			}
			if !slices.Equal(places, one.want) {
				t.Errorf("places %q, want %q: %+v", places, one.want, Ready(s, &r))
			}
		})
	}
}

// A removal needs no text, but a scenario that leads to the ticket that does it, as plan.CheckSpec wants.
func TestReadyJudgesRemovals(t *testing.T) {
	s, r := good(), rubric(t)
	code := s.Code[s.Repo]
	code.Specs = []session.Capability{{Name: "plants", Purpose: "Plants", Requirements: []session.ExistingRequirement{{
		Name: "Mail about a dry plant", Text: "The system SHALL send a mail.", Scenarios: []session.ExistingScenario{},
	}}}}
	s.Code[s.Repo] = code
	setSpec(s, func(spec *plan.Spec) {
		one := &spec.Requirements[0]
		one.Change, one.Spec, one.Text, one.Reason, one.Migration = plan.Removed, "plants", "", "Nobody reads it", "Look at the page"
	})
	if reasons := Ready(s, &r); len(reasons) != 0 {
		t.Errorf("a complete removal: %+v", reasons)
	}
	setSpec(s, func(spec *plan.Spec) { spec.Requirements[0].Scenarios = nil })
	if reasons := Ready(s, &r); !slices.ContainsFunc(reasons, func(one Reason) bool {
		return one.Place == "R1" && strings.Contains(one.Text, "the ticket that removes it")
	}) {
		t.Errorf("a removal without a scenario: %+v", reasons)
	}
}

// The review counts in the gate as it does in the score of the page, but only while it is about the present plan.
func TestReadyCountsThePresentReview(t *testing.T) {
	finding := func(severity string) session.ReviewFinding {
		return session.ReviewFinding{Category: Design, Severity: severity, Place: "Design", Quote: "a", Wrong: "It is vague", Write: "Say more"}
	}
	major := finding(Major)
	for name, one := range map[string]struct {
		findings []session.ReviewFinding
		lapsed   bool
		want     []string
	}{
		"no finding":      {[]session.ReviewFinding{}, false, []string{}},
		"one major":       {[]session.ReviewFinding{major}, false, []string{}},
		"blocker":         {[]session.ReviewFinding{finding(Blocker)}, false, []string{MustScore}},
		"many major":      {[]session.ReviewFinding{major, major, major}, false, []string{MustScore}},
		"of another plan": {[]session.ReviewFinding{finding(Blocker)}, true, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			s, r := good(), rubric(t)
			hash := plan.Hash(*s.Plan)
			review := session.Review{Plan: hash, Findings: one.findings}
			if one.lapsed {
				review.Plan = "another"
			}
			s.Reviews = map[string]session.Review{plan.HashSpec(s.Specs[hash]): review}
			if got := failed(MandatoryChecks(s, &r)); !slices.Equal(got, one.want) {
				t.Errorf("failed %q, want %q: %+v", got, one.want, Ready(s, &r))
			}
		})
	}
}
