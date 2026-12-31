// Package lessons learns short rules for better tickets from what became of the published ones, and keeps them in a file.
// A rule counts only after a person accepted it, and it is only data for the model.
package lessons

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

const (
	// MinTickets is how many different tickets have to show a rule.
	MinTickets = 3
	// MaxAccepted is how many rules can be accepted at the same time.
	MaxAccepted = 20
	// MaxProposals is how many rules one call of Propose makes at most.
	MaxProposals = 3

	maxText      = 300 // characters of a rule
	maxSentences = 2
)

// States of a rule.
const (
	StateProposed = "proposed" // nobody decided yet
	StateAccepted = "accepted" // the only one that gets into a plan
	StateRejected = "rejected"
	StateOff      = "off" // it was accepted, and a person turned it off
)

// Rule is one lesson. Its text comes from a model and never changes, so the ID stands for exactly this text.
type Rule struct {
	ID      string     `json:"id"` // 16 hex digits, given by Go
	Text    string     `json:"text"`
	Tickets []Ticket   `json:"tickets"` // the ones that show it, at least MinTickets, as they were then
	State   string     `json:"state"`
	Created time.Time  `json:"created"`
	Decided *time.Time `json:"decided,omitempty"` // when a person decided last; nil while it is proposed
}

// ErrTooFew means that there is nothing to learn from yet. No model was asked.
var ErrTooFew = fmt.Errorf("a rule needs at least %d tickets with a result, and one of them that got stuck", MinTickets)

//go:embed prompt.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["rules"], "properties": {
"rules": {"type": "array", "description": "At most 3, the most useful first; empty if the tickets show nothing", "items": {
"type": "object", "additionalProperties": false, "required": ["text", "tickets"], "properties": {
"text": {"type": "string", "description": "The rule in one or two sentences, at most 300 characters"},
"tickets": {"type": "array", "items": {"type": "string"}, "description": "id of each ticket that shows it, at least 3 different ones"}}}}}}`

type reply struct {
	Rules []answer `json:"rules"`
}

type answer struct {
	Text    string   `json:"text"`
	Tickets []string `json:"tickets"`
}

// Propose compares the tickets that were merged at once with those that got stuck and asks the model once for rules.
// It stores those that enough tickets show as proposed and returns them. After an error nothing is stored.
func Propose(ctx context.Context, provider llm.Provider, book *Book, sessions []*session.Session) ([]Rule, error) {
	made, err := propose(ctx, provider, book, sessions)
	if err != nil {
		return nil, fmt.Errorf("propose rules: %w", err)
	}
	return made, nil
}

func propose(ctx context.Context, provider llm.Provider, book *Book, sessions []*session.Session) ([]Rule, error) {
	known, err := book.List()
	if err != nil {
		return nil, err
	}
	results := resultsOf(sessions)
	if len(results) < MinTickets || !slices.ContainsFunc(results, func(r result) bool { return r.Outcome == OutcomeStuck }) {
		return nil, ErrTooFew
	}
	question, shown := ask(results, known)
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false) // the model gets the words as they are
	if err := enc.Encode(question); err != nil {
		return nil, fmt.Errorf("encode the data for the model: %w", err)
	}
	request := llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	got, err := llm.Ask(ctx, provider, request, check)
	if err != nil {
		return nil, err
	}

	var made []Rule
	err = book.change(func(c *content) error {
		made, err = c.add(got.Rules, shown)
		return err
	})
	if err != nil {
		return nil, err
	}
	return made, nil
}

// check returns every broken rule of the form at once, because the model gets only one more try. Too few tickets are no
// reason to ask again, because that would invite it to invent some: add leaves such a rule out.
func check(r reply) error {
	if r.Rules == nil {
		return errors.New("rules is missing: give an empty list if the tickets show nothing")
	}
	var broken []error
	for i, a := range r.Rules {
		text := oneLine(a.Text)
		if text == "" {
			broken = append(broken, fmt.Errorf("rule %d: text is empty", i+1))
		}
		if utf8.RuneCountInString(text) > maxText {
			broken = append(broken, fmt.Errorf("rule %d: text has more than %d characters", i+1, maxText))
		}
		if n := sentences(text); n > maxSentences {
			broken = append(broken, fmt.Errorf("rule %d: text has %d sentences, write one or two", i+1, n))
		}
	}
	return errors.Join(broken...)
}

// add stores the rules that at least MinTickets different tickets among shown prove and that are not there yet, whatever
// was decided about the old one. It returns them.
func (c *content) add(answers []answer, shown []Ticket) ([]Rule, error) {
	made := []Rule{}
	for _, a := range answers {
		if len(made) == MaxProposals {
			break
		}
		rule := Rule{Text: oneLine(a.Text), Tickets: []Ticket{}, State: StateProposed, Created: now()}
		for _, t := range shown { // each ticket is there once, so a repeated or invented id adds nothing
			if slices.Contains(a.Tickets, t.ID) {
				rule.Tickets = append(rule.Tickets, t)
			}
		}
		if len(rule.Tickets) < MinTickets || slices.ContainsFunc(c.Rules, func(old Rule) bool { return strings.EqualFold(old.Text, rule.Text) }) {
			continue
		}
		var err error
		if rule.ID, err = newID(); err != nil {
			return nil, err
		}
		c.Rules = append(c.Rules, rule)
		made = append(made, rule)
	}
	return made, nil
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// abbreviations have dots that end no sentence.
var abbreviations = strings.NewReplacer("e.g.", "", "i.e.", "", "z.B.", "", "z. B.", "", "d.h.", "")

// sentences counts the marks at the end of a word that close a sentence, and a rest without such a mark.
func sentences(text string) int {
	n := 0
	open := false // there are words after the last mark
	for _, word := range strings.Fields(abbreviations.Replace(text)) {
		open = true
		if strings.ContainsAny(lastRune(strings.TrimRight(word, `"')]”’»`)), ".!?。！？") {
			n++
			open = false
		}
	}
	if open {
		n++
	}
	return n
}

func lastRune(word string) string {
	_, size := utf8.DecodeLastRuneInString(word)
	return word[len(word)-size:]
}
