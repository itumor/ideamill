package jira

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

// MaxText is how many characters Jira accepts in a description. It counts like UTF-16.
const MaxText = 32767

// Length returns the length of a text in Jira: that of the wiki markup, which is the longer of the two kinds.
func Length(body string) int {
	text, _ := splitMark(body)
	return len(utf16.Encode([]rune(wikiOf(parse(text)))))
}

// Ref is how a text names an issue, such as SHOP-12.
func Ref(repo string, number int) string {
	return fmt.Sprintf("%s-%d", issue.JiraKey(repo), number)
}

// The texts that come in are the Markdown that package tracker writes: headings, paragraphs, flat lists, code,
// escapes and three HTML entities. Everything else in it is plain text.

type blockKind int

const (
	paragraph blockKind = iota
	heading
	list
	codeBlock
)

type block struct {
	kind  blockKind
	level int      // of a heading
	lines [][]span // one for each item of a list, otherwise one
	code  string
}

type span struct {
	text string
	code bool
}

// splitMark takes the hidden last line from a body.
func splitMark(body string) (text, mark string) {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	at := strings.LastIndex(body, "\n") + 1
	if last := body[at:]; strings.HasPrefix(last, "<!--") && strings.HasSuffix(last, "-->") {
		return strings.TrimSpace(body[:at]), last
	}
	return body, ""
}

var (
	headingLine = regexp.MustCompile(`^(#{1,6}) +(.+)$`)
	itemLine    = regexp.MustCompile(`^[-*] +(?:\[[ xX]\] +)?(.+)$`)
)

func parse(text string) []block {
	var blocks []block
	open := false // the last block goes on with the next line
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			open = false
			continue
		}
		if strings.HasPrefix(line, "```") {
			var code []string
			for i++; i < len(lines) && strings.TrimSpace(lines[i]) != "```"; i++ {
				code = append(code, lines[i])
			}
			blocks, open = append(blocks, block{kind: codeBlock, code: strings.Join(code, "\n")}), false
			continue
		}
		if m := headingLine.FindStringSubmatch(line); m != nil {
			blocks, open = append(blocks, block{kind: heading, level: len(m[1]), lines: [][]span{spans(m[2])}}), false
			continue
		}
		kind := paragraph
		if m := itemLine.FindStringSubmatch(line); m != nil {
			kind, line = list, m[1]
		}
		if !open || blocks[len(blocks)-1].kind != kind {
			blocks, open = append(blocks, block{kind: kind}), true
		}
		last := &blocks[len(blocks)-1]
		if kind == paragraph && len(last.lines) > 0 {
			last.lines[0] = append(append(last.lines[0], span{text: " "}), spans(line)...)
			continue
		}
		last.lines = append(last.lines, spans(line))
	}
	return blocks
}

var entities = map[string]string{"&amp;": "&", "&lt;": "<", "&gt;": ">"}

const signs = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~" // that a backslash can escape

// spans takes the escapes out of a line and finds its code.
func spans(line string) []span {
	var out []span
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			out = append(out, span{text: plain.String()})
			plain.Reset()
		}
	}
next:
	for line != "" {
		switch {
		case line[0] == '\\' && len(line) > 1 && strings.IndexByte(signs, line[1]) >= 0:
			plain.WriteByte(line[1])
			line = line[2:]
			continue
		case line[0] == '&':
			for entity, sign := range entities {
				if rest, ok := strings.CutPrefix(line, entity); ok {
					plain.WriteString(sign)
					line = rest
					continue next
				}
			}
		case line[0] == '`':
			if end := strings.IndexByte(line[1:], '`'); end > 0 {
				flush()
				out = append(out, span{text: line[1 : end+1], code: true})
				line = line[end+2:]
				continue
			}
		}
		plain.WriteByte(line[0])
		line = line[1:]
	}
	flush()
	return out
}

// Wiki markup, for Data Center.

func wikiOf(blocks []block) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		switch b.kind {
		case heading:
			parts = append(parts, fmt.Sprintf("h%d. %s", b.level, wikiLine(b.lines[0])))
		case list:
			items := make([]string, 0, len(b.lines))
			for _, line := range b.lines {
				items = append(items, "* "+wikiLine(line))
			}
			parts = append(parts, strings.Join(items, "\n"))
		case codeBlock:
			// Nothing can be escaped in there. A character that nobody sees keeps the text from ending the block.
			parts = append(parts, "{code}\n"+strings.ReplaceAll(b.code, "{code", "{\u200bcode")+"\n{code}")
		default:
			parts = append(parts, wikiLine(b.lines[0]))
		}
	}
	return strings.Join(parts, "\n\n")
}

func wikiLine(line []span) string {
	var b strings.Builder
	for i, s := range line {
		if s.code {
			b.WriteString("{{" + wikiEscape(s.text, false) + "}}")
		} else {
			b.WriteString(wikiEscape(s.text, i == 0))
		}
	}
	return b.String()
}

var (
	// An address is left as it is, because a backslash would become a part of it. It ends before a sign of the sentence.
	wikiAddress = regexp.MustCompile(`https?://[A-Za-z0-9./?=&%#:_-]*[A-Za-z0-9/]`)
	// wikiStart finds what means something only where a block begins: h1. and bq.
	wikiStart = regexp.MustCompile(`^(h[1-6]|bq)\.`)
	// wikiEntity finds what Jira would show as another sign.
	wikiEntity = regexp.MustCompile(`^&#?[A-Za-z0-9]+;`)
)

// wikiEscape returns wiki markup that shows the text as it is. first says that the text begins a block.
func wikiEscape(s string, first bool) string {
	var b strings.Builder
	if first {
		if m := wikiStart.FindStringSubmatch(s); m != nil {
			b.WriteString(m[1] + `\.`)
			s = s[len(m[0]):]
		}
	}
	at := 0
	for _, found := range wikiAddress.FindAllStringIndex(s, -1) {
		wikiSigns(&b, s, at, found[0])
		b.WriteString(s[found[0]:found[1]])
		at = found[1]
	}
	wikiSigns(&b, s, at, len(s))
	return b.String()
}

func wikiSigns(b *strings.Builder, s string, from, to int) {
	near := func(i int) byte { // 0 outside of the text
		if i < 0 || i >= len(s) {
			return 0
		}
		return s[i]
	}
	for i := from; i < to; i++ {
		c, escape := s[i], false
		switch c {
		case '\\':
			b.WriteString("&#92;") // two backslashes would break the line
			continue
		case '&':
			if wikiEntity.MatchString(s[i:]) {
				b.WriteString("&amp;")
				continue
			}
		case '*', '+', '^', '~', '{', '}', '[', ']', '(', ')', '|', '!', '#':
			escape = true
		case '-', '_': // harmless inside of a word
			escape = !isWord(near(i-1)) || !isWord(near(i+1))
		case '?': // ??quote??
			escape = near(i-1) == '?' || near(i+1) == '?'
		case ':', ';': // :D and its like become pictures
			escape = strings.IndexByte("DPp", near(i+1)) >= 0 && near(i+1) != 0
		}
		if escape {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
}

func isWord(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// The Atlassian Document Format, for Cloud.

type node map[string]any

func adfOf(blocks []block) node {
	content := []any{}
	for _, b := range blocks {
		switch b.kind {
		case heading:
			content = append(content, node{"type": "heading", "attrs": node{"level": b.level}, "content": adfLine(b.lines[0])})
		case list:
			items := []any{}
			for _, line := range b.lines {
				items = append(items, node{"type": "listItem", "content": []any{node{"type": "paragraph", "content": adfLine(line)}}})
			}
			content = append(content, node{"type": "bulletList", "content": items})
		case codeBlock:
			n := node{"type": "codeBlock"}
			if b.code != "" { // an empty text is refused
				n["content"] = []any{node{"type": "text", "text": b.code}}
			}
			content = append(content, n)
		default:
			content = append(content, node{"type": "paragraph", "content": adfLine(b.lines[0])})
		}
	}
	return node{"type": "doc", "version": 1, "content": content}
}

func adfLine(line []span) []any {
	out := []any{}
	for _, s := range line {
		n := node{"type": "text", "text": s.text}
		if s.code {
			n["marks"] = []any{node{"type": "code"}}
		}
		out = append(out, n)
	}
	return out
}

// What Jira gives back.

// samePart returns a description so that two that look the same are equal. Jira can add ids to the parts of
// ADF and change line endings. A description that is missing is empty.
func samePart(description json.RawMessage) string {
	var value any
	if err := json.Unmarshal(description, &value); err != nil || value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return sameWiki(text)
	}
	out, err := json.Marshal(sameNode(value))
	if err != nil {
		return ""
	}
	if string(out) == `{"type":"doc"}` {
		return ""
	}
	return string(out)
}

func sameWiki(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func sameNode(value any) any {
	in, ok := value.(map[string]any)
	if !ok {
		return value
	}
	out := map[string]any{}
	for _, name := range []string{"type", "text"} {
		if v, ok := in[name]; ok {
			out[name] = v
		}
	}
	if attrs, ok := in["attrs"].(map[string]any); ok {
		attrs = maps.Clone(attrs)
		maps.DeleteFunc(attrs, func(name string, v any) bool { return name == "localId" || v == nil })
		if len(attrs) > 0 {
			out["attrs"] = attrs
		}
	}
	if marks, ok := in["marks"].([]any); ok && len(marks) > 0 {
		same := []any{}
		for _, mark := range marks {
			same = append(same, sameNode(mark))
		}
		slices.SortFunc(same, func(a, b any) int { return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
		out["marks"] = same
	}
	content, _ := in["content"].([]any)
	var parts []any
	for _, part := range content {
		next := sameNode(part)
		// Two texts beside each other that look the same are one.
		if n, ok := next.(map[string]any); ok && len(parts) > 0 && n["type"] == "text" {
			last, ok := parts[len(parts)-1].(map[string]any)
			if ok && last["type"] == "text" && fmt.Sprint(last["marks"]) == fmt.Sprint(n["marks"]) {
				last["text"] = fmt.Sprint(last["text"]) + fmt.Sprint(n["text"])
				continue
			}
		}
		parts = append(parts, next)
	}
	if len(parts) > 0 {
		out["content"] = parts
	}
	return out
}

var (
	wikiHeading = regexp.MustCompile(`(?m)^h([1-6])\. +`)
	wikiEscaped = regexp.MustCompile(`\\([!-/:-@\[-` + "`" + `{-~])`)
)

// plainText returns the words of a description for the search for doubles. Headings are those of Markdown.
func plainText(description json.RawMessage) string {
	var value any
	if err := json.Unmarshal(description, &value); err != nil {
		return ""
	}
	if text, ok := value.(string); ok {
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = wikiHeading.ReplaceAllStringFunc(text, func(m string) string { return strings.Repeat("#", int(m[1]-'0')) + " " })
		return strings.TrimSpace(wikiEscaped.ReplaceAllString(text, "$1"))
	}
	var b strings.Builder
	words(&b, value)
	return strings.TrimSpace(b.String())
}

func words(b *strings.Builder, value any) {
	n, ok := value.(map[string]any)
	if !ok {
		return
	}
	switch n["type"] {
	case "text":
		text, _ := n["text"].(string)
		b.WriteString(text)
		return
	case "hardBreak":
		b.WriteString("\n")
		return
	case "heading":
		b.WriteString("## ")
	}
	content, _ := n["content"].([]any)
	for _, part := range content {
		words(b, part)
	}
	switch n["type"] {
	case "paragraph", "heading", "codeBlock":
		b.WriteString("\n")
	}
}
