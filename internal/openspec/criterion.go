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

	// A "when" or "if" in the middle starts a condition only if the words before it are complete
	// without it. In "a person can set when the mail is sent" it starts the object of the verb.
	// Any verb can do that, so these rules know what is complete, not what is incomplete.

	// happens is a short subject with a verb that takes no object, as in "no job starts".
	happens = regexp.MustCompile(`(?i)^(?:(?:an?|the|no|every|each)\s+(?:[\w-]+\s+)?)?[\w-]+\s+(?:` +
		`(?:(?:must|shall|will|does|do|can)\s+(?:not\s+)?)?(?:starts?|stops?|ends?|opens?|closes?|appears?|disappears?|grows?|shrinks?|fails?|(?:go|goes)\s+out)|` +
		`(?:is|are|(?:must|shall|will)\s+(?:not\s+)?be)\s+(?:not\s+)?(?:empty|visible|hidden|enabled|disabled|refused|rejected|sent|created|added|removed|deleted|closed))$`)

	// object is a sentence that ends with a verb and its whole object, as in "the page shows an
	// error": the word before the article, the article and the noun.
	object = regexp.MustCompile(`(?i)(?:^|\s)([\w-]+)\s+(an?|the|no)\s+(?:(?:empty|new|short|clear|second)\s+)?([\w-]+)$`)

	// noVerb are words before an article that are no verb with an object: the object of an
	// earlier verb can still be missing, as in "a person can set in the app when it starts".
	noVerb = regexp.MustCompile(`(?i)^(?:about|above|across|after|against|along|among|around|as|at|before|behind|below|beside|besides|between|beyond|by|despite|` +
		`during|except|for|from|in|inside|into|like|near|of|off|on|onto|out|outside|over|per|since|through|throughout|to|toward|towards|under|until|up|` +
		`upon|via|with|within|without|and|or|but|nor|than|then|not|also|even|just|only|so|is|are|was|were|be|been|being|\w+ing)$`)

	// timeNoun are nouns that "when" or "if" can describe, as in "the date when it was made".
	timeNoun = regexp.MustCompile(`(?i)^(?:dates?|times?|days?|hours?|minutes?|seconds?|weeks?|weekends?|months?|years?|moments?|slots?|periods?|phases?|` +
		`seasons?|mornings?|afternoons?|evenings?|nights?|occasions?|cases?|situations?|points?|stages?|states?|intervals?|deadlines?|schedules?|questions?)$`)

	// toSomebody are verbs with two objects, as in "the page shows the person when it starts".
	toSomebody = regexp.MustCompile(`(?i)^(?:show|teach|tell|ask|inform|notify|remind|advise|warn|email|mail|text|message|give|send)(?:s|es)?$`)
	somebody   = regexp.MustCompile(`(?i)^(?:person|people|users?|readers?|visitors?|admins?|administrators?|members?|owners?|customers?|clients?|teams?|groups?|\w+(?:er|or|ee|ist)s?)$`)
	// thing are nouns that only end like one of somebody.
	thing = regexp.MustCompile(`(?i)^(?:errors?|lists?|numbers?|banners?|headers?|footers?|spinners?|placeholders?|folders?|reminders?)$`)

	// unclear are words that begin a part of their own or change what the condition means, as in
	// "only if". Verbs of asking and telling often come with an indirect question.
	unclear = regexp.MustCompile(`(?i)\b(?:only|even|except|whether|unless|that|which|who|whose|what|how|why|where|tells?|asks?|knows?|decides?|determines?|chooses?)\b`)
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
	if comma.MatchString(before) || comma.MatchString(after) || !complete(before) {
		return "", "", false
	}
	return checked(s[places[0][1]:], s[:places[0][0]])
}

// complete reports whether s surely is a whole result, so that a "when" after it can only start
// a condition.
func complete(s string) bool {
	if unclear.MatchString(s) {
		return false
	}
	if happens.MatchString(s) {
		return true
	}
	at := object.FindStringSubmatch(s)
	if at == nil {
		return false
	}
	verb, article, noun := at[1], at[2], at[3]
	if noVerb.MatchString(verb) || timeNoun.MatchString(noun) {
		return false
	}
	if toSomebody.MatchString(verb) {
		return !strings.EqualFold(article, "the") && (thing.MatchString(noun) || !somebody.MatchString(noun))
	}
	return true
}

// checked refuses parts of one word, such as "if possible", and "if and only if".
func checked(when, result string) (string, string, bool) {
	words := strings.Fields(when)
	if len(words) < 2 || strings.EqualFold(words[0], "and") || len(strings.Fields(result)) < 2 {
		return "", "", false
	}
	return when, result, true
}
