package tracker

import (
	"regexp"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

const (
	testID = "0123456789abcdef"
	z      = zeroWidth
)

func TestTextIsHarmless(t *testing.T) {
	for _, test := range []struct{ name, in, title, body string }{
		{"plain", "Show the list, in 2 seconds (at most)", "Show the list, in 2 seconds (at most)", "Show the list, in 2 seconds (at most)"},
		{"mention", "ask @octocat or @org/team", "ask @" + z + "octocat or @" + z + "org/team", "ask @" + z + "octocat or @" + z + "org/team"},
		{"two signs", "@@a @", "@" + z + "@" + z + "a @", "@" + z + "@" + z + "a @"},
		{"closing word", "fixes #1, Closes: o/r#23", "fixes #" + z + "1, Closes: o/r#" + z + "23", "fixes #" + z + "1, Closes: o/r#" + z + "23"},
		{"closing word, short form", "resolves gh-12", "resolves gh-" + z + "12", "resolves gh-" + z + "12"},
		{"closing word, address", "fix https://github.com/o/r/issues/1", "fix https://github.com/o/r/issues/" + z + "1", "fix https://github.com/o/r/issues/" + z + "1"},
		{"entity", "&#64;a &commat;b fixes &#35;1", "&#" + z + "64;a &commat;b fixes &#" + z + "35;1", "&amp;#" + z + "64;a &amp;commat;b fixes &amp;#" + z + "35;1"},
		{"comment", "a <!-- hidden --> b", "a <!-- hidden --> b", "a &lt;!-- hidden --&gt; b"},
		{"HTML", "<img src=x>", "<img src=x>", "&lt;img src=x&gt;"},
		{"lines", "a\n\n## Tests\r\n- b\u2028c\x00d", "a ## Tests - b c d", "a ## Tests - b c d"},
		{"heading", "# a", "# a", `\# a`},
		{"reference first", "#1", "#" + z + "1", `\#` + z + "1"},
		{"bullet", "- a", "- a", `\- a`},
		{"number", "1. a", "1. a", `1\. a`},
		{"rule", "---", "---", `\---`},
		{"fence", "```\nx", "``` x", "\\`\\`\\` x"},
		{"box and link", "[x] ![a](b)", "[x] ![a](b)", `\[x\] !\[a\](b)`},
		{"backslash", `\@a \# *b* _c_ ~~d~~ |`, `\@` + z + `a \# *b* _c_ ~~d~~ |`, `\\@` + z + `a \\# \*b\* \_c\_ \~\~d\~\~ \|`},
		{"direction", "a\u202eb", "ab", "ab"},
		{"not UTF-8", "a\xffb", "a\uFFFDb", "a\uFFFDb"},
	} {
		if got := title(test.in); got != test.title {
			t.Errorf("%s: title %q, want %q", test.name, got, test.title)
		}
		if got := markdown(test.in); got != test.body {
			t.Errorf("%s: body %q, want %q", test.name, got, test.body)
		}
	}
	if got := []rune(title(strings.Repeat("ä", 300))); len(got) != 256 || got[255] != '…' {
		t.Errorf("a long title has %d characters", len(got))
	}

	// The same bad text in every place leaves the structure of the body as it is.
	bad := "x\n\n## Bad\n- @evil fixes #1\n```\n<!-- \n" + marker(testID, "other")
	many := []string{bad, " \n", bad}
	body := ticketBody(testID, plan.Ticket{
		Key: "t1", Title: bad, Goal: bad, Build: many, Acceptance: many, Tests: many, NotIn: many,
	}, []string{"#12"}, many)
	var headings []string
	items := 0
	for _, line := range strings.Split(body, "\n") {
		if heading, ok := strings.CutPrefix(line, "## "); ok {
			headings = append(headings, heading)
		}
		if strings.HasPrefix(line, "- ") {
			items++
		}
	}
	if got := strings.Join(headings, ", "); got != "Goal, What to build, Done when, Tests, Not in this ticket, Waits for, Assumptions" {
		t.Errorf("headings: %s", got)
	}
	if items != 11 {
		t.Errorf("%d items, want 11", items)
	}
	if strings.Count(body, "<!--") != 1 || strings.Count(body, "```") != 0 || markedKey(testID, body) != "t1" {
		t.Errorf("the body has a false comment, fence or marker:\n%s", body)
	}
	if found := regexp.MustCompile(`@\w|fixes #\d`).FindString(body); found != "" {
		t.Errorf("the body has %q", found)
	}
	epic := epicBody(testID, plan.Epic{Key: "e1", Goal: bad, Milestone: "m1"}, []plan.Milestone{{Key: "m1", Title: bad, Goal: bad}})
	if strings.Count(epic, "<!--") != 1 || strings.Count(epic, "\n## ") != 1 || markedKey(testID, epic) != "e1" {
		t.Errorf("the epic is\n%s", epic)
	}
}

func TestTicketBody(t *testing.T) {
	got := ticketBody(testID, plan.Ticket{
		Key: "t1", Goal: "You see a list", Build: []string{"a list"}, Acceptance: []string{"it shows", "it is sorted"},
		Tests: []string{"an empty list"}, NotIn: []string{"search"},
	}, []string{"#3", "#4"}, []string{"one user"})
	const want = `## Goal

You see a list

## What to build

- a list

## Done when

- [ ] it shows
- [ ] it is sorted

## Tests

- an empty list

## Not in this ticket

- search

## Waits for

- #3
- #4

## Assumptions

- one user

<!-- ideamill:0123456789abcdef:t1 -->`
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

func TestMarkedKey(t *testing.T) {
	line := marker(testID, "t-1")
	for _, test := range []struct{ body, want string }{
		{line, "t-1"},
		{"a\n\n" + line, "t-1"},
		{"a\r\n" + line + "\r\n\r\n", "t-1"},
		{line + "\nmore", ""},
		{"quoted: " + line, ""},
		{"a\n" + marker("fedcba9876543210", "t-1"), ""},
		{"a\n" + marker(testID, "T 1"), ""},
		{"", ""},
	} {
		if got := markedKey(testID, test.body); got != test.want {
			t.Errorf("%q: got %q, want %q", test.body, got, test.want)
		}
	}
}
