package requirements

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const cable = "A device on a cable may open the page too."

// answeredSession has the requirement R1 for the criterion named, and an answer that came after it with the number S5.
func answeredSession(edit func(r *plan.Requirement)) *session.Session {
	sess := sessionWith(named)
	old := requirement("Home Wi-Fi", named)
	old.ID, old.Epic, old.Text, old.From = "R1", "water", "The page SHALL open only for devices in the home Wi-Fi.", []int{3}
	old.Scenarios[0].ID = "R1.1"
	if edit != nil {
		edit(&old)
	}
	store(sess, plan.Spec{Last: 1, Requirements: []plan.Requirement{old}, Sizes: map[string]string{"remind": plan.SizeSmall}})
	sess.Brief = session.Brief{Outcome: "No plant dies", InScope: []string{"A list of plants"}, Decisions: []session.Decision{{What: "Only the owner sees the list"}}}
	sess.Settled = map[string]session.Settled{"a": {Question: "Who may open the page?", Answer: cable, By: session.ByPerson}}
	sess.DecideAnswer("a")
	return sess
}

// fixed is R1 as the answer wants it.
func fixed() plan.Requirement {
	r := requirement("Home network", named)
	r.ID, r.Text, r.From, r.Scenarios[0].ID = "R1", "The page SHALL open for each device in the home network, also on a cable.", []int{3, 5}, "R1.1"
	return r
}

func correcting(t *testing.T, list ...plan.Requirement) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"requirements": []plan.Requirement{}, "corrected": list, "sizes": []map[string]string{{"ticket": "remind", "size": plan.SizeLarge}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnswerCorrectsRequirement(t *testing.T) {
	sess := answeredSession(nil)
	m := &model{answers: []string{correcting(t, fixed())}}
	spec := write(t, m, sess)
	if len(m.prompts) != 1 {
		t.Fatalf("the model was asked %d times", len(m.prompts))
	}
	q := m.asked(t, 0)
	if !slices.ContainsFunc(q.Statements, func(s statement) bool { return s.Number == 5 && s.New && s.Confirmed && s.Text == cable }) {
		t.Errorf("statements %+v", q.Statements)
	}
	if len(q.Criteria) != 0 || len(q.Requirements) != 1 || q.Requirements[0].Name != "Home Wi-Fi" || !q.Requirements[0].Correctable || len(q.Requirements[0].Scenarios) != 1 {
		t.Errorf("the request is %+v", q)
	}
	r, s := scenarioOf(t, spec, named)
	if len(spec.Requirements) != 1 || r.ID != "R1" || r.Text != fixed().Text || r.Name != "Home network" || !slices.Equal(r.From, []int{3, 5}) || s.ID != "R1.1" {
		t.Errorf("got %+v", spec.Requirements)
	}
	if spec.Sizes["remind"] != plan.SizeSmall {
		t.Errorf("sizes %v", spec.Sizes)
	}

	// Once it was used, no model is asked.
	store(sess, spec)
	sess.UseAnswers(sess.NewAnswers())
	if again, err := Write(t.Context(), nil, sess); err != nil || plan.HashSpec(again) != plan.HashSpec(spec) {
		t.Errorf("a second run: %v", err)
	}
}

func TestAnswerLeavesEditedRequirement(t *testing.T) {
	// Nothing else can change, so no model is asked.
	sess := answeredSession(func(r *plan.Requirement) { r.Edited = true })
	before := sess.Specs[plan.Hash(*sess.Plan)]
	m := &model{}
	if spec := write(t, m, sess); len(m.prompts) != 0 || plan.HashSpec(spec) != plan.HashSpec(before) {
		t.Errorf("asked %d times, got %+v", len(m.prompts), spec)
	}

	// Beside another one that can change, the model names the edited one all the same.
	sess = sessionWith(named, placed)
	edited := answeredSession(func(r *plan.Requirement) { r.Edited = true })
	mine := edited.Specs[plan.Hash(*edited.Plan)].Requirements[0]
	other := requirement("Places", placed)
	other.ID, other.Epic, other.Scenarios[0].ID = "R2", "water", "R2.1"
	store(sess, plan.Spec{Last: 2, Requirements: []plan.Requirement{mine, other}})
	sess.Brief, sess.Settled, sess.Statements, sess.AnswerDecisions = edited.Brief, edited.Settled, edited.Statements, edited.AnswerDecisions
	both := correcting(t, fixed())
	m = &model{answers: []string{both, both}}
	spec := write(t, m, sess)
	if reason := m.reason(t, 1); !strings.Contains(reason, "R1") || !strings.Contains(reason, "person") {
		t.Errorf("the reason is %q", reason)
	}
	for _, seen := range m.asked(t, 0).Requirements {
		if seen.Correctable != (seen.ID == "R2") {
			t.Errorf("%s has correctable %t", seen.ID, seen.Correctable)
		}
	}
	if now, _ := scenarioOf(t, spec, named); now.Text != mine.Text || !now.Edited {
		t.Errorf("the words of the person changed: %+v", now)
	}
}

func TestRefusedCorrections(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(r *plan.Requirement)
		want string
	}{
		{"unknown number", func(r *plan.Requirement) { r.ID = "R9" }, "R9"},
		{"no new answer in from", func(r *plan.Requirement) { r.From = []int{3} }, "new_answer"},
		{"unknown statement", func(r *plan.Requirement) { r.From = []int{5, 9} }, "statement 9"},
		{"lost criterion", func(r *plan.Requirement) { r.Scenarios[0].Of = nil }, "lost the criterion"},
		{"another criterion", func(r *plan.Requirement) {
			r.Scenarios[0].Of = append(r.Scenarios[0].Of, plan.Criterion{Ticket: "remind", Text: "Each plant can sing."})
		}, "did not have"},
		{"no duty", func(r *plan.Requirement) { r.Text = "It is nice." }, "SHALL"},
		{"no name", func(r *plan.Requirement) { r.Name = "" }, "no name"},
		{"no result", func(r *plan.Requirement) { r.Scenarios[0].Then = nil }, "no then"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sess := answeredSession(nil)
			bad := fixed()
			tt.edit(&bad)
			m := &model{answers: []string{correcting(t, bad), correcting(t, fixed())}}
			spec := write(t, m, sess)
			if reason := m.reason(t, 1); !strings.Contains(reason, tt.want) {
				t.Errorf("the reason is %q, want %q in it", reason, tt.want)
			}
			if r, _ := scenarioOf(t, spec, named); r.Text != fixed().Text {
				t.Errorf("got %+v", r)
			}
			// Refused twice, so the old one stays.
			spec = write(t, &model{answers: []string{correcting(t, bad), correcting(t, bad)}}, sess)
			if r, _ := scenarioOf(t, spec, named); r.Text != "The page SHALL open only for devices in the home Wi-Fi." {
				t.Errorf("a refused correction was stored: %+v", r)
			}
		})
	}
}

// A correction cannot take the name of another requirement, whichever of them stands first.
func TestCorrectionWithTakenName(t *testing.T) {
	sess := answeredSession(nil)
	sess.Plan.Tickets[0].Acceptance = []string{named, placed}
	first := fixed()
	first.Epic, first.Name, first.Text, first.From = "water", "Home Wi-Fi", "The page SHALL open only for devices in the home Wi-Fi.", []int{3}
	other := requirement("Home network", placed)
	other.ID, other.Epic, other.Scenarios[0].ID = "R2", "water", "R2.1"
	store(sess, plan.Spec{Last: 2, Requirements: []plan.Requirement{first, other}})
	taken := correcting(t, fixed())
	m := &model{answers: []string{taken, taken}}
	if r, _ := scenarioOf(t, write(t, m, sess), named); r.Name != "Home Wi-Fi" || !strings.Contains(m.reason(t, 1), "R2") {
		t.Errorf("got %+v", r)
	}
}

func TestCorrectionBesideOpenCriterion(t *testing.T) {
	sess := answeredSession(nil)
	old := sess.Specs[plan.Hash(*sess.Plan)]
	sess.Plan.Tickets[0].Acceptance = []string{named, placed}
	store(sess, plan.MoveSpec(*sess.Plan, old)) // R2 is plain
	both := `{"requirements": ` + text(t, []plan.Requirement{requirement("Places", placed)}) + `, "corrected": ` + text(t, []plan.Requirement{fixed()}) + `}`
	m := &model{answers: []string{both}}
	spec := write(t, m, sess)
	if r, _ := scenarioOf(t, spec, named); r.ID != "R1" || r.Text != fixed().Text {
		t.Errorf("got %+v", r)
	}
	if r, s := scenarioOf(t, spec, placed); s.Plain || r.ID != "R3" {
		t.Errorf("got %+v", r)
	}
}

func text(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnswerWithoutCorrections(t *testing.T) {
	sess := answeredSession(nil)
	before := sess.Specs[plan.Hash(*sess.Plan)]
	if spec := write(t, &model{answers: []string{`{"requirements": []}`}}, sess); plan.HashSpec(spec) != plan.HashSpec(before) {
		t.Errorf("got %+v", spec)
	}
	// A failure is known, so that the answer counts as new the next time.
	if spec, err := Write(t.Context(), nil, sess); !errors.Is(err, ErrNoModel) || plan.HashSpec(spec) != plan.HashSpec(before) {
		t.Errorf("without a model: %v", err)
	}
}

func TestSchemaWithCorrections(t *testing.T) {
	for _, form := range []string{schema, changeSchema} {
		form = askingForCorrections(askingForDetails(askingForNoRequirement(form)))
		var got struct {
			Required   []string
			Properties map[string]any
		}
		if err := json.Unmarshal([]byte(form), &got); err != nil {
			t.Fatal(err)
		}
		if _, ok := got.Properties["corrected"]; !ok || !slices.Contains(got.Required, "corrected") || !slices.Contains(got.Required, "details") {
			t.Errorf("required %q", got.Required)
		}
	}
}
