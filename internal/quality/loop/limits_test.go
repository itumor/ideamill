package loop

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

// sized returns a good session whose ticket has so many things to build and criteria.
func sized(build, criteria int) *session.Session {
	s := good()
	old := plan.Hash(*s.Plan)
	spec, code := s.Specs[old], s.DesignCode[old]
	t := &s.Plan.Tickets[0]
	t.Build = things(build)
	first := &spec.Requirements[0].Scenarios[0]
	for i := len(t.Acceptance); i < criteria; i++ {
		text := fmt.Sprintf("When plant %s is dry, a mail is sent", strings.Repeat("x", i))
		t.Acceptance = append(t.Acceptance, text)
		first.Of = append(first.Of, plan.Criterion{Ticket: t.Key, Text: text})
	}
	hash := plan.Hash(*s.Plan)
	code.Plan = hash
	s.Specs, s.DesignCode = map[string]plan.Spec{hash: spec}, map[string]session.DesignCode{hash: code}
	return s
}

func things(n int) []string {
	list := []string{}
	for i := range n {
		list = append(list, "A timer "+strings.Repeat("x", i+1))
	}
	return list
}

// changed is an improvement of the only ticket.
func changed(s *session.Session, edit func(*ticket)) answer {
	old := s.Plan.Tickets[0]
	t := ticket{old.Key, old.Title, old.Goal, slices.Clone(old.Build), slices.Clone(old.Acceptance), old.Tests, old.NotIn, false}
	edit(&t)
	return answer{Tickets: []ticket{t}}
}

func TestLoopRefusesTicketOverLimit(t *testing.T) {
	s := sized(readiness.MaxBuild, 2)
	wantRefused(t, s, changed(s, func(k *ticket) { k.Build = things(readiness.MaxBuild + 1) }), fmt.Sprintf("too large with 8 things to build: at most %d are allowed", readiness.MaxBuild))

	// The second try counts, and as many as the limit are allowed.
	s = sized(readiness.MaxBuild-1, 2)
	got, _ := run(t, s, 3, lost(3), changed(s, func(k *ticket) { k.Build = things(readiness.MaxBuild + 1) }),
		changed(s, func(k *ticket) { k.Build = things(readiness.MaxBuild) }), lost(0))
	if n := len(got.Plan.Tickets[0].Build); n != readiness.MaxBuild || !got.Changed {
		t.Errorf("the ticket has %d things to build", n)
	}

	s = sized(1, readiness.MaxAcceptance)
	const more = "When there is no plant, no mail is sent"
	change := changed(s, func(k *ticket) { k.Acceptance = append(k.Acceptance, more) })
	change.Requirements = []requirement{returned(s, func(r *requirement) {
		r.Scenarios[1].Of = append(r.Scenarios[1].Of, plan.Criterion{Ticket: "send-mail", Text: more})
	})}
	wantRefused(t, s, change, fmt.Sprintf("too large with 11 acceptance criteria: at most %d are allowed", readiness.MaxAcceptance))
}

// A ticket that was too large before may stay as it is, but not grow.
func TestLoopKeepsTicketThatWasOverLimit(t *testing.T) {
	const goal = "A person gets a mail in time when a plant is dry"
	s := sized(9, 12)
	got, _ := run(t, s, 1, lost(3), changed(s, func(k *ticket) { k.Goal, k.Build = goal, k.Build[:8] }), lost(0))
	if one := got.Plan.Tickets[0]; one.Goal != goal || len(one.Acceptance) != 12 || len(one.Build) != 8 {
		t.Errorf("the change was not taken: %v, %+v", got.Problem, one)
	}
	bad := changed(s, func(k *ticket) { k.Build = things(10) })
	got, model := run(t, s, 1, lost(3), bad, bad)
	if got.Changed || !strings.Contains(model.prompts[2], "and it had 9") {
		t.Errorf("the ticket grew from 9 to %d things to build", len(got.Plan.Tickets[0].Build))
	}
}

func TestRulesNameLimits(t *testing.T) {
	found := regexp.MustCompile("at most ([0-9]+) entries in `build` and at most ([0-9]+) in `acceptance`").FindStringSubmatch(rules)
	if found == nil {
		t.Fatal("improve.md does not name the limits")
	}
	if found[1] != strconv.Itoa(readiness.MaxBuild) || found[2] != strconv.Itoa(readiness.MaxAcceptance) {
		t.Errorf("improve.md says %s and %s, readiness %d and %d", found[1], found[2], readiness.MaxBuild, readiness.MaxAcceptance)
	}
}
