package session

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
)

// Sources returns from with the number that counts now in place of each one that Followed replaces, and each number once.
// Without such a number it returns from itself.
func (s *Session) Sources(from []int) []int {
	if !slices.ContainsFunc(from, func(n int) bool { return s.newest(n) != n }) {
		return from
	}
	now := []int{}
	for _, n := range from {
		if n = s.newest(n); !slices.Contains(now, n) {
			now = append(now, n)
		}
	}
	return now
}

// FollowSpec returns the specification with the sources that count now, see Sources. It is for reading only: the stored
// requirements keep their numbers, and the spec_sha256 is the one of the stored specification.
func (s *Session) FollowSpec(spec plan.Spec) plan.Spec {
	spec.Requirements = slices.Clone(spec.Requirements)
	for i := range spec.Requirements {
		spec.Requirements[i].From = s.Sources(spec.Requirements[i].From)
	}
	return spec
}

// newest follows a number over all its steps. A circle, which only a broken file can have, ends where it began to repeat.
func (s *Session) newest(n int) int {
	seen := map[int]bool{}
	for !seen[n] {
		seen[n] = true
		next := number(s.Followed[idPrefix+strconv.Itoa(n)])
		if next == 0 {
			break
		}
		n = next
	}
	return n
}

// follow notes for each assumption in left, which has just gone, the decision that it became: the one with the same text,
// or the one into which an entry of replaced only rewords it.
func (s *Session) follow(left []string, replaced []Replacement) {
	followed := maps.Clone(s.Followed)
	if followed == nil {
		followed = map[string]string{}
	}
	decisions := slices.DeleteFunc(s.LiveStatements(), func(st Statement) bool { return st.Kind != KindDecision })
	become := func(id, text string) bool {
		i := slices.IndexFunc(decisions, func(st Statement) bool { return SameText(st.Text, text) })
		if i >= 0 {
			followed[id] = decisions[i].ID
		}
		return i >= 0
	}
	for _, id := range left {
		old := s.Statements[id]
		if old.Kind != KindAssumption || become(id, old.Text) {
			continue
		}
		for _, r := range replaced {
			if SameText(r.Old, old.Text) && onlyRewords(old.Text, r.New) && become(id, r.New) {
				break
			}
		}
	}
	s.Followed = followed
}

// whyMark stands between an assumption and its reason, as internal/interview writes them into one text.
const whyMark = " Why: "

// sameForm has the words that only give a verb another form. Those with the same value count as the same word.
var sameForm = map[string]string{
	"is": "be", "are": "be", "be": "be", "will": "be", "shall": "be",
	"ist": "ist", "sind": "ist", "wird": "wird", "werden": "wird",
}

// onlyRewords reports whether two texts say the same as far as Go can tell: they have the same words in the same order. Only
// the reason of an assumption, English articles, the form of "to be", capitals and the signs around a word may differ. An
// added or missing word can limit or widen what a sentence says, and another order can turn it round, so then it is false.
func onlyRewords(a, b string) bool {
	wordsA, wordsB := meaning(a), meaning(b)
	return len(wordsA) > 0 && slices.Equal(wordsA, wordsB)
}

// meaning returns the words of a text, in order, without what onlyRewords lets differ.
func meaning(text string) []string {
	text, _, _ = strings.Cut(text, whyMark)
	words := []string{}
	begins := true // the next word is the first of a sentence
	for _, field := range strings.Fields(strings.ReplaceAll(text, "’", "'")) {
		word := strings.TrimRight(strings.TrimLeft(field, `"'(„“”`), `"').,:;!“”`)
		first := begins
		begins = strings.ContainsAny(field[len(field)-1:], ".:!?")
		if word == "" || word == "a" || word == "an" || word == "the" || first && (word == "A" || word == "An" || word == "The") {
			continue // a capital inside a sentence can be a name, as in "group A"
		}
		word = strings.ToLower(word)
		if form, ok := sameForm[word]; ok {
			word = form
			if len(words) > 0 && words[len(words)-1] == form {
				continue // "will be" is one form
			}
		}
		words = append(words, word)
	}
	return words
}
