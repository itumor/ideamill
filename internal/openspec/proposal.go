package openspec

import (
	"github.com/itumor/ideamill/internal/session"
)

// entries is Session.Proposal. Each method writes nothing for a part without an entry.
type entries map[string][]session.ProposalEntry

func (e entries) texts(part string) []string {
	var out []string
	for _, one := range e[part] {
		out = append(out, one.Text)
	}
	return out
}

// writeWhy adds the needs and the success criteria, which stand below Why.
func (e entries) writeWhy(d *document) {
	if needs := blocks(e.texts(session.PartNeeds)); len(needs) > 0 {
		d.line("Needs:")
		d.list(needs)
	}
	if success := blocks(e.texts(session.PartSuccess)); len(success) > 0 {
		d.line("Success criteria:")
		d.list(success)
	}
}

// impact returns what stands below Impact beside the constraints. The assumptions and risks of
// the brief are there only if somebody answered a part.
func (e entries) impact(brief session.Brief) []string {
	items := append(prefixed("Impact: ", e.texts(session.PartImpact)), prefixed("Dependency: ", e.texts(session.PartDepends))...)
	for _, part := range session.ProposalParts() {
		if len(blocks(e.texts(part))) > 0 {
			items = append(items, prefixed("Assumption: ", brief.Assumptions)...)
			return append(items, prefixed("Risk: ", brief.Risks)...)
		}
	}
	return items
}

// writeAlternatives adds what was decided against, which stands below Decisions.
func (e entries) writeAlternatives(d *document) {
	var items []string
	for _, one := range e[session.PartAlternatives] {
		text, why := block(one.Text), inline(one.WhyNot)
		if text == "" {
			continue
		}
		if why != "" {
			text += " Why not: " + why
		}
		items = append(items, text)
	}
	if len(items) > 0 {
		d.line("Rejected alternatives:")
		d.list(items)
	}
}
