package openspec

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
)

// oneLine joins all lines and removes characters that cannot be seen and that change how others are shown.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	return strings.Join(strings.Fields(s), " ")
}

var (
	// tag finds where HTML can start. "a < b" stays as it is.
	tag = regexp.MustCompile(`<([A-Za-z/!?])`)
	// startsBlock finds what is Markdown only at the start of a line: headings, lists, quotes, rules and code.
	startsBlock = regexp.MustCompile("^([0-9]*)([.)]|```)|^([-+*_=#>~|])")
)

// inline makes the text of a model harmless behind words of our own.
func inline(s string) string { return tag.ReplaceAllString(oneLine(s), "&lt;$1") }

// block does the same for a text that starts a line or a list item.
func block(s string) string { return startsBlock.ReplaceAllString(inline(s), `$1\$2$3`) }

func blocks(items []string) []string {
	var out []string
	for _, item := range items {
		if item = block(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// prefixed puts words of our own before each item that is not blank.
func prefixed(prefix string, items []string) []string {
	var out []string
	for _, item := range items {
		if item = inline(item); item != "" {
			out = append(out, prefix+item)
		}
	}
	return out
}

// joined returns "a: b", or the one that is not blank.
func joined(a, b string) string {
	a, b = oneLine(a), oneLine(b)
	if a == "" || b == "" {
		return a + b
	}
	return a + ": " + b
}

// first returns the first text that is not empty.
func first(texts ...string) string {
	for _, text := range texts {
		if text != "" {
			return text
		}
	}
	return ""
}

// length counts characters as OpenSpec does, which is a program in JavaScript.
func length(s string) int { return len(utf16.Encode([]rune(s))) }
