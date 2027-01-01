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
	"maps"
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

	// Left has the titles of what the last look at this session found no room for. Only these may come again from the
	// sources of this proposal. It is empty again once nothing is left.
	Left []string `json:"left,omitempty"`
}

//go:embed prompt.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["proposals"], "properties": {
"proposals": {"type": "array", "description": "At most 5, the most useful first; empty if nothing is worth doing", "items": {
"type": "object", "additionalProperties": false, "required": ["session", "kind", "title", "reason", "use", "size", "sources"], "properties": {
"session": {"type": "string", "description": "id of the session"},
"kind": {"type": "string", "enum": ["repair", "finish", "improve", "new"]},
"title": {"type": "string", "description": "What to do, in a few words. The titles in left of the data are proposals that found no room at an earlier look: give one that is still worth doing again, with exactly its title"},
"reason": {"type": "string", "description": "Why, from the sources"},
"use": {"type": "string", "description": "What a person has from it afterwards"},
"size": {"type": "string", "enum": ["small", "medium", "large"]},
"sources": {"type": "array", "items": {"type": "string"}, "description": "id of each source of this session that it rests on"}}}}}}`

type reply struct {
	Proposals []answer `json:"proposals"`
}

// asked is the question together with what found no room at an earlier look, so that the model can name it again.
type asked struct {
	question
	Left []leftProposal `json:"left,omitempty"`
}

type leftProposal struct {
	Session string `json:"session"`
	Title   string `json:"title"`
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
	return wrapped(propose(ctx, provider, backlog, sessions, nil))
}

// ErrFull means that as many proposals wait for a decision as may.
var ErrFull = errors.New("enough proposals wait for a decision")

// ProposeWithin is Propose for a look that nobody asked for. At most open proposals of these sessions wait for a decision
// afterwards. If as many wait already, it asks no model and returns ErrFull. If the answer has more than there is room for,
// the sources of that session stay news, so a later look asks about them again. It stores nothing once ctx has ended.
func ProposeWithin(ctx context.Context, provider llm.Provider, backlog *Backlog, sessions []*session.Session, open int) ([]Proposal, error) {
	return wrapped(propose(ctx, provider, backlog, sessions, func(c *content) (int, error) {
		room := open
		for _, p := range c.Proposals {
			if p.State == StateProposed && slices.ContainsFunc(sessions, func(s *session.Session) bool { return s.ID == p.Session }) {
				room--
			}
		}
		if room <= 0 {
			return 0, ErrFull
		}
		return room, ctx.Err()
	}))
}

func wrapped(made []Proposal, err error) ([]Proposal, error) {
	if err != nil {
		return nil, fmt.Errorf("propose the next steps: %w", err)
	}
	return made, nil
}

// propose asks room how many proposals may be added, before the model is asked and again when they are stored, because a
// person can decide meanwhile. Without room there is only the limit MaxProposals.
func propose(ctx context.Context, provider llm.Provider, backlog *Backlog, sessions []*session.Session, room func(*content) (int, error)) ([]Proposal, error) {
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
	if room == nil {
		room = func(*content) (int, error) { return MaxProposals, nil }
	}
	if _, err := room(known); err != nil {
		return nil, err
	}
	question, shown := collect(sessions, known)
	if len(shown) == 0 {
		return []Proposal{}, nil
	}
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false) // the model gets the words as they are
	if err := enc.Encode(asked{question, known.left(question.Sessions)}); err != nil {
		return nil, fmt.Errorf("encode the data for the model: %w", err)
	}
	request := llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	got, err := llm.Ask(ctx, provider, request, check)
	if err != nil {
		return nil, err
	}

	var made []Proposal
	err = backlog.change(func(c *content) error {
		most, err := room(c)
		if err != nil {
			return err
		}
		made, err = c.add(got.Proposals, shown, min(most, MaxProposals))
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

// left returns what found no room at the last look at each of the sessions.
func (c *content) left(sessions []shownSession) []leftProposal {
	var out []leftProposal
	for _, sess := range sessions {
		// Every proposal of a session has the same titles, see add.
		if i := slices.IndexFunc(c.Proposals, func(p Proposal) bool { return p.Session == sess.ID }); i >= 0 {
			for _, title := range c.Proposals[i].Left {
				out = append(out, leftProposal{sess.ID, title})
			}
		}
	}
	return out
}

// add notes that the model looked at shown and stores the proposals that hold, at most most. It returns those. A session
// with a proposal that found no room is not done: its news stay news, so that the next look comes to that proposal again.
func (c *content) add(answers []answer, shown []item, most int) ([]Proposal, error) {
	c.Looks++
	exists := map[string]Source{} // by the key in Looked
	before := maps.Clone(c.Looked)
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
	left := 0                       // proposals without room
	undone := map[string][]string{} // their titles, by session
	for _, a := range answers {
		if len(made)+left == MaxProposals {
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
		if len(made) == most {
			left++
			undone[p.Session] = append(undone[p.Session], p.Title)
			continue
		}
		var err error
		if p.ID, err = newID(); err != nil {
			return nil, err
		}
		c.Proposals = append(c.Proposals, p)
		made = append(made, p)
	}

	looked := map[string]bool{} // sessions
	for _, it := range shown {
		looked[it.session] = true
		if len(undone[it.session]) == 0 {
			continue
		}
		// Without the new hash it is still news. The first look stays noted, so that what was stored does not come again.
		key := lookedKey(it.session, it.source.ID)
		seen := c.Looked[key]
		seen.Hash = before[key].Hash
		c.Looked[key] = seen
	}
	for i := range c.Proposals {
		if p := &c.Proposals[i]; looked[p.Session] {
			p.Left = undone[p.Session]
		}
	}
	return made, nil
}

// repeats reports whether p is the old proposal again, whatever was decided about that. It is the same one if it has
// the same title, or from an earlier look the same kind and a common source: a model finds new words for an old thought.
// Only a source that nobody had looked at when the old one was made brings it back. What found no room beside the old one
// is no repetition, but only with the title that it had then: other words could as well mean the old one.
func (c *content) repeats(p, old Proposal) bool {
	if p.Session != old.Session {
		return false
	}
	same := strings.EqualFold(p.Title, old.Title)
	if !same && p.Look != old.Look && p.Kind == old.Kind {
		same = slices.ContainsFunc(p.Sources, func(s Source) bool { return slices.Contains(old.Sources, s) }) &&
			!slices.ContainsFunc(old.Left, func(title string) bool { return strings.EqualFold(p.Title, title) })
	}
	return same && !slices.ContainsFunc(p.Sources, func(s Source) bool {
		return c.Looked[lookedKey(p.Session, s.ID)].First > old.Look
	})
}
