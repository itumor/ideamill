package design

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

// model gives its answers in order and keeps the prompts.
type model struct {
	answers []plan.Design
	prompts []string
}

func (m *model) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	m.prompts = append(m.prompts, r.Prompt)
	if len(m.answers) == 0 {
		return nil, errors.New("the model is away")
	}
	next := m.answers[0]
	m.answers = m.answers[1:]
	return json.Marshal(next)
}

// sessionWith has one ticket of that risk, and code with one piece of evidence.
func sessionWith(risk string) *session.Session {
	p := plan.Plan{
		Epics:   []plan.Epic{{Key: "water"}},
		Tickets: []plan.Ticket{{Key: "remind", Epic: "water", Title: "Remind", Acceptance: []string{"It reminds"}, Risk: risk}},
	}
	return &session.Session{
		Repo: "octo/shop", Plan: &p,
		Specs: map[string]plan.Spec{plan.Hash(p): plan.Complete(p, plan.Spec{})},
		Code: map[string]session.Code{"octo/shop": {
			Commit: "c0ffee1234", Files: []session.CodeFile{{Path: "main.go"}},
			Evidence: []session.Evidence{{ID: "E1", File: "main.go", Line: 3, Quote: "func main() {", Says: "It is a program"}},
		}},
	}
}

// good fits a session with evidence.
func good(depth string) plan.Design {
	d := plan.Design{Decisions: []plan.DesignDecision{{What: "A timer", Why: "It is enough", Alternatives: []string{"A queue: too much"}}}}
	for _, topic := range plan.TopicsOf(depth) {
		d.Parts = append(d.Parts, plan.DesignPart{Topic: topic, Text: "About it."})
	}
	d.Parts[0].Evidence = []string{"E1"}
	return d
}

// wantRefused lets the model give bad twice and wants each of words in the reason.
func wantRefused(t *testing.T, sess *session.Session, bad plan.Design, words ...string) {
	t.Helper()
	m := &model{answers: []plan.Design{bad, bad}}
	got, _, err := Write(t.Context(), m, sess)
	if err == nil || len(got.Parts) != 0 {
		t.Fatalf("the answer was accepted: %+v", got)
	}
	if len(m.prompts) != 2 {
		t.Fatalf("the model was asked %d times, want 2", len(m.prompts))
	}
	_, reason, _ := strings.Cut(m.prompts[1], "\nThe reason: ")
	for _, word := range words {
		if !strings.Contains(reason, word) || !strings.Contains(err.Error(), word) {
			t.Errorf("%q is not in the reason %q and the error %q", word, reason, err)
		}
	}
}

func without(d plan.Design, topic string) plan.Design {
	d.Parts = slices.DeleteFunc(d.Parts, func(p plan.DesignPart) bool { return p.Topic == topic })
	return d
}

func TestHighRiskWithoutRollbackIsRefused(t *testing.T) {
	bad := without(good(plan.DepthDeep), plan.TopicRollback)
	wantRefused(t, sessionWith("high"), bad, `"rollback"`)

	// With a reason the topic can be left out.
	bad.NotNeeded = []plan.DesignSkip{{Topic: plan.TopicRollback, Why: "Nothing is stored"}}
	got, _, err := Write(t.Context(), &model{answers: []plan.Design{bad}}, sessionWith("high"))
	if err != nil || got.Depth != plan.DepthDeep || len(got.NotNeeded) != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestDecisionWithoutAlternativeIsRefused(t *testing.T) {
	bad := good(plan.DepthSmall)
	bad.Decisions[0].Alternatives = []string{" "}
	wantRefused(t, sessionWith("low"), bad, "no alternative")
	bad = good(plan.DepthSmall)
	bad.Decisions[0].Why = ""
	wantRefused(t, sessionWith("low"), bad, "no reason")
}

func TestUnknownEvidenceIsRefused(t *testing.T) {
	bad := good(plan.DepthSmall)
	bad.Parts[0].Evidence = []string{"E1", "E7"}
	bad.Decisions[0].Evidence = []string{"E8"}
	wantRefused(t, sessionWith("low"), bad, `"E7"`, `"E8"`)
}

func TestCurrentStateNeedsEvidence(t *testing.T) {
	bad := good(plan.DepthSmall)
	bad.Parts[0].Evidence = nil
	wantRefused(t, sessionWith("low"), bad, "current state", "evidence")

	// Whoever names a file that was read says something about the code too.
	bad = good(plan.DepthSmall)
	bad.Parts[1].Text = "The timer starts in main.go."
	bad.Decisions[0].Why = "`main.go` has one already"
	wantRefused(t, sessionWith("low"), bad, "proposed architecture", "decision 1")
	fine := good(plan.DepthSmall)
	fine.Parts[1].Text = "A new file domain.go has the timer."
	if _, _, err := Write(t.Context(), &model{answers: []plan.Design{fine}}, sessionWith("low")); err != nil {
		t.Error(err)
	}
}

func TestWithoutEvidenceGoWritesTheCurrentState(t *testing.T) {
	invented := good(plan.DepthSmall)
	invented.Parts[0] = plan.DesignPart{Topic: plan.TopicCurrentState, Text: "An invented state."}
	for name, tt := range map[string]struct {
		edit func(s *session.Session)
		want string
	}{
		"no repo":       {func(s *session.Session) { s.Repo = "" }, "There is no repo"},
		"not read":      {func(s *session.Session) { s.Code = nil }, "was not read"},
		"nothing found": {func(s *session.Session) { c := s.Code[s.Repo]; c.Evidence = nil; s.Code[s.Repo] = c }, "nothing in it was found"},
		"private":       {func(s *session.Session) { c := s.Code[s.Repo]; c.Private = true; s.Code[s.Repo] = c }, "was not read"},
	} {
		t.Run(name, func(t *testing.T) {
			sess := sessionWith("low")
			tt.edit(sess)
			m := &model{answers: []plan.Design{invented}}
			got, code, err := Write(t.Context(), m, sess)
			if err != nil {
				t.Fatal(err)
			}
			if got.Parts[0].Topic != plan.TopicCurrentState || !strings.Contains(got.Parts[0].Text, tt.want) || strings.Contains(got.Parts[0].Text, "invented") {
				t.Errorf("the current state is %q", got.Parts[0].Text)
			}
			if strings.Contains(m.prompts[0], "func main") || len(code.Evidence) != 0 {
				t.Error("the model got code that it may not have")
			}
		})
	}
}

func TestQuestionAndResult(t *testing.T) {
	sess := sessionWith("low")
	hash := plan.Hash(*sess.Plan)
	spec := sess.Specs[hash]
	old := good(plan.DepthSmall)
	old.Parts[1].Text = "Words of a person."
	spec.Design = &old
	sess.Specs[hash] = spec
	surplus := good(plan.DepthDeep) // more than a small plan needs
	got, code, err := Write(t.Context(), &model{answers: []plan.Design{surplus}}, sess)
	if err != nil || len(got.Parts) != 2 || got.Depth != plan.DepthSmall {
		t.Errorf("got %+v, %v", got, err)
	}
	if code.Plan != hash || code.Repo != "octo/shop" || code.Commit != "c0ffee1234" || len(code.Evidence) != 1 {
		t.Errorf("the design rests on %+v", code)
	}

	m := &model{answers: []plan.Design{surplus}}
	if _, _, err := Write(t.Context(), m, sess); err != nil {
		t.Fatal(err)
	}
	var q question
	if err := json.Unmarshal([]byte(m.prompts[0]), &q); err != nil {
		t.Fatal(err)
	}
	if len(q.Topics) != 2 || len(q.Tickets) != 1 || len(q.Requirements) != 1 || len(q.Evidence) != 1 {
		t.Errorf("the model got %+v", q)
	}
	if q.Design == nil || q.Design.Parts[1].Text != "Words of a person." || len(q.Design.Parts[0].Evidence) != 0 {
		t.Errorf("the model got the old design %+v", q.Design)
	}
	if len(old.Parts[0].Evidence) != 1 {
		t.Error("the session changed")
	}
}

func TestNothingToAsk(t *testing.T) {
	if _, _, err := Write(t.Context(), nil, sessionWith("low")); !errors.Is(err, ErrNoModel) {
		t.Errorf("without a model: %v", err)
	}
	sess := sessionWith("low")
	sess.Specs = nil
	if _, _, err := Write(t.Context(), &model{}, sess); !errors.Is(err, ErrNoSpec) {
		t.Errorf("without requirements: %v", err)
	}
}
