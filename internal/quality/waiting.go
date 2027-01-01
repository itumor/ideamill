package quality

import (
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

// openAsked returns the questions that improving put to the person and that nobody has answered.
func openAsked(sess *session.Session) []session.Asked {
	latest, _ := sess.LatestRevision() // none has no questions
	return slices.DeleteFunc(slices.Clone(latest.Asked), func(one session.Asked) bool { return !IsOpen(sess, one) })
}

// IsOpen reports whether the question still waits for the person: in the interview or as an open point of the brief.
func IsOpen(sess *session.Session, one session.Asked) bool {
	text := Words(one.Text)
	return text != "" && (slices.ContainsFunc(sess.Questions, func(q session.Question) bool { return Words(q.Text) == text }) ||
		slices.ContainsFunc(sess.Brief.OpenPoints(), func(point string) bool { return Words(point) == text }))
}

// waitsFor reports whether one of the open questions came from the finding: it is about the same place and has the same
// quote, or without a quote the same subject.
func (f Finding) waitsFor(open []session.Asked) bool {
	return !f.open && slices.ContainsFunc(open, func(one session.Asked) bool {
		if one.Place != f.Place {
			return false
		}
		if quote := Words(one.Quote); quote != "" {
			return quote == Words(f.Evidence) || quote == Words(firstQuote(f.Evidence))
		}
		return Words(one.About) != "" && Words(one.About) == Words(f.Wrong)
	})
}

// firstQuote returns the quote of a contradiction without the one that it is against, see review.ForQuality.
func firstQuote(evidence string) string {
	first, _, _ := strings.Cut(evidence, `" against "`)
	return first
}

// Words makes texts equal that differ only in case, spaces and signs around words.
func Words(s string) string {
	out := []string{}
	for _, word := range strings.Fields(strings.ToLower(s)) {
		if word = strings.Trim(word, "\"'`.,;:!?()„“”‘’*"); word != "" {
			out = append(out, word)
		}
	}
	return strings.Join(out, " ")
}
