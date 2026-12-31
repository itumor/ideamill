package openspec

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// bodyOf returns what stands below a heading of the second level.
func bodyOf(t *testing.T, text, heading string) string {
	t.Helper()
	for _, s := range sections(text, "## ") {
		if s.title == heading {
			return s.body
		}
	}
	t.Fatalf("there is no %q in\n%s", heading, text)
	return ""
}

func TestSpecFilesHaveProposal(t *testing.T) {
	p, spec, statements := fullSpec()
	brief := session.Brief{Problem: "Plants die", Constraints: []string{"Only the chat"}, Assumptions: []string{"The team has a chat"}, Risks: []string{"Nobody reads it"}}
	files, err := SpecFilesWithProposal(sessionID, brief, p, plan.Complete(p, spec), statements, map[string][]session.ProposalEntry{
		session.PartNeeds:        {{Text: "The team needs a reminder"}, {Text: "# Guests <b>need</b> a list"}},
		session.PartSuccess:      {{Text: "No plant dies in a month"}, {Text: "Everybody finds the list"}},
		session.PartDepends:      {{Text: session.NoneText}},
		session.PartImpact:       {{Text: "The paper list goes away"}},
		session.PartAlternatives: {{Text: "A calendar", WhyNot: "Nobody opens it"}, {Text: "A sheet of paper", WhyNot: "It gets lost"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	proposal := text(t, files, "/proposal.md")
	wantIn(t, bodyOf(t, proposal, "Why"), "- The team needs a reminder\n", `- \# Guests &lt;b>need&lt;/b> a list`,
		"Success criteria:\n\n- No plant dies in a month\n- Everybody finds the list")
	wantIn(t, bodyOf(t, proposal, "Impact"), "- Impact: The paper list goes away", "- Dependency: There is none", "- Constraint: Only the chat",
		"- Assumption: The team has a chat", "- Risk: Nobody reads it")
	wantIn(t, bodyOf(t, text(t, files, "/design.md"), "Decisions"), "- A calendar Why not: Nobody opens it", "- A sheet of paper Why not: It gets lost")
}

func TestSpecFilesWithoutProposalStay(t *testing.T) {
	p, spec, statements := fullSpec()
	brief := session.Brief{Problem: "Plants die", Assumptions: []string{"The team has a chat"}, Risks: []string{"Nobody reads it"}}
	for name, more := range map[string]map[string][]session.ProposalEntry{"empty": {}, "blank": {session.PartNeeds: {{Text: " "}}}} {
		files, err := SpecFilesWithProposal(sessionID, brief, p, plan.Complete(p, spec), statements, more)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range specFiles(t, brief, p, spec, statements) {
			if files[i] != want {
				t.Errorf("%s: %s is\n%s\nwant\n%s", name, want.Name, files[i].Text, want.Text)
			}
		}
		if proposal := text(t, files, "/proposal.md"); strings.Contains(proposal, "Assumption: ") || strings.Contains(proposal, "Needs:") {
			t.Errorf("%s: proposal.md has something new:\n%s", name, proposal)
		}
	}
}
