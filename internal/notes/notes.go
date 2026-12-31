// Package notes turns a file with notes or the transcript of a meeting into plain text.
package notes

import (
	"errors"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// Reasons why Read refuses its input.
var (
	ErrEnding  = errors.New("the ending of the name is not .txt, .md, .vtt or .srt")
	ErrNotText = errors.New("the content is not text")
	ErrEmpty   = errors.New("there is no text")
)

// Read returns the text in data without time stamps, cue numbers and tags. Of name only
// the ending counts; an empty name means text that somebody pasted. A transcript has one
// line for each turn, "Name: text" where the speaker is known.
func Read(name string, data []byte) (string, error) {
	ending := strings.ToLower(path.Ext(name))
	switch {
	case name == "", ending == ".txt", ending == ".md", ending == ".vtt", ending == ".srt":
	default:
		return "", ErrEnding
	}
	text := decode(data)
	if strings.ContainsRune(text, 0) {
		return "", ErrNotText
	}
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), "\n")

	first := 0
	for first < len(lines)-1 && blank(lines[first]) {
		first++
	}
	lines = lines[first:]
	webVTT := webVTTHeader.MatchString(lines[0])
	var out []string
	if webVTT || startsWithCue(lines) || (ending == ".vtt" || ending == ".srt") && hasCue(lines) {
		out = transcript(lines, webVTT || ending == ".vtt")
	} else {
		out = plainLines(lines)
	}
	text = strings.TrimSpace(strings.Join(out, "\n"))
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) }) {
		return "", ErrEmpty
	}
	return text, nil
}

const clock = `\d{1,3}:\d{2}:\d{2}(?:[.,]\d{1,3})?`

var (
	bracketStamp = regexp.MustCompile(`^\s*(?:\[` + clock + `(?:\s*-->\s*` + clock + `)?\]|\(` + clock + `\))\s*`)
	bareStamp    = regexp.MustCompile(`^\s*` + clock + `\s*(?:-\s+)?`)
)

// plainLines removes the time stamps with seconds that some programs write before each
// line. Every other time is part of what somebody wrote, such as "9:00 daily reminder".
// A time without brackets goes only if a speaker or nothing follows, for the same reason.
func plainLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		rest := line
		if at := bracketStamp.FindStringIndex(line); at != nil {
			rest = line[at[1]:]
		} else if at := bareStamp.FindStringIndex(line); at != nil {
			if name, _ := cutSpeaker(line[at[1]:]); name != "" || at[1] == len(line) {
				rest = line[at[1]:]
			}
		}
		if rest == "" && line != "" {
			continue
		}
		out = append(out, strings.TrimRightFunc(rest, unicode.IsSpace))
	}
	return out
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }
