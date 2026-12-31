package tracker

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/tracker/issue"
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

// textHash identifies a title with its body.
func textHash(title, body string) string { return issue.TextHash(title, body) }

// hashOf is the textHash of an issue. Jira returns another text than the one that was sent, so its client
// recognises it and says so.
func hashOf(i issue.Issue) string {
	if i.Hash != "" {
		return i.Hash
	}
	return textHash(i.Title, i.Body)
}

// keyOf returns the key in the hidden line of an issue, or "".
func keyOf(sessionID string, i issue.Issue) string {
	if i.Hash != "" { // the line is beside the text, and one in the text is not hidden
		return markedKey(sessionID, i.Mark)
	}
	return markedKey(sessionID, i.Body)
}

// epicBody is the text of an epic.
func (k *kind) epicBody(sessionID string, e plan.Epic, milestones []plan.Milestone) string {
	return k.epicStart(e, milestones) + marker(sessionID, e.Key)
}

// epicStart is what every epic begins with.
func (k *kind) epicStart(e plan.Epic, milestones []plan.Milestone) string {
	var b strings.Builder
	k.paragraph(&b, "Goal", e.Goal)
	for _, m := range milestones {
		if m.Key == e.Milestone {
			k.paragraph(&b, "Milestone", strings.TrimSuffix(m.Title+": "+m.Goal, ": "))
			break
		}
	}
	return b.String()
}

// ticketBody is the text of a ticket. waits are the references to the tickets that must be done first, and like
// those to old issues that a person linked it to. Both are written by us.
func (k *kind) ticketBody(sessionID string, t plan.Ticket, waits, assumptions []string, like ...string) string {
	var b strings.Builder
	k.paragraph(&b, "Goal", t.Goal)
	list(&b, "What to build", "- ", k.clean(t.Build))
	list(&b, "Done when", "- [ ] ", k.clean(t.Acceptance))
	list(&b, "Tests", "- ", k.clean(t.Tests))
	list(&b, "Not in this ticket", "- ", k.clean(t.NotIn))
	list(&b, "Waits for", "- ", waits)
	list(&b, "Looks like", "- ", like)
	list(&b, "Assumptions", "- ", k.clean(assumptions))
	b.WriteString(marker(sessionID, t.Key))
	return b.String()
}

func (k *kind) paragraph(b *strings.Builder, heading, text string) {
	if text = k.markdown(text); text != "" {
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

func (k *kind) clean(items []string) []string {
	var out []string
	for _, item := range items {
		if item = k.markdown(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// title makes a title from the text of a model. Titles are not Markdown, so escapes would be seen.
func (k *kind) title(s string) string {
	s = k.defuse(oneLine(s))
	if runes := []rune(s); len(runes) > k.maxTitle {
		s = strings.TrimSpace(string(runes[:k.maxTitle-1])) + "…"
	}
	return s
}

var (
	// startsBlock finds what is Markdown only at the start of a line: headings, lists and rules.
	startsBlock = regexp.MustCompile(`^([0-9]*)([-+=#.)])`)
	escaped     = []string{
		"&", "&amp;", "<", "&lt;", ">", "&gt;", // no HTML, also not in the raw text
		`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "~", `\~`, "|", `\|`, "[", `\[`, "]", `\]`,
	}
)

// codeSpan finds `code` in the text of a model.
var codeSpan = regexp.MustCompile("`[^`]+`")

// markdown makes one line that shows the text of a model as it is, wherever it stands in a body.
func (k *kind) markdown(s string) string {
	s = k.defuse(oneLine(s))
	if k.code {
		var b strings.Builder
		at := 0
		for _, span := range codeSpan.FindAllStringIndex(s, -1) {
			b.WriteString(k.escapes.Replace(s[at:span[0]]) + s[span[0]:span[1]])
			at = span[1]
		}
		s = b.String() + k.escapes.Replace(s[at:])
	} else {
		s = k.escapes.Replace(s)
	}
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

var (
	// addressGitLab finds the end of the address of an issue and its like, from which GitLab makes a reference.
	addressGitLab = regexp.MustCompile(`(?i)(/(?:issues|work_items|merge_requests|epics|milestones|snippets)/)([0-9])`)
	// signlessGitLab finds the other references that have no sign: GL-1, [issue:1] and the /-/ of newer addresses.
	signlessGitLab = regexp.MustCompile(`(?i)(\bGL-|\[|/-)([0-9]|[a-z_]+:|/)`)
)

// signsGitLab begin a mention or a reference: @name, #issue, !merge request, &epic, ~label, %milestone and $snippet.
const signsGitLab = "@#!&~%$"

// defuseGitLab breaks mentions, references and quick actions, and looks the same. A line that begins with / is
// a command to GitLab, such as /close. Names can follow a sign as well as numbers, so every sign is broken.
func defuseGitLab(s string) string {
	s = addressGitLab.ReplaceAllString(s, "${1}"+zeroWidth+"${2}")
	s = signlessGitLab.ReplaceAllString(s, "${1}"+zeroWidth+"${2}")
	var b strings.Builder
	if strings.HasPrefix(s, "/") {
		b.WriteString(zeroWidth)
	}
	broken := false // the last character was a sign
	for _, r := range s {
		if broken && r != ' ' && !strings.ContainsRune(zeroWidth, r) {
			b.WriteString(zeroWidth)
		}
		b.WriteRune(r)
		broken = strings.ContainsRune(signsGitLab, r)
	}
	return b.String()
}

// The texts of GitHub, for which the release and the tests ask by these names.

func title(s string) string    { return gitHub.title(s) }
func markdown(s string) string { return gitHub.markdown(s) }

func epicBody(sessionID string, e plan.Epic, milestones []plan.Milestone) string {
	return gitHub.epicBody(sessionID, e, milestones)
}

func ticketBody(sessionID string, t plan.Ticket, waits, assumptions []string, like ...string) string {
	return gitHub.ticketBody(sessionID, t, waits, assumptions, like...)
}
