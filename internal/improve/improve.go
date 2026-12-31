// Package improve proposes the next steps of published sessions from results, feedback and what was left out, and
// keeps the proposals in files.
package improve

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

// MaxProposals is how many proposals one call of Propose makes at most, for all sessions together.
const MaxProposals = 5

// MaxReason is how many characters the reason of a person for a rejection has at most.
const MaxReason = 2000

const (
	maxTitle = 200  // characters
	maxText  = 2000 // characters of a reason and of a use
)

// Kinds of proposals.
const (
	KindRepair  = "repair"  // something that was built is wrong, or a ticket is stuck
	KindFinish  = "finish"  // something that was wished from the start is missing
	KindImprove = "improve" // something works and can be better
	KindNew     = "new"     // something that nobody planned
)

// Sizes of proposals.
const (
	SizeSmall  = "small"  // one ticket
	SizeMedium = "medium" // a few tickets
	SizeLarge  = "large"  // a new plan
)

// States of a proposal.
const (
	StateProposed = "proposed" // nobody decided yet
	StateAccepted = "accepted"
	StateRejected = "rejected"
	StateLater    = "later" // a person put it off
)

// Proposal is one next step of a session, with the sources that it rests on. Its texts come from a model.
type Proposal struct {
	ID      string     `json:"id"`      // 16 hex digits, given by Go
	Session string     `json:"session"` // id of the session that all sources belong to
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	Reason  string     `json:"reason"`
	Use     string     `json:"use"` // what a person has from it afterwards
	Size    string     `json:"size"`
	Sources []Source   `json:"sources"` // at least one
	State   string     `json:"state"`
	Look    int        `json:"look"` // number of the look at the sources that led to it
	Created time.Time  `json:"created"`
	Decided *time.Time `json:"decided,omitempty"` // when a person decided; nil while it is proposed
	Why     string     `json:"why,omitempty"`     // why a person rejected it, in their words
	Started string     `json:"started,omitempty"` // id of the session that accepting it opened
}

//go:embed prompt.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["proposals"], "properties": {
"proposals": {"type": "array", "description": "At most 5, the most useful first; empty if nothing is worth doing", "items": {
"type": "object", "additionalProperties": false, "required": ["session", "kind", "title", "reason", "use", "size", "sources"], "properties": {
"session": {"type": "string", "description": "id of the session"},
"kind": {"type": "string", "enum": ["repair", "finish", "improve", "new"]},
"title": {"type": "string", "description": "What to do, in a few words"},
"reason": {"type": "string", "description": "Why, from the sources"},
"use": {"type": "string", "description": "What a person has from it afterwards"},
"size": {"type": "string", "enum": ["small", "medium", "large"]},
"sources": {"type": "array", "items": {"type": "string"}, "description": "id of each source of this session that it rests on"}}}}}}`

type reply struct {
	Proposals []answer `json:"proposals"`
}

type answer struct {
	Session string   `json:"session"`
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Reason  string   `json:"reason"`
	Use     string   `json:"use"`
	Size    string   `json:"size"`
	Sources []string `json:"sources"`
}

// Propose looks at the published sessions among sessions and asks the model once for the next steps. It stores what
// holds in the backlog and returns that. Without a new or changed result or feedback it asks no model. After an error
// nothing is stored, so the next call looks at the same sources again.
func Propose(ctx context.Context, provider llm.Provider, backlog *Backlog, sessions []*session.Session) ([]Proposal, error) {
	made, err := propose(ctx, provider, backlog, sessions)
	if err != nil {
		return nil, fmt.Errorf("propose the next steps: %w", err)
	}
	return made, nil
}

func propose(ctx context.Context, provider llm.Provider, backlog *Backlog, sessions []*session.Session) ([]Proposal, error) {
	// One run at a time, so that two do not ask about the same sources. Decide does not wait for it.
	select {
	case backlog.running <- struct{}{}:
		defer func() { <-backlog.running }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	known, err := backlog.load()
	if err != nil {
		return nil, err
	}
	question, shown := collect(sessions, known)
	if len(shown) == 0 {
		return []Proposal{}, nil
	}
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

	var made []Proposal
	err = backlog.change(func(c *content) error {
		made, err = c.add(got.Proposals, shown)
		return err
	})
	if err != nil {
		return nil, err
	}
	return made, nil
}

// check returns every broken rule at once, because the model gets only one more try. Sources and the number of
// proposals are no reason to ask again: add leaves out what does not hold.
func check(r reply) error {
	if r.Proposals == nil {
		return errors.New("proposals is missing: give an empty list if nothing is worth doing")
	}
	var broken []error
	for i, p := range r.Proposals {
		add := func(format string, args ...any) {
			broken = append(broken, fmt.Errorf("proposal %d: %s", i+1, fmt.Sprintf(format, args...)))
		}
		for _, text := range []struct {
			name, value string
			limit       int
		}{{"title", p.Title, maxTitle}, {"reason", p.Reason, maxText}, {"use", p.Use, maxText}} {
			if strings.TrimSpace(text.value) == "" {
				add("%s is empty", text.name)
			}
			if utf8.RuneCountInString(text.value) > text.limit {
				add("%s has more than %d characters", text.name, text.limit)
			}
		}
		if !slices.Contains([]string{KindRepair, KindFinish, KindImprove, KindNew}, p.Kind) {
			add("kind must be repair, finish, improve or new")
		}
		if !slices.Contains([]string{SizeSmall, SizeMedium, SizeLarge}, p.Size) {
			add("size must be small, medium or large")
		}
	}
	return errors.Join(broken...)
}

// add notes that the model looked at shown and stores the proposals that hold, at most MaxProposals. It returns those.
func (c *content) add(answers []answer, shown []item) ([]Proposal, error) {
	c.Looks++
	exists := map[string]Source{} // by the key in Looked
	for _, it := range shown {
		key := lookedKey(it.session, it.source.ID)
		exists[key] = it.source
		seen, ok := c.Looked[key]
		if !ok {
			seen.First = c.Looks
		}
		seen.Hash = it.hash
		c.Looked[key] = seen
	}

	made := []Proposal{}
	for _, a := range answers {
		if len(made) == MaxProposals {
			break
		}
		p := Proposal{
			Session: a.Session, Kind: a.Kind, Size: a.Size, State: StateProposed, Look: c.Looks, Created: now(),
			Title:  strings.Join(strings.Fields(a.Title), " "),
			Reason: strings.TrimSpace(a.Reason), Use: strings.TrimSpace(a.Use),
		}
		for _, id := range a.Sources {
			if source, ok := exists[lookedKey(a.Session, id)]; ok && !slices.Contains(p.Sources, source) {
				p.Sources = append(p.Sources, source)
			}
		}
		if len(p.Sources) == 0 || slices.ContainsFunc(c.Proposals, func(old Proposal) bool { return c.repeats(p, old) }) {
			continue
		}
		var err error
		if p.ID, err = newID(); err != nil {
			return nil, err
		}
		c.Proposals = append(c.Proposals, p)
		made = append(made, p)
	}
	return made, nil
}

// repeats reports whether p is the old proposal again, whatever was decided about that. It is the same one if it has
// the same title, or from an earlier look the same kind and a common source: a model finds new words for an old thought.
// Only a source that nobody had looked at when the old one was made brings it back.
func (c *content) repeats(p, old Proposal) bool {
	if p.Session != old.Session {
		return false
	}
	same := strings.EqualFold(p.Title, old.Title)
	if !same && p.Look != old.Look && p.Kind == old.Kind {
		same = slices.ContainsFunc(p.Sources, func(s Source) bool { return slices.Contains(old.Sources, s) })
	}
	return same && !slices.ContainsFunc(p.Sources, func(s Source) bool {
		return c.Looked[lookedKey(p.Session, s.ID)].First > old.Look
	})
}
