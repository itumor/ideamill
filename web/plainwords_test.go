package web

import (
	"regexp"
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// TestEveryPartHasPlainWords compares the table of the page with the parts that Go knows. A part without
// plain words would be shown with the name of its field.
func TestEveryPartHasPlainWords(t *testing.T) {
	page, err := Files.ReadFile("interview.mjs")
	if err != nil {
		t.Fatal(err)
	}
	table := regexp.MustCompile(`(?s)\nconst proposalParts = \{\n(.*?)\n\};`).FindSubmatch(page)
	if table == nil {
		t.Fatal("interview.mjs has no table proposalParts")
	}
	var names []string
	for _, line := range regexp.MustCompile(`(?m)^\s*"?(\w+)"?: "[^"]+",?$`).FindAllSubmatch(table[1], -1) {
		names = append(names, string(line[1]))
	}
	if parts := session.ProposalParts(); !slices.Equal(names, parts) {
		t.Errorf("proposalParts in interview.mjs has %q, session.ProposalParts() has %q: give each part its plain words", names, parts)
	}
}
