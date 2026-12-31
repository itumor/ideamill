package openspec

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const codeCommit = "c0ffee1234567890c0ffee1234567890c0ffee12"

func technicalSpec() (plan.Plan, plan.Spec, session.DesignCode) {
	p, spec, _ := fullSpec()
	spec.Design = &plan.Design{
		Parts: []plan.DesignPart{
			{Topic: plan.TopicRollback, Text: "Turn it off."},
			{Topic: plan.TopicContracts, Text: "## Context\n<b>One</b> call:\n- it sends\n- it answers"},
			{Topic: plan.TopicCurrentState, Text: "A list exists.", Evidence: []string{"E1", "E9"}},
		},
		Decisions: []plan.DesignDecision{{What: "A timer", Why: "It is enough", Alternatives: []string{"A queue", "By hand"}, Evidence: []string{"E2"}}},
		NotNeeded: []plan.DesignSkip{{Topic: plan.TopicObservability, Why: "Nothing runs"}},
	}
	return p, spec, session.DesignCode{Repo: "octo/shop", Commit: codeCommit, Evidence: []session.Evidence{
		{ID: "E1", File: "a (b)/list.go", Line: 12}, {ID: "E2", File: "main.go", Line: 3},
	}}
}

func designOf(t *testing.T, brief session.Brief, p plan.Plan, spec plan.Spec, code session.DesignCode) string {
	t.Helper()
	files, err := SpecFilesWithDesign(sessionID, brief, p, plan.Complete(p, spec), nil, nil, code)
	if err != nil {
		t.Fatal(err)
	}
	return text(t, files, "design.md")
}

// sectionOf returns what stands below a heading of the second level.
func sectionOf(t *testing.T, file, heading string) string {
	t.Helper()
	for _, s := range sections(file, "## ") {
		if s.title == heading {
			return s.body
		}
	}
	t.Fatalf("there is no %q in\n%s", heading, file)
	return ""
}

func TestDesignFileHasPartsAndLinks(t *testing.T) {
	p, spec, code := technicalSpec()
	p.Tickets[0].Open = []string{"Who pays?"}
	file := designOf(t, session.Brief{Risks: []string{"It rains", session.OpenPointMark + "Which mail?"}}, p, spec, code)
	blob := "https://github.com/octo/shop/blob/" + codeCommit + "/"
	wantIn(t, sectionOf(t, file, "Context"), "### Current State\n\nA list exists.",
		"[a (b)/list.go, line 12, commit c0ffee1]("+blob+"a%20%28b%29/list.go#L12)")
	wantIn(t, sectionOf(t, file, "Decisions"),
		"- A timer Why: It is enough Not taken: A queue; By hand Code: [main.go, line 3, commit c0ffee1]("+blob+"main.go#L3)",
		"### Contracts\n\n\\## Context\n\n&lt;b>One&lt;/b> call:\n\n- it sends\n- it answers", "- Observability: Nothing runs")
	wantIn(t, sectionOf(t, file, "Migration Plan"), "### Rollback\n\nTurn it off.")
	wantIn(t, sectionOf(t, file, "Open Questions"), "Which mail?", "`"+p.Tickets[0].Key+"`: Who pays?")
	if risks := sectionOf(t, file, "Risks / Trade-offs"); !strings.Contains(risks, "It rains") || strings.Contains(risks, "Which mail?") || strings.Contains(risks, "Who pays?") {
		t.Errorf("the risks are %q", risks)
	}
	if strings.Contains(file, "E9") {
		t.Error("unknown evidence is in the file")
	}
}

func TestDesignFileSaysOnlyWhatIsThere(t *testing.T) {
	p, spec, code := technicalSpec()
	spec.Design.Parts = spec.Design.Parts[1:]
	file := designOf(t, session.Brief{}, p, spec, code)
	for _, heading := range []string{"## Migration Plan", "## Open Questions"} {
		if strings.Contains(file, heading) {
			t.Errorf("%s has nothing to say:\n%s", heading, file)
		}
	}

	// A place that is no repo on GitHub gets no link.
	code.Repo = "octo/shop](javascript:x)"
	if file := designOf(t, session.Brief{}, p, spec, code); strings.Contains(file, "](") || !strings.Contains(file, "main.go, line 3") {
		t.Errorf("design.md is\n%s", file)
	}

	// Without a design the open questions stay where they were.
	spec.Design = nil
	p.Tickets[0].Open = []string{"Who pays?"}
	file = designOf(t, session.Brief{}, p, spec, code)
	wantIn(t, sectionOf(t, file, "Risks / Trade-offs"), "Who pays?")
	if strings.Contains(file, "## Open Questions") {
		t.Errorf("a plan without a design has a new part:\n%s", file)
	}
}
