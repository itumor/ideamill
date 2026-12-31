package notes

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const cueTime = `(?:\d+:)?\d{1,2}:\d{2}(?:[.,]\d{1,3})?`

var (
	webVTTHeader = regexp.MustCompile(`^WEBVTT(?:\s|$)`)
	cueTiming    = regexp.MustCompile(`^\s*` + cueTime + `\s*-->\s*` + cueTime + `(?:\s.*)?$`)
	cueNumber    = regexp.MustCompile(`^\s*\d+\s*$`)
	cueComment   = regexp.MustCompile(`^NOTE(?:\s|$)`)

	voice = regexp.MustCompile(`(?i)<v(?:\.[^\s>]*)?\s+([^>]*)>|</v>`)
	// Only what WebVTT and SubRip know as a tag, so that "a < b" stays.
	tag = regexp.MustCompile(`(?i)</?(?:[biucsv]|ruby|rt|lang|font)(?:\.[^\s>]*)?>|<(?:lang|font)[.\s][^>]*>|<` + cueTime + `>|\{\\[^}]*\}`)

	entities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ", "&lrm;", "", "&rlm;", "")
)

func hasCue(lines []string) bool { return slices.ContainsFunc(lines, cueTiming.MatchString) }

func startsWithCue(lines []string) bool {
	return cueTiming.MatchString(lines[0]) || len(lines) > 1 && cueNumber.MatchString(lines[0]) && cueTiming.MatchString(lines[1])
}

// transcript returns one line for each turn. What stands before the first cue is the
// head of the file.
func transcript(lines []string, webVTT bool) []string {
	var t turns
	var cue []string
	inCue, comment := false, false
	for i, line := range lines {
		afterBlank := i == 0 || blank(lines[i-1])
		switch {
		case cueTiming.MatchString(line):
			t.addCue(cue)
			cue, inCue, comment = nil, true, false
		case blank(line):
			comment = false
		case i+1 < len(lines) && cueTiming.MatchString(lines[i+1]) && (cueNumber.MatchString(line) || webVTT && afterBlank):
			// the number or the name of the next cue
		case webVTT && afterBlank && cueComment.MatchString(line):
			comment = true
		case inCue && !comment:
			cue = append(cue, line)
		}
	}
	t.addCue(cue)
	return t.lines()
}

type turn struct{ speaker, text string }

type turns []turn

// add joins what one speaker says in a row. Without a name nobody knows whether the
// speaker is the same, so such a text gets its own line.
func (t *turns) add(speaker, text string) {
	text = tidy(text)
	if text == "" {
		return
	}
	if n := len(*t); n > 0 && speaker != "" && (*t)[n-1].speaker == speaker {
		(*t)[n-1].text += " " + text
		return
	}
	*t = append(*t, turn{speaker, text})
}

func (t *turns) addCue(lines []string) {
	text := strings.Join(lines, "\n")
	speaker, from := "", 0
	for _, at := range voice.FindAllStringSubmatchIndex(text, -1) {
		t.addPart(speaker, text[from:at[0]])
		speaker, from = "", at[1]
		if at[2] >= 0 {
			speaker = tidy(text[at[2]:at[3]])
		}
	}
	t.addPart(speaker, text[from:])
}

// addPart adds a part of a cue that has one voice, or none. Without a voice the text
// itself may name speakers, and a dash at the start of a line means another speaker.
func (t *turns) addPart(speaker, text string) {
	if speaker != "" {
		t.add(speaker, text)
		return
	}
	var said []string
	flush := func() {
		t.add(speaker, strings.Join(said, " "))
		speaker, said = "", nil
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(tag.ReplaceAllString(line, ""))
		name, rest := cutSpeaker(line)
		if name != "" {
			flush()
			speaker, line = tidy(name), rest
		} else if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "– ") {
			flush()
		}
		said = append(said, line)
	}
	flush()
}

func (t turns) lines() []string {
	out := make([]string, 0, len(t))
	for _, one := range t {
		if one.speaker != "" {
			one.text = one.speaker + ": " + one.text
		}
		out = append(out, one.text)
	}
	return out
}

// cutSpeaker splits "Name: text". A name has at most four words, does not start with a
// small letter and has no mark that belongs to a sentence.
func cutSpeaker(line string) (name, text string) {
	name, text, found := strings.Cut(line, ": ")
	first, _ := utf8.DecodeRuneInString(name)
	if !found || blank(text) || !unicode.IsLetter(first) || unicode.IsLower(first) ||
		len(strings.Fields(name)) > 4 || strings.ContainsAny(name, `:,;!?<>"`) {
		return "", line
	}
	return name, text
}

// tidy removes tags, reads entities and makes one line of the text.
func tidy(text string) string {
	return strings.Join(strings.Fields(entities.Replace(tag.ReplaceAllString(text, ""))), " ")
}
