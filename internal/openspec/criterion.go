package openspec

import (
	"regexp"
	"strings"
)

var (
	// quoted is text whose commas and words do not belong to the sentence.
	quoted = regexp.MustCompile("`[^`]*`|\"[^\"]*\"|“[^”]*”|\\([^()]*\\)")

	comma       = regexp.MustCompile(`,\s+`)
	then        = regexp.MustCompile(`(?i)\s+then\s+`)
	leadingThen = regexp.MustCompile(`(?i)^then\s+`)
	sentences   = regexp.MustCompile(`[.!?;]\s|\?$`)

	given   = regexp.MustCompile(`(?i)^given\s+([^,]+),?\s+when\s+([^,]+),?\s+then\s+(.+)$`)
	leading = regexp.MustCompile(`(?i)^(?:when|whenever|if|as soon as|after)\s+`)
	inside  = regexp.MustCompile(`(?i),?\s+(?:when|whenever|if|as soon as)\s+`)

	// notCondition finds a result after which "when" or "if" starts no condition, as in "the
	// list shows when a plant got water", or not only a condition, as in "only if".
	notCondition = regexp.MustCompile(`(?i)\b(?:only|even|except|as|just|and|or|but|not|is|are|of|about|on|from|to|by|until|since|` +
		`says?|shows?|sees?|checks?|states?|displays?|records?|stores?|lists?|notes?|reports?|determines?|chooses?|` +
		`date|time|day|hour|moment)$|\b(?:tells?|asks?|knows?|decides?|whether|unless)\b|` +
		`\b(?:says?|shows?|lists?|displays?|states?)\s+(?:for|to|in|on|at)\b`)
)

// split takes a criterion, in one line, apart into its condition and its result. The words stay
// the same. It returns false for every sentence that it does not surely understand, because a
// wrong scenario is worse than none.
func split(s string) (when, result string, ok bool) {
	s = strings.TrimSpace(strings.TrimSuffix(s, "."))
	// The same length as s, so that places in it are places in s.
	m := quoted.ReplaceAllStringFunc(s, func(q string) string { return strings.Repeat("x", len(q)) })
	if sentences.MatchString(m) {
		return "", "", false
	}
	commas := comma.FindAllStringIndex(m, -1)
	thens := then.FindAllStringIndex(m, -1)

	if at := given.FindStringSubmatchIndex(m); at != nil {
		if len(thens) != 1 {
			return "", "", false
		}
		return checked(s[at[4]:at[5]]+", given "+s[at[2]:at[3]], s[at[6]:at[7]])
	}
	if start := leading.FindStringIndex(m); start != nil {
		from := start[1]
		switch {
		case len(commas) == 1 && commas[0][0] > from && !then.MatchString(m[:commas[0][0]]):
			result := s[commas[0][1]:]
			return checked(s[from:commas[0][0]], leadingThen.ReplaceAllString(result, ""))
		case len(commas) == 0 && len(thens) == 1 && thens[0][0] > from && !strings.HasSuffix(strings.ToLower(m[:thens[0][0]]), " and"):
			return checked(s[from:thens[0][0]], s[thens[0][1]:])
		}
		return "", "", false // several commas: nobody knows which one ends the condition
	}
	places := inside.FindAllStringIndex(m, -1)
	if len(places) != 1 {
		return "", "", false
	}
	before, after := m[:places[0][0]], m[places[0][1]:]
	if comma.MatchString(before) || comma.MatchString(after) || notCondition.MatchString(before) {
		return "", "", false
	}
	return checked(s[places[0][1]:], s[:places[0][0]])
}

// checked refuses parts of one word, such as "if possible", and "if and only if".
func checked(when, result string) (string, string, bool) {
	words := strings.Fields(when)
	if len(words) < 2 || strings.EqualFold(words[0], "and") || len(strings.Fields(result)) < 2 {
		return "", "", false
	}
	return when, result, true
}
