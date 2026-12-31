package session

import (
	"slices"
	"strings"
)

// Parts of Session.Proposal.
const (
	PartNeeds        = "needs"        // who needs it and what for
	PartSuccess      = "success"      // how success is measured
	PartDepends      = "depends"      // what it depends on
	PartImpact       = "impact"       // what changes for what exists
	PartAlternatives = "alternatives" // what was decided against
)

// NoneText is the only entry of a part of which the person said that there is nothing. It is an
// answer, so the part is not missing.
const NoneText = "There is none"

// ProposalEntry is one entry of a part.
type ProposalEntry struct {
	Text   string `json:"text"`
	WhyNot string `json:"why_not,omitempty"` // only of an alternative
}

// ProposalParts returns the parts in their order. The page knows them too.
func ProposalParts() []string {
	return []string{PartNeeds, PartSuccess, PartDepends, PartImpact, PartAlternatives}
}

// IsNone reports whether the text of an entry is NoneText. Case, spaces and a full stop do not count.
func IsNone(text string) bool {
	return strings.EqualFold(strings.TrimRight(strings.Join(strings.Fields(text), " "), ". "), NoneText)
}

// MissingProposal names the parts that nobody answered yet, in the order of ProposalParts.
func (s *Session) MissingProposal() []string {
	missing := []string{}
	for _, part := range ProposalParts() {
		if !slices.ContainsFunc(s.Proposal[part], func(e ProposalEntry) bool { return strings.TrimSpace(e.Text) != "" }) {
			missing = append(missing, part)
		}
	}
	return missing
}
