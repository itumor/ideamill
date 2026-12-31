package requirements

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// inShop is a session whose repo says already that each plant is listed, with two scenarios.
func inShop() *session.Session {
	sess := sessionWith(named)
	sess.Code = map[string]session.Code{"octo/shop": {Commit: "c1", Specs: []session.Capability{{
		Name: "plants", Purpose: "Plants", Requirements: []session.ExistingRequirement{{
			Name: "Plant list", Text: "The page SHALL list each plant.",
			Scenarios: []session.ExistingScenario{
				{Name: "One plant", Given: []string{}, When: []string{"there is one plant"}, Then: []string{"the page lists it"}},
				{Name: "No plant", Given: []string{"an empty shop"}, When: []string{"the page opens"}, Then: []string{"it says so"}},
			},
		}},
	}}}}
	return sess
}

// changed changes the first scenario and lets the second one stay.
func changed() plan.Requirement {
	r := requirement("Plant list", named)
	r.Change, r.Spec, r.Text = plan.Modified, "plants", ""
	r.Scenarios[0].Name = "One plant"
	r.Scenarios = append(r.Scenarios, plan.Scenario{Name: "No plant"})
	return r
}

func TestExistingRequirementsAreOffered(t *testing.T) {
	sess := inShop()
	m := &model{answers: []string{reply(t, changed())}}
	spec := write(t, m, sess)
	if len(m.prompts) != 1 {
		t.Fatalf("the model was asked %d times", len(m.prompts))
	}
	if q := m.asked(t, 0); len(q.Existing) != 1 || q.Existing[0].Spec != "plants" || q.Existing[0].Name != "Plant list" || len(q.Existing[0].Scenarios) != 2 {
		t.Errorf("the model got %+v", q.Existing)
	}
	r, _ := scenarioOf(t, spec, named)
	if r.Change != plan.Modified || r.Spec != "plants" || r.Text != "The page SHALL list each plant." || len(r.Scenarios) != 2 {
		t.Fatalf("got %+v", r)
	}
	if s := r.Scenarios[1]; !slices.Equal(s.Given, []string{"an empty shop"}) || !slices.Equal(s.When, []string{"the page opens"}) || !slices.Equal(s.Then, []string{"it says so"}) {
		t.Errorf("the scenario that stays is %+v", s)
	}
	if !json.Valid([]byte(changeSchema)) || !strings.Contains(changeSchema, `"was": {`) || !strings.Contains(changeSchema, `"reason", "migration"]`) {
		t.Error("the schema for a change is wrong")
	}

	// Without specifications, or without the permission for them, the question has nothing of them.
	for name, edit := range map[string]func(*session.Code){
		"none":    func(c *session.Code) { c.Specs = nil },
		"private": func(c *session.Code) { c.Private = true },
	} {
		sess := inShop()
		code := sess.Code["octo/shop"]
		edit(&code)
		sess.Code["octo/shop"] = code
		answer := requirement("Names", named)
		answer.Change, answer.Spec = plan.Modified, "plants" // nobody asked for it
		m := &model{answers: []string{reply(t, answer)}}
		r, _ := scenarioOf(t, write(t, m, sess), named)
		if strings.Contains(m.prompts[0], `"existing"`) || strings.Contains(m.prompts[0], "Plant list") || r.Change != "" || r.Spec != "" {
			t.Errorf("%s: the prompt is %s, the requirement %+v", name, m.prompts[0], r)
		}
	}
}

func TestChangedRequirementIsNotOfferedAgain(t *testing.T) {
	sess := inShop()
	first := write(t, &model{answers: []string{reply(t, changed())}}, sess)
	sess.Plan.Tickets[0].Acceptance = append(sess.Plan.Tickets[0].Acceptance, placed)
	store(sess, first)
	m := &model{answers: []string{reply(t, requirement("Places", placed))}}
	write(t, m, sess)
	if q := m.asked(t, 0); len(q.Existing) != 0 {
		t.Errorf("the model got %+v", q.Existing)
	}
}

func TestUnknownTargetGoesBack(t *testing.T) {
	for name, tt := range map[string]struct {
		edit func(*plan.Requirement)
		want string
	}{
		"requirement":     {func(r *plan.Requirement) { r.Name = "Plant lists" }, `"Plant lists"`},
		"other letters":   {func(r *plan.Requirement) { r.Name = "plant list" }, `"plant list"`},
		"capability":      {func(r *plan.Requirement) { r.Spec = "trees" }, "openspec/specs/trees/spec.md"},
		"old name":        {func(r *plan.Requirement) { r.Change, r.Was = plan.Renamed, "Trees" }, `"Trees"`},
		"added a second":  {func(r *plan.Requirement) { r.Change = plan.Added }, "has one with this name"},
		"silently worded": {func(r *plan.Requirement) { r.Scenarios[1].When = []string{"x"}; r.Scenarios[1].Then = []string{"y"} }, `"No plant"`},
	} {
		wrong := changed()
		tt.edit(&wrong)
		m := &model{answers: []string{reply(t, wrong), reply(t, changed())}}
		spec := write(t, m, inShop())
		if reason := m.reason(t, 1); !strings.Contains(reason, tt.want) {
			t.Errorf("%s: the reason is %q, want %q in it", name, reason, tt.want)
		}
		if r, _ := scenarioOf(t, spec, named); r.Change != plan.Modified {
			t.Errorf("%s: the corrected answer was not used: %+v", name, r)
		}
	}
}

func TestLostScenarioGoesBack(t *testing.T) {
	short := changed()
	short.Scenarios = short.Scenarios[:1]
	said := short
	said.Reason = "No plant goes away: a shop is never empty."
	m := &model{answers: []string{reply(t, short), reply(t, said)}}
	spec := write(t, m, inShop())
	if reason := m.reason(t, 1); !strings.Contains(reason, `"No plant"`) {
		t.Errorf("the reason is %q", reason)
	}
	if r, _ := scenarioOf(t, spec, named); len(r.Scenarios) != 1 || r.Reason != said.Reason {
		t.Errorf("got %+v", r)
	}
}

func TestOldTextKeepsItsForm(t *testing.T) {
	const old = "The page SHALL list each plant:\n\n- with its name\n- with its place"
	for _, said := range []string{"", old, "The page SHALL list each plant: - with its name - with its place"} {
		sess := inShop()
		sess.Code["octo/shop"].Specs[0].Requirements[0].Text = old
		answer := changed()
		answer.Text = said
		if r, _ := scenarioOf(t, write(t, &model{answers: []string{reply(t, answer)}}, sess), named); r.Text != old {
			t.Errorf("%q became %q", said, r.Text)
		}
	}
}

// Nobody knows what the unread specification says. The model cannot help it, so its words are kept.
func TestUnreadSpecificationKeepsTheWords(t *testing.T) {
	sess := inShop()
	code := sess.Code["octo/shop"]
	code.Specs = []session.Capability{{Name: sess.Plan.Epics[0].Key, Unread: "It is larger than 40,000 bytes."}}
	sess.Code["octo/shop"] = code
	m := &model{answers: []string{reply(t, requirement("Names", named))}}
	r, s := scenarioOf(t, write(t, m, sess), named)
	if len(m.prompts) != 1 || r.Name != "Names" || s.Plain {
		t.Errorf("asked %d times, got %+v", len(m.prompts), r)
	}
}
