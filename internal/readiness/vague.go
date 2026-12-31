package readiness

import (
	"fmt"
	"regexp"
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

// vague returns why nobody can check the criterion with yes or no, or "" if it is clear.
// A number or an example makes every criterion clear.
func vague(criterion string) string {
	text := listMarker.ReplaceAllString(criterion, "")
	if hasNumber(text) || hasExample(text) {
		return ""
	}
	if n := len(words(text)); n < minWords {
		return fmt.Sprintf("fewer than %d words", minWords)
	}
	padded := pad(text)
	for _, term := range vagueTerms {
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
func hasExample(text string) bool {
	if codeText.MatchString(text) {
		return true
	}
	for _, quote := range quotedText.FindAllString(text, -1) {
		if saysMore(pad(quote)) {
			return true
		}
	}
	padded := pad(text)
	for _, marker := range exampleMarkers {
		if _, after, ok := strings.Cut(padded, " "+marker+" "); ok && saysMore(" "+after) {
			return true
		}
	}
	return false
}

// saysMore reports whether a word is left when the vague terms are taken out of a padded text.
func saysMore(padded string) bool {
	for _, term := range vagueTerms {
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
