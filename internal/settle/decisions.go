package settle

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// CollectAll is Collect with what it leaves to the interview: its own questions, and open points that stand in no ticket. So it
// has everything that the gate calls an open question.
func CollectAll(sess *session.Session) []Open { return collect(sess, true) }

// Title says what the question is about, or is empty if nobody knows.
func (o Open) Title() string { return o.title }

// Recommended is the answer that came with the question itself. It is empty without one, and if it cannot stand in a ticket.
func (o Open) Recommended() string {
	text := oneLine(o.recommended)
	if utf8.RuneCountInString(text) > MaxText || inside.MatchString(text) {
		return ""
	}
	return text
}

// access matches questions about who may do something, which the words of the interview do not find.
var access = regexp.MustCompile(`(?i)\b(who (may|can|could|should|must|is allowed|has to|will be able)|allowed to|log in|logged in|login|password|wer (darf|kann|soll))\b`)

// ForPerson reports whether the words show that only a person can decide it: money, law, personal data, or who may see or do
// something. Like interview.ForPerson it is a net only.
func ForPerson(text string) bool { return interview.ForPerson(text) || access.MatchString(text) }

const numbers = `[RSEF][0-9]+(?:\.[0-9]+)?`

var (
	inBrackets  = regexp.MustCompile(`\s*[(\[]\s*` + numbers + `(?:\s*(?:,|and|und|&)\s*` + numbers + `)*\s*[)\]]`)
	afterNoun   = regexp.MustCompile(`(?i:\b(requirements?|scenarios?|statements?|assumptions?|decisions?|criterion|criteria|evidence|feedback|anforderung|annahme|entscheidung))\s+` + numbers + `(?:\s*(?:,|and|und|&)\s*` + numbers + `)*\b`)
	number      = regexp.MustCompile(`\b` + numbers + `\b`)
	ofTheCloud  = regexp.MustCompile(`(?i)\b(aws|amazon|cloudflare|buckets?|object storage)\b`) // has services with the names S3 and R2
	namesTicket = regexp.MustCompile("(?i:\\b(tickets?)\\s+)[\"“'`]?([A-Za-z0-9][A-Za-z0-9_-]*)[\"”'`]?")
	inBackticks = regexp.MustCompile("`([A-Za-z0-9][A-Za-z0-9_-]*)`")
)

// Plain returns the text in one line without what means something only inside of Ideamill: numbers such as S24 and R2, and keys
// of tickets. A number that stands for something gives way to its words. What the person said themselves stays.
func Plain(sess *session.Session, text string) string {
	text = oneLine(text)
	said := func(word string) bool {
		return slices.ContainsFunc(sess.Messages, func(m session.Message) bool { return m.Role == "person" && strings.Contains(m.Text, word) })
	}
	if !ofTheCloud.MatchString(text) {
		without := func(pattern *regexp.Regexp, with string) {
			text = pattern.ReplaceAllStringFunc(text, func(found string) string {
				if slices.ContainsFunc(number.FindAllString(found, -1), said) {
					return found
				}
				return pattern.ReplaceAllString(found, with)
			})
		}
		without(inBrackets, "")
		without(afterNoun, "$1")
		text = number.ReplaceAllStringFunc(text, func(id string) string {
			if said(id) {
				return id
			}
			return wordsFor(sess, id)
		})
	}
	titleOf := func(key string) (string, bool) {
		if sess.Plan != nil {
			for _, t := range sess.Plan.Tickets {
				if t.Key == key {
					return "“" + oneLine(t.Title) + "”", true
				}
			}
		}
		return "", false
	}
	text = namesTicket.ReplaceAllStringFunc(text, func(found string) string {
		parts := namesTicket.FindStringSubmatch(found)
		if title, ok := titleOf(parts[2]); ok {
			return parts[1] + " " + title
		}
		return found
	})
	text = inBackticks.ReplaceAllStringFunc(text, func(found string) string {
		if title, ok := titleOf(strings.Trim(found, "`")); ok {
			return title
		}
		return found
	})
	return oneLine(text)
}

// wordsFor returns what stands behind a number.
func wordsFor(sess *session.Session, id string) string {
	if st, ok := sess.Statements[id]; ok {
		if words := oneLine(number.ReplaceAllString(st.Text, "")); words != "" {
			return "“" + words + "”"
		}
	}
	if sess.Plan != nil {
		for _, r := range sess.Specs[plan.Hash(*sess.Plan)].Requirements {
			if r.ID == id && r.Name != "" {
				return "“" + oneLine(r.Name) + "”"
			}
			for _, s := range r.Scenarios {
				if s.ID == id && s.Name != "" {
					return "“" + oneLine(s.Name) + "”"
				}
			}
		}
	}
	switch id[0] {
	case 'R':
		return "a requirement"
	case 'E':
		return "a place in the code"
	}
	return "a statement"
}
