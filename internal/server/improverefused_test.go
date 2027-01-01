package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

const (
	notUsed  = "Ideamill could not use the last improvement"
	noBetter = "nothing better"
)

// withoutSource is the first requirement with one more scenario, which names no criterion.
func withoutSource(spec plan.Spec) plan.Requirement {
	r := spec.Requirements[0]
	r.Scenarios = append(r.Scenarios[:len(r.Scenarios):len(r.Scenarios)], plan.Scenario{
		Name: "Bad", Given: []string{}, When: []string{"nobody looks"}, Then: []string{"nothing happens"}, Of: []plan.Criterion{}, Test: "Go test",
	})
	return r
}

func TestImproveSaysRefused(t *testing.T) {
	hushLog(t)
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		bad := improvementOf(t, withoutSource(getSpec(t, s, id).Spec))
		return []string{flaws(t, 3), bad, bad, betterText(t, s, id, better), flaws(t, 4)}
	})
	before := getSpec(t, s, id)
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopNoGain || got.Changed || !strings.HasPrefix(got.Refused, notUsed) {
		t.Errorf("stop %q, changed %v, refused %q", got.Stop, got.Changed, got.Refused)
	}
	if now := getSpec(t, s, id); now.SpecHash != before.SpecHash {
		t.Error("the specification is another one")
	}
	if kept := read(t, s, id).Refused[before.SpecHash]; kept != got.Refused {
		t.Errorf("the session has %q", kept)
	}

	// The next run ends with the same specification and refuses nothing.
	got = answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Stop != session.StopNoGain || got.Refused != "" {
		t.Errorf("stop %q, refused %q", got.Stop, got.Refused)
	}
	if v := read(t, s, id); len(v.Refused) != 0 || v.Revisions[before.SpecHash].Stop != session.StopNoGain {
		t.Errorf("the session still has %v", v.Refused)
	}
}

func TestImproveStoresGoodPart(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		r := withoutSource(getSpec(t, s, id).Spec)
		r.Text = better
		bad := improvementOf(t, r)
		return []string{flaws(t, 3), bad, bad, flaws(t, 0)}
	})
	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	now := getSpec(t, s, id)
	if got.Stop != session.StopPassed || !strings.Contains(got.Refused, " 1 of 2 changes") || now.Spec.Requirements[0].Text != better {
		t.Errorf("stop %q, refused %q, text %q", got.Stop, got.Refused, now.Spec.Requirements[0].Text)
	}
	if v := read(t, s, id); v.Refused[now.SpecHash] != got.Refused {
		t.Errorf("the session has %v", v.Refused)
	}
}

// sourceless answers as the Provider, but each improvement has a scenario without a criterion and nothing else.
type sourceless struct {
	llm.Provider
	s  *Server
	id string
}

func (p sourceless) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	if !strings.HasPrefix(r.System, "You improve a specification") {
		return p.Provider.Complete(ctx, r)
	}
	_, sess, err := p.s.openSession(p.id)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"requirements": []any{withoutSource(sess.Specs[planHash(sess)])}})
}

func TestQuickSaysRefused(t *testing.T) {
	hushLog(t)
	flaw := found("The page SHALL do it.", "")
	flaw.Asks = ""
	answers := append([]string{quickReady}, planAnswers(t)...)
	answers = append(answers, wording(t, criteriaOf(goodPlan())...), designWithoutCode(t), foundAll(t, flaw))
	s := fakeServer(t, answers...)
	id := create(t, s, `{"title": "Plants"}`).ID
	s.provider = sourceless{s.provider, s, id}
	startIt(t, s, id, "")
	run := ended(t, s, id)
	wantReady(t, run)
	if says := stepOf(t, run, quickstart.StepImprove).Says; !strings.Contains(says, notUsed) || strings.Contains(says, noBetter) {
		t.Errorf("the chat says %q", says)
	}
}
