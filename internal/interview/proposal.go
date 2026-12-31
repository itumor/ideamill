package interview

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

// entry is a session.ProposalEntry with a proof.
type entry struct {
	Text   string `json:"text"`
	WhyNot string `json:"why_not"`
	Said   string `json:"said"` // quote of the person, empty for an assumption
}

// newProposal returns the proposal after this round. A part of the answer replaces the stored one
// only if it has an entry, so nothing is lost by leaving a part out. A stored entry of a part
// without one goes away only if it was taken back. It never returns nil.
func newProposal(sess *session.Session, text string, a answer) map[string][]session.ProposalEntry {
	proposal := map[string][]session.ProposalEntry{}
	maps.Copy(proposal, sess.Proposal)
	for part, list := range a.Proposal {
		var entries []session.ProposalEntry
		for _, e := range list {
			one := session.ProposalEntry{Text: strings.TrimSpace(e.Text)}
			switch {
			case one.Text == "":
				continue
			case session.IsNone(one.Text):
				one.Text = session.NoneText
			case part == session.PartAlternatives:
				one.WhyNot = strings.TrimSpace(e.WhyNot)
			}
			entries = append(entries, one)
		}
		if len(entries) > 0 {
			proposal[part] = entries
		}
	}
	for part, list := range sess.Proposal {
		if slices.ContainsFunc(a.Proposal[part], func(e entry) bool { return !blank(e.Text) }) {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(list), func(e session.ProposalEntry) bool { return takenBack(sess, text, a, part, e.Text) })
		if len(left) > 0 {
			proposal[part] = left
		} else {
			delete(proposal, part)
		}
	}
	return proposal
}

// takenBack reports whether a stored entry, which the answer does not have, is gone on purpose and
// not only left out: replaced takes it back with words of the new message, or it was an assumption
// that the answer dropped. An assumption that became a decision was confirmed, so its entry stays.
func takenBack(sess *session.Session, text string, a answer, part, old string) bool {
	if slices.ContainsFunc(a.Replaced, func(r session.Replacement) bool {
		return takesBack(r, part, old) && containsWords(plain(text), bare(r.Quote))
	}) {
		return true
	}
	if _, known := knownAssumption(sess, assumed(part, old)); a.Proposal == nil || !known || isAssumed(a, part, old) {
		return false
	}
	return !slices.ContainsFunc(a.Brief.Decisions, func(d decision) bool { return containsWords(plain(d.What), bare(old)) })
}

// takesBack reports whether r names the entry, written like its assumption, and nothing replaces it.
func takesBack(r session.Replacement, part, old string) bool {
	return blank(r.New) && sameAssumption(r.Old, assumed(part, old))
}

// checkProposal returns what is wrong with the proposal of the answer and with the question for
// its parts. An answer without a proposal breaks no rule.
func checkProposal(sess *session.Session, text string, a answer) []error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	parts := session.ProposalParts()
	for _, part := range slices.Sorted(maps.Keys(a.Proposal)) {
		if !slices.Contains(parts, part) {
			refuse("proposal has the part %q, which is not one of %s", part, strings.Join(parts, ", "))
		}
	}
	for _, part := range parts {
		list := slices.DeleteFunc(slices.Clone(a.Proposal[part]), func(e entry) bool { return blank(e.Text) })
		for _, e := range list {
			none := session.IsNone(e.Text)
			if none && len(list) > 1 {
				refuse("proposal.%s says %q and has other entries: keep only what is true", part, session.NoneText)
			}
			if part == session.PartSuccess && !none {
				if why := readiness.NotMeasurable(e.Text); why != "" {
					refuse("proposal.success has %q, which nobody can measure (%s): name a number, a date or something that a person can observe, or leave it out and ask how the person would notice it", e.Text, why)
				}
			}
			if part == session.PartAlternatives && !none && blank(e.WhyNot) {
				refuse("proposal.alternatives has %q without why_not: write why it was decided against", e.Text)
			}
			known := slices.ContainsFunc(sess.Proposal[part], func(old session.ProposalEntry) bool { return bare(old.Text) == bare(e.Text) })
			if !known && !personSaid(sess, text, e.Said) && !isAssumed(a, part, e.Text) {
				refuse("proposal.%s has %q without a word-for-word quote of the person in said: quote the person, or write %q into brief.assumptions", part, e.Text, assumed(part, e.Text))
			}
		}
	}

	after := session.Session{Proposal: newProposal(sess, text, a)}
	for _, part := range parts {
		for _, e := range after.Proposal[part] {
			if !slices.ContainsFunc(a.Replaced, func(r session.Replacement) bool { return takesBack(r, part, e.Text) }) {
				continue
			}
			if slices.ContainsFunc(a.Proposal[part], func(got entry) bool { return bare(got.Text) == bare(e.Text) }) {
				refuse("replaced takes %q back, but it is still in proposal.%s: keep it in one of them only", assumed(part, e.Text), part)
			} else {
				refuse("replaced has no word-for-word quote of new_message for %q: only the person can take it back", assumed(part, e.Text))
			}
		}
	}
	missing := after.MissingProposal()
	if a.Proposal != nil && a.Verdict == VerdictReady && modeOf(sess) == modeAutonomous && len(missing) > 0 {
		refuse("proposal has nothing in %s, but the mode autonomous leaves no part empty: fill it in with an assumption and its reason", strings.Join(missing, ", "))
	}

	asking := 0
	for i, q := range a.Questions {
		if len(q.AsksFor) > 0 {
			asking++
		}
		for _, part := range q.AsksFor {
			if !slices.Contains(parts, part) {
				refuse("question %d has %q in asks_for, which is not one of %s", i+1, part, strings.Join(parts, ", "))
			} else if !slices.Contains(missing, part) {
				refuse("question %d asks for %s, which is answered already in proposal: do not ask for it again", i+1, part)
			}
		}
	}
	if asking > 1 {
		refuse("%d questions ask for parts of the proposal: ask for all of them in one question", asking)
	}
	return broken
}

// assumed is the text of the assumption for an entry that the person did not say.
func assumed(part, text string) string { return part + ": " + strings.TrimSpace(text) }

func isAssumed(a answer, part, text string) bool {
	return slices.ContainsFunc(a.Brief.Assumptions, func(old string) bool { return sameAssumption(old, assumed(part, text)) })
}
