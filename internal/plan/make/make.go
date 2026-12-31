// Package make turns a finished brief into a plan with the help of a model.
//
// The import name hides the builtin make in the file of the caller; give it another name there if that matters.
package make

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

const (
	maxRepairs = 2
	minScore   = 85 // tickets below go back to the model; repair.md names it too
)

// The method of the prompts is that of third_party/mattpocock-skills/to-tickets.md.
var (
	//go:embed method.md
	methodPrompt string
	//go:embed outline.md
	outlinePrompt string
	//go:embed tickets.md
	ticketsPrompt string
	//go:embed review.md
	reviewPrompt string
	//go:embed repair.md
	repairPrompt string
	//go:embed changes.md
	changesPrompt string

	//go:embed outline.json
	outlineSchema string
	//go:embed ticket.json
	ticketSchema string

	ticketsSchema = `{"type": "object", "additionalProperties": false, "required": ["tickets"], "properties": {
"tickets": {"type": "array", "items": ` + ticketSchema + `}}}`
	changesSchema = `{"type": "object", "additionalProperties": false, "required": ["tickets", "remove"], "properties": {
"tickets": {"type": "array", "items": ` + ticketSchema + `},
"remove": {"type": "array", "items": {"type": "string"}, "description": "Keys of tickets that go away"}}}`
)

var goodKey = regexp.MustCompile(`^[a-z0-9-]+$`)

// Result is a plan together with everything that is still wrong with it.
type Result struct {
	Plan     plan.Plan      `json:"plan"`
	Problems []plan.Problem `json:"problems"` // what plan.Check still finds
	Low      []Low          `json:"low"`      // tickets that still score below 85
}

// Low is a ticket that cannot be built as it is written.
type Low struct {
	Key      string              `json:"key"`
	Score    int                 `json:"score"`
	Problems []readiness.Problem `json:"problems"`
}

// outline is the first answer of the model: the plan without tickets.
type outline struct {
	Summary    string           `json:"summary"`
	Milestones []plan.Milestone `json:"milestones"`
	Epics      []epic           `json:"epics"`
}

// epic is a plan.Epic with its part of the scope, which the step for its tickets needs.
type epic struct {
	plan.Epic
	Covers []string `json:"covers"`
}

// ticketList is the answer with the tickets of one epic.
type ticketList struct {
	Tickets []plan.Ticket `json:"tickets"`
}

// changes is the answer of the look at the whole and of a repair.
type changes struct {
	Tickets []plan.Ticket `json:"tickets"`
	Remove  []string      `json:"remove"`
}

// shortTicket is what the step for one epic sees of the tickets of the others.
type shortTicket struct {
	Key    string   `json:"key"`
	Epic   string   `json:"epic"`
	Title  string   `json:"title"`
	Goal   string   `json:"goal"`
	Covers []string `json:"covers"`
}

// Plan is PlanFor for a brief alone, without a repo and without the words of the person.
func Plan(ctx context.Context, provider llm.Provider, brief session.Brief) (*Result, error) {
	return PlanFor(ctx, provider, &session.Session{Brief: brief})
}

// PlanFor makes a plan from the brief of the session, what was read of its repo and what the person said for each
// decision. It does not change the session.
//
// It asks for milestones and epics, then for the tickets of each epic, then for one look at the whole. What
// plan.Check finds and tickets that score below 85 go back to the model at most twice. What is left after that is no
// error: it is in the result, for the person to see.
func PlanFor(ctx context.Context, provider llm.Provider, sess *session.Session) (*Result, error) {
	return PlanWith(ctx, provider, sess, nil)
}

// PlanWith is PlanFor with the texts of the accepted rules of the package lessons. Every step gets them, and only as
// data: whatever they say, the rules for the model, plan.Check and the scores stay the same.
func PlanWith(ctx context.Context, provider llm.Provider, sess *session.Session, lessons []string) (*Result, error) {
	brief := sess.Brief
	brief.InScope = filled(brief.InScope)
	if len(brief.InScope) == 0 {
		return nil, errors.New("make plan: the brief has no scope: finish the interview first")
	}

	k := knownOf(sess, brief).with(lessons)
	out, err := ask(ctx, provider, k.rules+outlinePrompt, outlineSchema, k, func(o outline) error { return checkOutline(o, brief.InScope) })
	if err != nil {
		return nil, fmt.Errorf("make plan: milestones and epics: %w", err)
	}
	made := plan.Plan{Summary: out.Summary, Milestones: out.Milestones, Tickets: []plan.Ticket{}}
	for _, e := range out.Epics {
		made.Epics = append(made.Epics, e.Epic)
	}

	for _, e := range out.Epics {
		tickets, err := askTickets(ctx, provider, k, out, made.Tickets, e.Key)
		if err != nil {
			return nil, fmt.Errorf("make plan: tickets of the epic %q: %w", e.Key, err)
		}
		made.Tickets = append(made.Tickets, tickets...)
	}

	change, err := ask[changes](ctx, provider, k.rules+reviewPrompt+changesPrompt, changesSchema, struct {
		known
		Plan plan.Plan `json:"plan"`
	}{k, made}, nil)
	if err != nil {
		return nil, fmt.Errorf("make plan: look at the whole: %w", err)
	}
	made.Tickets = change.apply(made.Tickets)

	result := judge(made, brief)
	for n := 1; n <= maxRepairs && !result.good(); n++ {
		change, err := ask[changes](ctx, provider, k.rules+repairPrompt+changesPrompt, changesSchema, struct {
			known
			Plan     plan.Plan      `json:"plan"`
			Problems []plan.Problem `json:"problems"`
			Low      []Low          `json:"low"`
		}{k, result.Plan, result.Problems, withoutOpen(result.Low)}, nil)
		if err != nil {
			return nil, fmt.Errorf("make plan: repair %d: %w", n, err)
		}
		made.Tickets = change.apply(made.Tickets)
		result = judge(made, brief)
	}
	return result, nil
}

// ask sends the rules of one step in System and everything that people and models said as JSON in Prompt. JSON
// quotes it, so no text can pretend to stand outside of the data.
func ask[T any](ctx context.Context, provider llm.Provider, step, schema string, data any, check func(T) error) (T, error) {
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		var zero T
		return zero, fmt.Errorf("encode the data for the model: %w", err)
	}
	request := llm.Request{System: methodPrompt + step, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	return llm.Ask(ctx, provider, request, check)
}

func askTickets(ctx context.Context, provider llm.Provider, k known, out outline, before []plan.Ticket, key string) ([]plan.Ticket, error) {
	short := []shortTicket{}
	for _, t := range before {
		short = append(short, shortTicket{t.Key, t.Epic, t.Title, t.Goal, t.Covers})
	}
	list, err := ask[ticketList](ctx, provider, k.rules+ticketsPrompt, ticketsSchema, struct {
		known
		Milestones []plan.Milestone `json:"milestones"`
		Epics      []epic           `json:"epics"`
		Tickets    []shortTicket    `json:"tickets"`
		Epic       string           `json:"epic"`
	}{k, out.Milestones, out.Epics, short, key}, nil)
	if err != nil {
		return nil, err
	}
	for i := range list.Tickets {
		list.Tickets[i] = withLists(list.Tickets[i])
		list.Tickets[i].Epic = key // the question was about this epic only
	}
	return list.Tickets, nil
}

// checkOutline refuses an outline to which no good tickets can be added, because later steps change only tickets. It
// returns every broken rule at once, because the model gets only one more try.
func checkOutline(o outline, scope []string) error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	used := map[string]bool{}
	checkKey := func(kind, key string) {
		if !goodKey.MatchString(key) {
			refuse("the %s key %q must have small letters, digits and hyphens only", kind, key)
		}
		if used[key] {
			refuse("the key %q is used twice", key)
		}
		used[key] = true
	}
	hasEpic := map[string]bool{}
	for _, m := range o.Milestones {
		checkKey("milestone", m.Key)
		hasEpic[m.Key] = false
	}
	if len(o.Epics) == 0 {
		refuse("there is no epic")
	}
	if len(o.Epics) > len(scope) {
		refuse("there are %d epics for %d items of the scope: write at most one for each item, and only one for a small idea", len(o.Epics), len(scope))
	}
	for _, e := range o.Epics {
		checkKey("epic", e.Key)
		if _, ok := hasEpic[e.Milestone]; !ok {
			refuse("the epic %q names the milestone %q, which does not exist", e.Key, e.Milestone)
			continue
		}
		hasEpic[e.Milestone] = true
	}
	for _, m := range o.Milestones {
		if !hasEpic[m.Key] {
			refuse("the milestone %q has no epic: leave it out", m.Key)
		}
	}
	return errors.Join(broken...)
}

// apply returns the tickets after the changes. A changed ticket keeps its place, a new one comes last.
func (c changes) apply(old []plan.Ticket) []plan.Ticket {
	gone := map[string]bool{}
	for _, key := range c.Remove {
		gone[key] = true
	}
	given := map[string][]plan.Ticket{}
	for _, t := range c.Tickets {
		given[t.Key] = append(given[t.Key], withLists(t))
	}
	tickets := []plan.Ticket{}
	placed := map[string]bool{}
	place := func(key string) {
		if !placed[key] {
			placed[key] = true
			tickets = append(tickets, given[key]...)
		}
	}
	for _, t := range old {
		if len(given[t.Key]) > 0 {
			place(t.Key)
		} else if !gone[t.Key] {
			tickets = append(tickets, t)
		}
	}
	for _, t := range c.Tickets {
		place(t.Key)
	}
	return tickets
}

// judge collects everything that is wrong with the plan.
func judge(made plan.Plan, brief session.Brief) *Result {
	result := &Result{Plan: made, Problems: []plan.Problem{}, Low: []Low{}}
	result.Problems = append(result.Problems, plan.Check(made, plan.Input{InScope: brief.InScope, OpenPoints: brief.OpenPoints()})...)
	for _, t := range made.Tickets {
		if r := readiness.Check(t, made.Tickets); r.Score < minScore {
			result.Low = append(result.Low, Low{Key: t.Key, Score: r.Score, Problems: r.Problems})
		}
	}
	return result
}

func (r *Result) good() bool { return len(r.Problems) == 0 && len(r.Low) == 0 }

// withoutOpen leaves out the points lost for open questions. Only a person can answer them, and the text of
// readiness would tell the model to do it.
func withoutOpen(low []Low) []Low {
	out := []Low{}
	for _, l := range low {
		problems := []readiness.Problem{}
		for _, p := range l.Problems {
			if p.Part != "open" {
				problems = append(problems, p)
			}
		}
		l.Problems = problems
		out = append(out, l)
	}
	return out
}

// withLists turns missing lists into empty ones, because the page expects lists.
func withLists(t plan.Ticket) plan.Ticket {
	for _, list := range []*[]string{&t.Build, &t.Acceptance, &t.Tests, &t.NotIn, &t.After, &t.Open, &t.Covers} {
		if *list == nil {
			*list = []string{}
		}
	}
	return t
}

// filled returns the entries that are not blank.
func filled(list []string) []string {
	var out []string
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
