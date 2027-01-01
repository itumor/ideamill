package quality

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	choiceAnswer = "The list is sorted by name."
	choiceText   = choiceAnswer + " Why: People look for a name."
	assumedText  = "The list has a date"
)

// choose returns a good session with a small choice and then with these assumptions of the interview. The requirement R1 is
// critical and rests on all of them. It also returns the number of the choice.
func choose(assumed ...string) (*session.Session, string) {
	s := good()
	s.Brief.Assumptions = append([]string{choiceText}, assumed...)
	s.Settled = map[string]session.Settled{"q": {Question: "How is it sorted?", Answer: choiceAnswer, By: session.ByIdeamill, Reason: "People look for a name."}}
	s.SmallChoices = map[string]string{"q": choiceText}
	s.NumberStatements(session.NoMessage, nil)
	restOnAssumptions(s)
	return s, s.Assumptions()[0].ID
}

func restOnAssumptions(s *session.Session) {
	setSpec(s, func(spec *plan.Spec) {
		one := &spec.Requirements[0]
		one.Critical = true
		one.From = slices.Clone(one.From)
		for _, st := range s.Assumptions() {
			if n, err := strconv.Atoi(st.ID[1:]); err == nil && !slices.Contains(one.From, n) {
				one.From = append(one.From, n)
			}
		}
	})
}

// named returns the places that the check of the assumptions names.
func named(t *testing.T, s *session.Session) []string {
	t.Helper()
	r := rubric(t)
	places := []string{}
	for _, check := range MandatoryChecks(s, &r) {
		if check.Name == MustAssumptions {
			for _, reason := range check.Reasons {
				places = append(places, reason.Place)
			}
		}
	}
	return places
}

func TestSmallChoiceIsNotNamedByTheGate(t *testing.T) {
	s, _ := choose()
	if got := named(t, s); len(got) != 0 {
		t.Errorf("named %q", got)
	}
	r := rubric(t)
	if reasons := Ready(s, &r); len(reasons) != 0 {
		t.Errorf("not ready: %+v", reasons)
	}
}

func TestSmallChoiceThatTheCodeRefutesIsNamed(t *testing.T) {
	s, id := choose()
	s.Checks = map[string]session.Check{id: {State: session.CheckRefuted, Evidence: []session.Proof{{File: "list.go", Line: 7, Quote: "byDate"}}}}
	if got := named(t, s); !slices.Equal(got, []string{id}) {
		t.Errorf("named %q, want %s", got, id)
	}
	if !slices.ContainsFunc(check(t, s).Findings, func(f Finding) bool { return f.Place == id && strings.Contains(f.Wrong, "refutes") }) {
		t.Error("it costs no points")
	}
}

func TestAssumptionOfTheInterviewIsNamedBesideAChoice(t *testing.T) {
	s, choice := choose(assumedText)
	want := s.Assumptions()[1].ID
	if got := named(t, s); choice == want || !slices.Equal(got, []string{want}) {
		t.Errorf("named %q, want %s", got, want)
	}
}

func TestSmallChoicesCostNoPoints(t *testing.T) {
	s, _ := choose()
	if report := check(t, s); report.Score != 100 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
	s, _ = choose(assumedText)
	if report := check(t, s); report.Score != 99 {
		t.Errorf("with an assumption of the interview: score %d with %+v", report.Score, report.Findings)
	}
}

func TestSmallChoiceHoldsOnlyForItsOwnWords(t *testing.T) {
	for name, edit := range map[string]func(s *session.Session, id string){
		"other words": func(s *session.Session, _ string) {
			s.Brief.Assumptions = []string{"The list is sorted by date. Why: People look for a name."}
			s.NumberStatements(session.NoMessage, nil)
			restOnAssumptions(s)
		},
		"another reason": func(s *session.Session, _ string) {
			s.Brief.Assumptions = []string{choiceAnswer + " Why: It is usual."}
			s.NumberStatements(session.NoMessage, nil)
			restOnAssumptions(s)
		},
		"about the code": func(s *session.Session, id string) {
			s.Checks = map[string]session.Check{id: {State: session.CheckUnknown, Evidence: []session.Proof{}}}
		},
		// Package settle notes no answer about money, law, personal data or access.
		"not noted as small": func(s *session.Session, _ string) { s.SmallChoices = map[string]string{} },
		"answered by the person": func(s *session.Session, _ string) {
			s.Settled["q"] = session.Settled{Answer: choiceAnswer, By: session.ByPerson}
		},
	} {
		s, id := choose()
		edit(s, id)
		want := s.Assumptions()[0].ID
		if got := named(t, s); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: named %q, want %s", name, got, want)
		}
		if report := check(t, s); report.Score >= 100 {
			t.Errorf("%s: it costs no points", name)
		}
	}
}
