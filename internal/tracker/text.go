package tracker

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/itumor/ideamill/internal/plan"
)

const (
	maxTitle = 256   // characters that GitHub accepts in a title
	maxBody  = 65536 // characters that GitHub accepts in a body

	// zeroWidth is a space that nobody sees. GitHub finds mentions and references in the finished
	// HTML, where an escape with a backslash is gone already. So the text itself has to be broken.
	zeroWidth = "\u200b"
)

// markerPrefix begins the hidden last line of every issue of a session.
func markerPrefix(sessionID string) string { return "<!-- ideamill:" + sessionID + ":" }

func marker(sessionID, key string) string { return markerPrefix(sessionID) + key + " -->" }

// markedKey returns the key in the hidden last line of a body, or "" if the body does not end with a line of this session.
func markedKey(sessionID, body string) string {
	body = strings.TrimSpace(body)
	last := strings.TrimSpace(body[strings.LastIndexAny(body, "\r\n")+1:])
	rest, ok := strings.CutPrefix(last, markerPrefix(sessionID))
	key, closed := strings.CutSuffix(rest, " -->")
	if !ok || !closed || !goodKey.MatchString(key) {
		return ""
	}
	return key
}

// textHash identifies a title with its body. GitHub's page changes the line endings of a text that a person saves.
func textHash(title, body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	sum := sha256.Sum256([]byte(title + "\x00" + body))
	return hex.EncodeToString(sum[:])
}

// epicBody is the text of an epic.
func epicBody(sessionID string, e plan.Epic, milestones []plan.Milestone) string {
	var b strings.Builder
	paragraph(&b, "Goal", e.Goal)
	for _, m := range milestones {
		if m.Key == e.Milestone {
			paragraph(&b, "Milestone", strings.TrimSuffix(m.Title+": "+m.Goal, ": "))
			break
		}
	}
	b.WriteString(marker(sessionID, e.Key))
	return b.String()
}

// ticketBody is the text of a ticket. waits are the references to the tickets that must be done first, and like
// those to old issues that a person linked it to. Both are written by us.
func ticketBody(sessionID string, t plan.Ticket, waits, assumptions []string, like ...string) string {
	var b strings.Builder
	paragraph(&b, "Goal", t.Goal)
	list(&b, "What to build", "- ", clean(t.Build))
	list(&b, "Done when", "- [ ] ", clean(t.Acceptance))
	list(&b, "Tests", "- ", clean(t.Tests))
	list(&b, "Not in this ticket", "- ", clean(t.NotIn))
	list(&b, "Waits for", "- ", waits)
	list(&b, "Looks like", "- ", like)
	list(&b, "Assumptions", "- ", clean(assumptions))
	b.WriteString(marker(sessionID, t.Key))
	return b.String()
}

func paragraph(b *strings.Builder, heading, text string) {
	if text = markdown(text); text != "" {
		fmt.Fprintf(b, "## %s\n\n%s\n\n", heading, text)
	}
}

// list writes nothing without items. The items are harmless already.
func list(b *strings.Builder, heading, bullet string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "## %s\n\n", heading)
	for _, item := range items {
		b.WriteString(bullet + item + "\n")
	}
	b.WriteString("\n")
}

func clean(items []string) []string {
	var out []string
	for _, item := range items {
		if item = markdown(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// title makes a title of GitHub from the text of a model. Titles are not Markdown, so escapes would be seen.
func title(s string) string {
	s = defuse(oneLine(s))
	if runes := []rune(s); len(runes) > maxTitle {
		s = strings.TrimSpace(string(runes[:maxTitle-1])) + "…"
	}
	return s
}

var (
	// startsBlock finds what is Markdown only at the start of a line: headings, lists and rules.
	startsBlock = regexp.MustCompile(`^([0-9]*)([-+=#.)])`)
	escapes     = strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;", // no HTML, also not in the raw text
		`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "~", `\~`, "|", `\|`, "[", `\[`, "]", `\]`,
	)
)

// markdown makes one line that shows the text of a model as it is, wherever it stands in a body.
func markdown(s string) string {
	s = escapes.Replace(defuse(oneLine(s)))
	return startsBlock.ReplaceAllString(s, `$1\$2`)
}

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

// reference finds what GitHub turns into a link to an issue. Without a reference "fixes" and its like close nothing.
var reference = regexp.MustCompile(`(?i)(#|\bGH-|/(?:issues|pull|pulls|discussions)/)([0-9])`)

// defuse breaks mentions and references, and looks the same.
func defuse(s string) string {
	s = strings.ReplaceAll(s, "@", "@"+zeroWidth)
	s = reference.ReplaceAllString(s, "${1}"+zeroWidth+"${2}")
	return strings.TrimSuffix(s, zeroWidth)
}
