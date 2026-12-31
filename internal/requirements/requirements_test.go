package requirements

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	named  = "Each plant has a name."
	placed = "Each plant has a place."
	dry    = "When a plant is dry and nobody is at home, the page shows a drop and a message goes out."
)

// model gives its answers in order and keeps the prompts. Without an answer left it fails.
type model struct {
	answers []string
	prompts []string
}

func (m *model) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	m.prompts = append(m.prompts, r.Prompt)
	if len(m.answers) == 0 {
		return nil, errors.New("the model is away")
	}
	next := m.answers[0]
	m.answers = m.answers[1:]
	return json.RawMessage(next), nil
}

// asked returns the data of a prompt.
func (m *model) asked(t *testing.T, i int) question {
	t.Helper()
	if i >= len(m.prompts) {
		t.Fatalf("the model was asked %d times, want more than %d", len(m.prompts), i)
	}
	var q question
	if err := json.NewDecoder(strings.NewReader(m.prompts[i])).Decode(&q); err != nil {
		t.Fatal(err)
	}
	return q
}

// reason returns why the answer before this prompt was refused.
func (m *model) reason(t *testing.T, i int) string {
	t.Helper()
	if i >= len(m.prompts) {
		t.Fatalf("the model was asked %d times, want more than %d", len(m.prompts), i)
	}
	_, reason, ok := strings.Cut(m.prompts[i], "\nThe reason: ")
	if !ok {
		t.Fatalf("prompt %d has no reason", i)
	}
	return reason
}

func reply(t *testing.T, list ...plan.Requirement) string {
	t.Helper()
	b, err := json.Marshal(answer{list})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// requirement has one scenario with one condition and one result.
func requirement(name string, criteria ...string) plan.Requirement {
	of := []plan.Criterion{}
	for _, text := range criteria {
		of = append(of, plan.Criterion{Ticket: "remind", Text: text})
	}
	return plan.Requirement{
		Name: name, Kind: "functional", Text: "The page SHALL show it: " + name + ".",
		Scenarios: []plan.Scenario{{Name: name, When: []string{"somebody opens the page"}, Then: []string{"it is there"}, Of: of, Test: "Open the page."}},
	}
}

// sessionWith has one epic with one ticket.
func sessionWith(criteria ...string) *session.Session {
	return &session.Session{
		Repo: "octo/shop",
		Plan: &plan.Plan{
			Epics:   []plan.Epic{{Key: "water", Title: "Water the plants"}},
			Tickets: []plan.Ticket{{Key: "remind", Epic: "water", Title: "Remind a person", Acceptance: criteria}},
		},
		Statements: map[string]session.Statement{
			"S1": {ID: "S1", Kind: session.KindOutcome, Text: "No plant dies", Confirmed: true},
			"S2": {ID: "S2", Kind: session.KindDecision, Text: "Only the owner sees the list", Confirmed: true},
			"S3": {ID: "S3", Kind: session.KindInScope, Text: "A list of plants", Confirmed: true},
			"S4": {ID: "S4", Kind: session.KindDecision, Text: "Everybody sees the list", Confirmed: true, Gone: true},
		},
	}
}

func store(sess *session.Session, spec plan.Spec) {
	sess.Specs = map[string]plan.Spec{plan.Hash(*sess.Plan): spec}
	sess.LastScenarios = plan.LastScenarios(sess.LastScenarios, spec)
}

func write(t *testing.T, m *model, sess *session.Session) plan.Spec {
	t.Helper()
	spec, err := Write(t.Context(), m, sess)
	if err != nil {
		t.Fatal(err)
	}
	if problems := plan.CheckSpec(*sess.Plan, spec); len(problems) > 0 {
		t.Errorf("the specification has problems: %v", problems)
	}
	return spec
}

// scenarioOf returns the only scenario that carries the criterion, and its requirement.
func scenarioOf(t *testing.T, spec plan.Spec, criterion string) (plan.Requirement, plan.Scenario) {
	t.Helper()
	var r plan.Requirement
	var found []plan.Scenario
	for _, one := range spec.Requirements {
		for _, s := range one.Scenarios {
			if slices.Contains(s.Of, plan.Criterion{Ticket: "remind", Text: criterion}) {
				r, found = one, append(found, s)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d scenarios carry %q, want 1", len(found), criterion)
	}
	return r, found[0]
}

func TestCriterionLeftOutTwiceBecomesPlain(t *testing.T) {
	sess := sessionWith(named, placed)
	m := &model{answers: []string{reply(t, requirement("Names", named)), reply(t, requirement("Names again", named))}}
	spec := write(t, m, sess)
	if len(m.prompts) != 2 || !strings.Contains(m.reason(t, 1), placed) {
		t.Errorf("the model was asked %d times, or was not told what is missing", len(m.prompts))
	}
	if _, s := scenarioOf(t, spec, placed); !s.Plain {
		t.Errorf("the scenario is not plain: %+v", s)
	}
	if r, s := scenarioOf(t, spec, named); s.Plain || r.Name != "Names again" {
		t.Errorf("the good part of the last answer is lost: %+v", r)
	}
}

func TestTwoConditionsAndTwoResultsPass(t *testing.T) {
	r := requirement("Dry plants", dry)
	r.Scenarios[0].When = []string{"a plant is dry", "nobody is at home"}
	r.Scenarios[0].Then = []string{"the page shows a drop", "a message goes out"}
	m := &model{answers: []string{reply(t, r)}}
	spec := write(t, m, sessionWith(dry))
	_, s := scenarioOf(t, spec, dry)
	if len(m.prompts) != 1 || s.Plain || len(s.When)+len(s.Then) != 4 {
		t.Errorf("asked %d times, scenario %+v", len(m.prompts), s)
	}
}

func TestUnknownCriterionIsRefusedWithItsText(t *testing.T) {
	const invented = "Each plant can sing."
	wrong := reply(t, requirement("Names", named), requirement("Songs", invented))
	m := &model{answers: []string{wrong, wrong}}
	spec := write(t, m, sessionWith(named))
	if reason := m.reason(t, 1); !strings.Contains(reason, invented) || !strings.Contains(reason, `"Songs"`) {
		t.Errorf("the reason is %q", reason)
	}
	if len(spec.Requirements) != 1 || spec.Requirements[0].Name != "Names" {
		t.Errorf("something invented is stored: %+v", spec)
	}
}

func TestRefusedAnswers(t *testing.T) {
	tests := []struct {
		name string
		edit func(r *plan.Requirement)
		want string
	}{
		{"statement that does not exist", func(r *plan.Requirement) { r.From = []int{9} }, "statement 9"},
		{"statement that is gone", func(r *plan.Requirement) { r.From = []int{4} }, "statement 4"},
		{"unknown kind", func(r *plan.Requirement) { r.Kind = "magic" }, `"magic"`},
		{"no name", func(r *plan.Requirement) { r.Name = " " }, "no name"},
		{"no duty", func(r *plan.Requirement) { r.Text = "It is nice." }, "SHALL"},
		{"blank step", func(r *plan.Requirement) { r.Scenarios[0].Then = []string{" "} }, "no then"},
		{"no source", func(r *plan.Requirement) { r.Scenarios[0].Of = nil }, "no source"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bad := requirement("Names", named)
			tt.edit(&bad)
			m := &model{answers: []string{reply(t, bad), reply(t, requirement("Names", named))}}
			spec := write(t, m, sessionWith(named))
			if reason := m.reason(t, 1); !strings.Contains(reason, tt.want) {
				t.Errorf("the reason is %q, want %q in it", reason, tt.want)
			}
			if _, s := scenarioOf(t, spec, named); s.Plain {
				t.Error("the corrected answer was not used")
			}
		})
	}
}

func TestSecondRunAsksOnlyForOpenCriteria(t *testing.T) {
	sess := sessionWith(named, placed, dry)
	first := write(t, &model{answers: []string{
		reply(t, requirement("Names", named), requirement("Dry plants", dry)),
		reply(t, requirement("Names", named), requirement("Dry plants", dry)),
	}}, sess)
	kept, _ := scenarioOf(t, first, named)
	plain, _ := scenarioOf(t, first, placed)
	store(sess, first)

	m := &model{answers: []string{reply(t, requirement("Places", placed))}}
	second := write(t, m, sess)
	if got := m.asked(t, 0).Criteria; !slices.Equal(got, []plan.Criterion{{Ticket: "remind", Text: placed}}) {
		t.Errorf("the model was asked for %v", got)
	}
	now, _ := scenarioOf(t, second, named)
	if a, b := reply(t, kept), reply(t, now); a != b {
		t.Errorf("a requirement changed from %s to %s", a, b)
	}
	worded, s := scenarioOf(t, second, placed)
	if s.Plain || worded.ID == plain.ID || worded.ID == kept.ID {
		t.Errorf("the plain requirement %s became %+v", plain.ID, worded)
	}

	// Everything is worded, so no model is needed.
	store(sess, second)
	third, err := Write(t.Context(), nil, sess)
	if err != nil || plan.HashSpec(third) != plan.HashSpec(second) {
		t.Errorf("a third run changed something: %v", err)
	}
}

// A new requirement can take the name of the plain one that it replaces, but not when that one stays.
func TestNameOfPlainRequirement(t *testing.T) {
	sess := sessionWith(named, placed)
	first := plan.Complete(*sess.Plan, plan.Spec{})
	store(sess, first)
	plainName := first.Requirements[0].Name

	if r, s := scenarioOf(t, write(t, &model{answers: []string{reply(t, requirement(plainName, named, placed))}}, sess), named); s.Plain || r.Name != plainName {
		t.Errorf("got %+v", r)
	}
	taken := reply(t, requirement(plainName, placed))
	spec := write(t, &model{answers: []string{taken, taken}}, sess)
	if plan.HashSpec(spec) != plan.HashSpec(first) {
		t.Errorf("two requirements would have one name, so the plain ones stay: %+v", spec)
	}
}

func TestFailedModel(t *testing.T) {
	sess := sessionWith(named, placed)
	sess.Plan.Epics = append(sess.Plan.Epics, plan.Epic{Key: "sun"})
	sess.Plan.Tickets = append(sess.Plan.Tickets, plan.Ticket{Key: "lamp", Epic: "sun", Title: "Lamp", Acceptance: []string{"Each lamp has a switch."}})
	for _, m := range []*model{
		{},                                  // no call works
		{answers: []string{`[]`, `"no"`}},   // no usable form
		{answers: []string{`{"x": 1}`, ``}}, // refused, then broken
	} {
		spec, err := Write(t.Context(), m, sess)
		if err == nil {
			t.Error("the failure is hidden")
		}
		if problems := plan.CheckSpec(*sess.Plan, spec); len(problems) > 0 || len(spec.Requirements) != 3 {
			t.Errorf("%d requirements with the problems %v", len(spec.Requirements), problems)
		}
	}
	if _, err := Write(t.Context(), nil, sess); !errors.Is(err, ErrNoModel) {
		t.Errorf("without a model: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m := &model{}
	if spec, err := Write(ctx, m, sess); err == nil || len(m.prompts) != 1 || len(spec.Requirements) != 3 {
		t.Errorf("after the end of the time: %v, asked %d times", err, len(m.prompts))
	}
}

// One call for each epic, and none may word what belongs to another one.
func TestEachEpicIsAskedAlone(t *testing.T) {
	const lamp = "Each lamp has a switch."
	sess := sessionWith(named)
	sess.Plan.Epics = append(sess.Plan.Epics, plan.Epic{Key: "sun"}, plan.Epic{Key: "empty"})
	sess.Plan.Tickets = append(sess.Plan.Tickets, plan.Ticket{Key: "lamp", Epic: "sun", Title: "Lamp", Acceptance: []string{lamp, " "}})
	foreign := requirement("Lamps", lamp)
	foreign.Scenarios[0].Of[0].Ticket = "lamp"
	good := requirement("Names", named)
	m := &model{answers: []string{reply(t, good, foreign), reply(t, good), reply(t, foreign)}}
	spec := write(t, m, sess)
	if len(m.prompts) != 3 || !strings.Contains(m.reason(t, 1), lamp) {
		t.Fatalf("the model was asked %d times", len(m.prompts))
	}
	q := m.asked(t, 2)
	if q.Epic.Key != "sun" || len(q.Tickets) != 1 || q.Tickets[0].Key != "lamp" || len(q.Criteria) != 1 {
		t.Errorf("the second epic got %+v", q)
	}
	if len(q.Requirements) != 1 || q.Requirements[0].Name != "Names" {
		t.Errorf("the second epic sees the requirements %+v", q.Requirements)
	}
	if len(spec.Requirements) != 2 || spec.Requirements[0].Epic != "water" || spec.Requirements[1].Epic != "sun" {
		t.Errorf("got %+v", spec.Requirements)
	}
}

// What a person wrote can have problems. They are not the fault of the model.
func TestProblemOfAPersonRefusesNothing(t *testing.T) {
	sess := sessionWith(named, placed)
	own := requirement("Names", named)
	own.ID, own.Epic, own.Text, own.Scenarios[0].ID = "R1", "water", "It is nice.", "R1.1"
	store(sess, plan.Spec{Last: 1, Requirements: []plan.Requirement{own}})
	m := &model{answers: []string{reply(t, requirement("Places", placed))}}
	spec, err := Write(t.Context(), m, sess)
	if err != nil || len(m.prompts) != 1 {
		t.Fatalf("asked %d times: %v", len(m.prompts), err)
	}
	if r, _ := scenarioOf(t, spec, named); r.ID != "R1" || r.Text != "It is nice." {
		t.Errorf("the words of the person changed: %+v", r)
	}
	if _, s := scenarioOf(t, spec, placed); s.Plain {
		t.Error("the answer was not used")
	}
}

func TestCriticalRequirements(t *testing.T) {
	tests := []struct {
		name string
		edit func(r *plan.Requirement)
		want bool
	}{
		{"nothing", func(*plan.Requirement) {}, false},
		{"the scope", func(r *plan.Requirement) { r.From = []int{3} }, false},
		{"the outcome", func(r *plan.Requirement) { r.From = []int{1} }, true},
		{"a confirmed decision", func(r *plan.Requirement) { r.From = []int{3, 2} }, true},
		{"security", func(r *plan.Requirement) { r.Kind = "security" }, true},
		{"privacy", func(r *plan.Requirement) { r.Kind = "privacy" }, true},
		{"the model says so", func(r *plan.Requirement) { r.Critical = true }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := requirement("Names", named)
			tt.edit(&r)
			spec := write(t, &model{answers: []string{reply(t, r)}}, sessionWith(named))
			if got, _ := scenarioOf(t, spec, named); got.Critical != tt.want {
				t.Errorf("critical is %t, want %t", got.Critical, tt.want)
			}
		})
	}
}

func TestEvidenceNeedsThePermission(t *testing.T) {
	const secret = "func water()"
	tests := []struct {
		name string
		code session.Code
		repo string
		want bool
	}{
		{"public", session.Code{}, "octo/shop", true},
		{"private and allowed", session.Code{Private: true, Allowed: true}, "octo/shop", true},
		{"private", session.Code{Private: true}, "octo/shop", false},
		{"another repo", session.Code{}, "octo/other", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.code.Evidence = []session.Evidence{{ID: "E1", File: "water.go", Line: 1, Quote: secret, Says: "It waters"}}
			sess := sessionWith(named)
			sess.Code = map[string]session.Code{tt.repo: tt.code}
			m := &model{answers: []string{reply(t, requirement("Names", named))}}
			write(t, m, sess)
			if got := strings.Contains(m.prompts[0], secret); got != tt.want {
				t.Errorf("the model got the evidence: %t, want %t", got, tt.want)
			}
		})
	}
}

func TestStatementsThatTheModelGets(t *testing.T) {
	m := &model{answers: []string{reply(t, requirement("Names", named))}}
	write(t, m, sessionWith(named))
	numbers := []int{}
	for _, s := range m.asked(t, 0).Statements {
		numbers = append(numbers, s.Number)
	}
	if !slices.Equal(numbers, []int{1, 2, 3}) {
		t.Errorf("the model got the statements %v, want those that are not gone", numbers)
	}
}

func TestSchemaIsJSON(t *testing.T) {
	if !json.Valid([]byte(schema)) {
		t.Error("the schema is no JSON")
	}
}
