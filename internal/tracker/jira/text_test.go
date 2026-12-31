package jira

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/tracker/jira/jiratest"
)

const noWidth = "\u200b"

// short writes a document so that a person can compare it.
func short(n any) string {
	m := n.(map[string]any)
	name, _ := m["type"].(string)
	if text, ok := m["text"].(string); ok {
		if marks, ok := m["marks"].([]any); ok {
			return marks[0].(map[string]any)["type"].(string) + "'" + text + "'"
		}
		return "'" + text + "'"
	}
	if attrs, ok := m["attrs"].(map[string]any); ok {
		name += string(rune('0' + int(attrs["level"].(float64))))
	}
	var parts []string
	content, _ := m["content"].([]any)
	for _, part := range content {
		parts = append(parts, short(part))
	}
	return name + "(" + strings.Join(parts, " ") + ")"
}

func TestText(t *testing.T) {
	type sample struct{ in, cloud, wiki string }
	samples := map[string][]sample{
		"lists": {
			{"## What to build\n\n- one\n- two\n\n## Done when\n\n- [ ] three\n\n<!-- ideamill:1:a -->",
				"doc(heading2('What to build') bulletList(listItem(paragraph('one')) listItem(paragraph('two'))) heading2('Done when') bulletList(listItem(paragraph('three'))))",
				"h2. What to build\n\n* one\n* two\n\nh2. Done when\n\n* three"},
			{"- \\- no list in a list\n- \\# nor this", "doc(bulletList(listItem(paragraph('- no list in a list')) listItem(paragraph('# nor this'))))",
				"* \\- no list in a list\n* \\# nor this"},
			{"1\\. a line\nand its end", "doc(paragraph('1. a line' ' ' 'and its end'))", "1. a line and its end"},
			{"- SHOP-12", "doc(bulletList(listItem(paragraph('SHOP-12'))))", "* SHOP-12"},
			{"", "doc()", ""},
		},
		"code": {
			{"run `go test ./...` now", "doc(paragraph('run ' code'go test ./...' ' now'))", "run {{go test ./...}} now"},
			{"- `a_b*c*{d}`", "doc(bulletList(listItem(paragraph(code'a_b*c*{d}'))))", `* {{a_b\*c\*\{d\}}}`},
			{"`<b>&amp;`", "doc(paragraph(code'<b>&amp;'))", "{{<b>&amp;amp;}}"},
			{"no \\`code\\` and `one", "doc(paragraph('no `code` and `one'))", "no `code` and `one"},
			{"```\nif a {\n  *b*\n}\n```\nafter", "doc(codeBlock('if a {\n  *b*\n}') paragraph('after'))", "{code}\nif a {\n  *b*\n}\n{code}\n\nafter"},
			{"```\n{code}h1. x\n```", "doc(codeBlock('{code}h1. x'))", "{code}\n{" + noWidth + "code}h1. x\n{code}"},
		},
		"signs": {
			{`\*bold\* \_it\_ \-del\- +ins+ ^up^ \~down\~`, "doc(paragraph('*bold* _it_ -del- +ins+ ^up^ ~down~'))", `\*bold\* \_it\_ \-del\- \+ins\+ \^up\^ \~down\~`},
			{`snake\_case and in-memory`, "doc(paragraph('snake_case and in-memory'))", "snake_case and in-memory"},
			{`\[\~admin\] \[a\|https://x.example\] !pic.png!`, "doc(paragraph('[~admin] [a|https://x.example] !pic.png!'))", `\[\~admin\] \[a\|https://x.example\] \!pic.png\!`},
			{`{color:red}x{color} \|\|a\|\|`, "doc(paragraph('{color:red}x{color} ||a||'))", `\{color:red\}x\{color\} \|\|a\|\|`},
			{`C:\\temp \\\\ x`, `doc(paragraph('C:\temp \\ x'))`, "C:&#92;temp &#92;&#92; x"},
			{"h1. big", "doc(paragraph('h1. big'))", `h1\. big`},
			{"- bq. said", "doc(bulletList(listItem(paragraph('bq. said'))))", `* bq\. said`},
			{"??who?? why?", "doc(paragraph('??who?? why?'))", `\?\?who\?\? why?`},
			{"ok :) :D (y) a--b", "doc(paragraph('ok :) :D (y) a--b'))", `ok :\) \:D \(y\) a\-\-b`},
			{"a &lt;b&gt; &amp; c &amp;amp; d", "doc(paragraph('a <b> & c &amp; d'))", "a <b> & c &amp;amp; d"},
			{`see https://x.example/a\_b-c.`, "doc(paragraph('see https://x.example/a_b-c.'))", "see https://x.example/a_b-c."},
		},
	}
	for _, kind := range []string{"cloud", "data-center"} {
		t.Run(kind, func(t *testing.T) {
			for _, name := range []string{"lists", "code", "signs"} {
				t.Run(name, func(t *testing.T) {
					for _, s := range samples[name] {
						text, _ := splitMark(s.in)
						if kind == "data-center" {
							if got := wikiOf(parse(text)); got != s.wiki {
								t.Errorf("%q\n got %q\nwant %q", s.in, got, s.wiki)
							}
							continue
						}
						raw, err := json.Marshal(adfOf(parse(text)))
						if err != nil {
							t.Fatal(err)
						}
						var doc map[string]any
						if err := json.Unmarshal(raw, &doc); err != nil {
							t.Fatal(err)
						}
						jiratest.CheckDocument(t, doc)
						if got := short(doc); got != s.cloud {
							t.Errorf("%q\n got %s\nwant %s", s.in, got, s.cloud)
						}
					}
				})
			}
		})
	}
}

func TestMark(t *testing.T) {
	for in, want := range map[string][2]string{
		"a\n\n<!-- ideamill:1:a -->": {"a", "<!-- ideamill:1:a -->"},
		"a\r\n<!-- x -->\r\n":        {"a", "<!-- x -->"},
		"<!-- x -->":                 {"", "<!-- x -->"},
		"<!-- x -->\nb":              {"<!-- x -->\nb", ""},
	} {
		if text, mark := splitMark(in); text != want[0] || mark != want[1] {
			t.Errorf("%q: got %q and %q", in, text, mark)
		}
	}
}

// What Jira adds by itself is no edit, and every change of what people see is one.
func TestSamePart(t *testing.T) {
	const doc = `{"type":"doc","version":1,"content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Goal"}]},{"type":"paragraph","content":[{"type":"text","text":"a b"}]}]}`
	for _, tt := range []struct {
		name, a, b string
		same       bool
	}{
		{"ids and split texts", doc, `{"version":1,"type":"doc","content":[{"type":"heading","attrs":{"level":2,"localId":"x"},"content":[{"type":"text","text":"Goal"}]},{"type":"paragraph","attrs":{"localId":null},"content":[{"type":"text","text":"a "},{"type":"text","text":"b"}]}]}`, true},
		{"another level", doc, strings.Replace(doc, `"level":2`, `"level":3`, 1), false},
		{"another word", doc, strings.Replace(doc, "a b", "a c", 1), false},
		{"bold", doc, strings.Replace(doc, `"text":"a b"`, `"text":"a b","marks":[{"type":"strong"}]`, 1), false},
		{"empty", `{"type":"doc","version":1,"content":[]}`, `null`, true},
		{"line endings", `"a\n\n* b"`, `"a \r\n\r\n* b\r\n"`, true},
		{"another wiki text", `"a\n* b"`, `"a\n* c"`, false},
	} {
		if got := samePart(json.RawMessage(tt.a)) == samePart(json.RawMessage(tt.b)); got != tt.same {
			t.Errorf("%s: same is %v", tt.name, got)
		}
	}
	for _, in := range []string{doc, `"h2. Goal\r\n\r\na b"`} {
		if got := strings.Join(strings.Fields(plainText(json.RawMessage(in))), " "); got != "## Goal a b" {
			t.Errorf("the words of %s are %q", in, got)
		}
	}
}

func TestLength(t *testing.T) {
	if got := Length("- a\\*\n\n<!-- x -->"); got != 5 { // "* a\*"
		t.Errorf("got %d", got)
	}
	if got := Length("😀"); got != 2 {
		t.Errorf("got %d", got)
	}
}
