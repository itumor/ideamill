package make

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

var (
	//go:embed instruct.md
	instructPrompt string

	instructSchema = `{"type": "object", "additionalProperties": false, "required": ["changes"], "properties": {
"changes": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["kind", "key", "tickets", "drops", "quote"], "properties": {
"kind": {"type": "string", "enum": ["add", "change", "take_out", "split"]},
"key": {"type": "string", "description": "Key of the ticket in the plan; empty for add"},
"tickets": {"type": "array", "items": ` + ticketSchema + `},
"drops": {"type": "array", "items": {"type": "string"}, "description": "Items of brief.in_scope that are not wanted any more, word for word"},
"quote": {"type": "string", "description": "Words of the instruction that name the ticket, copied exactly; empty if there are none"}}}},
"left_out": {"type": "array", "description": "Wishes of the instruction that no change fulfils; empty if everything was done", "items": {
"type": "object", "additionalProperties": false, "required": ["wish", "why"], "properties": {
"wish": {"type": "string", "description": "Words of the instruction, copied exactly"},
"why": {"type": "string", "description": "One plain sentence: why it was not done"}}}}}}`
)

// weakWords stand in many titles and instructions, so they name no ticket.
var weakWords = wordSet(`a an and are as at be by can do does for from in into is it its no not now of on or our out
	that the then there these this to up we what with you your need want new ticket tickets
	das dem den der des die ein eine einen einer es für im ist kein keine mit nicht oder und von wir zu`)

// instructed is the answer of the model to an instruction.
type instructed struct {
	Changes []plan.Change `json:"changes"`
}

// LeftOut is a part of an instruction that no change fulfils.
type LeftOut struct {
	Wish string `json:"wish"` // words of the instruction
	Why  string `json:"why"`  // one plain sentence
}

// instructedFully is the whole answer. An answer without left_out is good too.
type instructedFully struct {
	instructed
	LeftOut []LeftOut `json:"left_out"`
}

// Instruct is InstructFully without the wishes that were left out.
func Instruct(ctx context.Context, provider llm.Provider, sess *session.Session, instruction string) ([]plan.Change, error) {
	changes, _, err := InstructFully(ctx, provider, sess, instruction)
	return changes, err
}

// InstructFully asks the model which tickets the instruction changes. The model also gets what was read of the repo of the
// session and what the person said for each decision. It returns the proposals and stores nothing. An answer
// that does not fit the plan, that brings new problems into it, or that touches a ticket which the person edited by
// hand and did not name goes back once with the reason.
//
// The second list holds the wishes that no change fulfils, and is never nil without an error. A wish that is no quote of
// the instruction is not in it, and is no reason to ask again.
func InstructFully(ctx context.Context, provider llm.Provider, sess *session.Session, instruction string) ([]plan.Change, []LeftOut, error) {
	if sess.Plan == nil {
		return nil, nil, errors.New("change plan: the session has no plan")
	}
	used := slices.Sorted(maps.Keys(sess.Issues))
	k := knownOf(sess, sess.Brief)
	answer, err := ask(ctx, provider, k.rules+instructPrompt, instructSchema, struct {
		known
		Plan        plan.Plan `json:"plan"`
		HandEdited  []string  `json:"hand_edited"`
		UsedKeys    []string  `json:"used_keys"`
		Instruction string    `json:"instruction"`
	}{k, *sess.Plan, append([]string{}, slices.Sorted(maps.Keys(sess.HandEdited))...), append([]string{}, used...), instruction},
		func(a instructedFully) error { return checkInstructed(sess, used, instruction, a.Changes) })
	if err != nil {
		return nil, nil, fmt.Errorf("change plan: %w", err)
	}

	changes := []plan.Change{}
	for _, c := range answer.Changes {
		if c.Tickets == nil {
			c.Tickets = []plan.Ticket{}
		}
		if c.Drops == nil {
			c.Drops = []string{}
		}
		for i := range c.Tickets {
			c.Tickets[i] = withLists(c.Tickets[i])
		}
		if !changesNothing(*sess.Plan, c) {
			changes = append(changes, c)
		}
	}
	return changes, quoted(instruction, answer.LeftOut), nil
}

// quoted returns the entries whose wish stands word for word in the instruction.
func quoted(instruction string, all []LeftOut) []LeftOut {
	left := []LeftOut{}
	for _, l := range all {
		l.Wish, l.Why = strings.TrimSpace(l.Wish), strings.TrimSpace(l.Why)
		if l.Wish != "" && strings.Contains(instruction, l.Wish) {
			left = append(left, l)
		}
	}
	return left
}

// checkInstructed returns every broken rule at once, because the model gets only one more try.
func checkInstructed(sess *session.Session, used []string, instruction string, changes []plan.Change) error {
	old, scope := *sess.Plan, filled(sess.Brief.InScope)
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	known := map[string]bool{}
	titles := map[string]string{}
	for _, t := range old.Tickets {
		known[t.Key] = true
		titles[t.Key] = t.Title
	}
	for _, c := range changes {
		for _, t := range c.Tickets {
			known[t.Key] = true
		}
	}
	for _, c := range changes {
		// plan.Apply takes unknown keys out, because a person may leave the ticket that they belong to.
		for _, t := range c.Tickets {
			for _, key := range t.After {
				if !known[key] {
					refuse("the ticket %q waits for %q, which is not a ticket of the plan", t.Key, key)
				}
			}
		}
		if sess.HandEdited[c.Key] && c.Kind != plan.ChangeAdd && !names(instruction, c.Quote, c.Key, titles[c.Key]) {
			refuse("the person edited the ticket %q by hand, and quote holds no words of the instruction that name it: leave this ticket as it is", c.Key)
		}
	}

	next, dropped, err := plan.Apply(old, scope, used, changes)
	if err != nil {
		return errors.Join(append(broken, err)...)
	}
	if len(next.Tickets) == 0 && len(old.Tickets) > 0 {
		refuse("no ticket is left: keep at least one")
	}
	for _, c := range changes {
		for _, item := range c.Drops {
			if !slices.Contains(dropped, item) {
				refuse("%q is dropped, but a ticket still covers it: change that ticket too, or do not drop the item", item)
			}
		}
	}

	left := slices.DeleteFunc(slices.Clone(scope), func(item string) bool { return slices.Contains(dropped, item) })
	points := pointsToKeep(old, sess.Brief.OpenPoints(), changes)
	before := plan.Check(old, plan.Input{InScope: scope, OpenPoints: points})
	for _, problem := range plan.Check(next, plan.Input{InScope: left, OpenPoints: points}) {
		if slices.Contains(before, problem) {
			continue // the person knows it already
		}
		if problem.Key == "" {
			refuse("the plan would have a new problem: %s", problem.Text)
		} else {
			refuse("the plan would have a new problem in %q: %s", problem.Key, problem.Text)
		}
	}
	return errors.Join(broken...)
}

// pointsToKeep returns the open points without those that go away together with all of their tickets: nobody has to
// decide how to pay for an export that is not built.
func pointsToKeep(old plan.Plan, points []string, changes []plan.Change) []string {
	out := map[string]bool{}
	for _, c := range changes {
		out[c.Key] = c.Kind == plan.ChangeTakeOut
	}
	return slices.DeleteFunc(points, func(point string) bool {
		return !slices.ContainsFunc(old.Tickets, func(t plan.Ticket) bool { return !out[t.Key] && slices.Contains(t.Open, point) })
	})
}

// names reports whether quote is a part of the instruction and has a word of the key or the title.
func names(instruction, quote, key, title string) bool {
	quote = strings.TrimSpace(quote)
	if quote == "" || !strings.Contains(instruction, quote) {
		return false
	}
	said, own := wordSet(instruction), wordSet(key+" "+title)
	for word := range wordSet(quote) {
		// A quote can begin in the middle of a word, so the instruction must have it too.
		if said[word] && own[word] && !weakWords[word] {
			return true
		}
	}
	return false
}

// wordSet returns the words in small letters. A hyphen ends a word, because it joins the words of a key.
func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	}) {
		set[word] = true
	}
	return set
}

// changesNothing reports whether the ticket would stay as it is.
func changesNothing(p plan.Plan, c plan.Change) bool {
	return c.Kind == plan.ChangeTicket && len(c.Drops) == 0 && slices.ContainsFunc(p.Tickets, func(t plan.Ticket) bool {
		return t.Key == c.Key && reflect.DeepEqual(withLists(t), c.Tickets[0])
	})
}
