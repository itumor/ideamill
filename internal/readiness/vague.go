package readiness

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// vagueTerms are words that two people check differently. They are written as words returns them, joined with
// one space; a longer term stands before a shorter one that it contains.
var vagueTerms = []string{
	"works well", "work well", "works fine", "work fine", "works great", "work great",
	"as expected", "as intended", "looks good", "look good", "good enough", "easy to use", "simple to use", "user friendly",
	"and so on", "etc",
	"fast", "faster", "quick", "quickly", "easy", "easily", "correctly", "properly",
	"nice", "nicely", "intuitive", "intuitively", "user-friendly", "robust", "reliable", "reliably",
	"smooth", "smoothly", "seamless", "seamlessly", "efficient", "efficiently", "performant",
	"appropriate", "appropriately", "reasonable", "reasonably",
}

// vagueSuccess are more words that say nothing in a success criterion. In a criterion of a ticket
// they cost no points, so they are not in vagueTerms.
var vagueSuccess = []string{
	"is successful", "a success", "better", "best", "good", "great",
	"improve", "improves", "improved", "improvement", "improvements",
	"easier", "simple", "simpler", "quicker", "nicer", "smoother", "optimal", "optimized", "modern",
	"happy", "happier", "satisfied",
}

// dayWords name a day or a month. "may" is mostly another word, so it needs one before it.
var dayWords = []string{
	"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
	"january", "february", "march", "april", "in may", "by may", "until may", "june", "july",
	"august", "september", "october", "november", "december",
}

// numberWords leaves out "one", which is mostly not a number: "this one is fast".
var numberWords = map[string]bool{
	"zero": true, "two": true, "three": true, "four": true, "five": true, "six": true, "seven": true,
	"eight": true, "nine": true, "ten": true, "hundred": true, "thousand": true,
}

// exampleMarkers stand before an example, written like vagueTerms.
var exampleMarkers = []string{"for example", "for instance", "such as", "e g"}

var (
	// listMarker is what a list puts before its item: "- ", "[ ] ", "1. ". Its number says nothing about the item.
	listMarker = regexp.MustCompile(`^\s*(?:[-*+]\s+)?(?:\[[ xX]\]\s+)?(?:\d+[.)]\s+)?`)
	codeText   = regexp.MustCompile("`[^`]*[^`\\s][^`]*`")
	quotedText = regexp.MustCompile(`"[^"]+"|“[^”]+”`)
)

// Vague is the rule by which a criterion of a ticket loses points: it returns why nobody can check it with yes or no, or
// "" if it is clear.
func Vague(criterion string) string { return vague(criterion) }

// vague returns why nobody can check the criterion with yes or no, or "" if it is clear.
// A number or an example makes every criterion clear.
func vague(criterion string) string { return vagueBy(criterion, vagueTerms) }

// NotMeasurable returns why nobody can tell whether a success criterion is met, or "" if it is
// fine. It needs a number, a date, an example or something that a person can observe. The words
// are English, and they are a net that cannot find everything: a sentence without a vague word
// counts as something to observe.
func NotMeasurable(criterion string) string {
	padded := pad(criterion)
	for _, day := range dayWords {
		if strings.Contains(padded, " "+day+" ") {
			return ""
		}
	}
	return vagueBy(criterion, slices.Concat(vagueTerms, vagueSuccess))
}

func vagueBy(criterion string, terms []string) string {
	text := listMarker.ReplaceAllString(criterion, "")
	if hasNumber(text) || hasExample(text, terms) {
		return ""
	}
	if n := len(words(text)); n < minWords {
		return fmt.Sprintf("fewer than %d words", minWords)
	}
	padded := pad(text)
	for _, term := range terms {
		if strings.Contains(padded, " "+term+" ") {
			return fmt.Sprintf("%q", term)
		}
	}
	return ""
}

func hasNumber(text string) bool {
	for _, word := range words(text) {
		if word[0] >= '0' && word[0] <= '9' || numberWords[word] {
			return true
		}
	}
	return false
}

// hasExample looks for code, a quotation, or words after "such as" and the like.
// Vague words are no example: `it is "fast"`.
func hasExample(text string, terms []string) bool {
	if codeText.MatchString(text) {
		return true
	}
	for _, quote := range quotedText.FindAllString(text, -1) {
		if saysMore(pad(quote), terms) {
			return true
		}
	}
	padded := pad(text)
	for _, marker := range exampleMarkers {
		if _, after, ok := strings.Cut(padded, " "+marker+" "); ok && saysMore(" "+after, terms) {
			return true
		}
	}
	return false
}

// saysMore reports whether a word is left when the terms are taken out of a padded text.
func saysMore(padded string, terms []string) bool {
	for _, term := range terms {
		padded = strings.ReplaceAll(padded, " "+term+" ", " ")
	}
	return strings.TrimSpace(padded) != ""
}

// pad joins the words with one space and puts one at both ends, so that " term " finds whole words only.
func pad(text string) string {
	return " " + strings.Join(words(text), " ") + " "
}

// words returns the words in small letters without punctuation. Hyphens inside a word stay.
func words(text string) []string {
	var found []string
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '-' && r != '\'' && r != '’'
	}) {
		if word = strings.Trim(word, "-'’"); word != "" {
			found = append(found, word)
		}
	}
	return found
}
