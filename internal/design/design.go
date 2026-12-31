// Package design lets a model write the technical design of a plan, as deep as its size and its risk need.
package design

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

//go:embed design.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["parts", "decisions", "not_needed"], "properties": {
"parts": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["topic", "text", "evidence"], "properties": {
"topic": {"type": "string", "description": "One of topics"},
"text": {"type": "string"},
"evidence": {"type": "array", "items": {"type": "string"}, "description": "Ids of evidence, such as E1"}}}},
"decisions": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["what", "why", "alternatives", "evidence"], "properties": {
"what": {"type": "string"},
"why": {"type": "string"},
"alternatives": {"type": "array", "items": {"type": "string"}, "description": "At least one that was not taken, and why not"},
"evidence": {"type": "array", "items": {"type": "string"}, "description": "Ids of evidence, such as E1"}}}},
"not_needed": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["topic", "why"], "properties": {
"topic": {"type": "string", "description": "One of topics"},
"why": {"type": "string"}}}}}}`

var (
	// ErrNoModel means that there is no model that could write the design.
	ErrNoModel = errors.New("there is no model")
	// ErrNoSpec means that the session has no plan, or no requirements for it.
	ErrNoSpec = errors.New("the plan has no requirements")
)

// question is what the model gets.
type question struct {
	Depth        string             `json:"depth"`
	Topics       []string           `json:"topics"` // the ones that the design needs
	Brief        session.Brief      `json:"brief"`
	Tickets      []plan.Ticket      `json:"tickets"`
	Requirements []requirement      `json:"requirements"`
	Evidence     []session.Evidence `json:"evidence"`
	Design       *plan.Design       `json:"design,omitempty"` // the one that is there, without evidence
}

// requirement is what the model sees of a requirement.
type requirement struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Critical bool   `json:"critical"`
}

// Write asks the model once for the technical design of the present plan of the session, which must have requirements.
// An answer that breaks a rule goes back once; a second one is an error. It returns the design with the code that it
// rests on, and does not change the session.
func Write(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Design, session.DesignCode, error) {
	fail := func(err error) (plan.Design, session.DesignCode, error) {
		return plan.Design{}, session.DesignCode{}, fmt.Errorf("write the design: %w", err)
	}
	if sess.Plan == nil {
		return fail(ErrNoSpec)
	}
	hash := plan.Hash(*sess.Plan)
	spec, ok := sess.Specs[hash]
	if !ok {
		return fail(ErrNoSpec)
	}
	if provider == nil {
		return fail(ErrNoModel)
	}

	code := codeOf(sess)
	code.Plan = hash
	w := writer{plan: *sess.Plan, spec: spec, code: code, depth: plan.DepthOf(*sess.Plan, spec)}
	if len(code.Evidence) == 0 {
		w.noCode = withoutEvidence(sess)
	} else {
		for _, f := range sess.Code[sess.Repo].Files {
			w.files = append(w.files, fileName(f.Path))
		}
	}

	q := question{
		Depth: w.depth, Topics: plan.TopicsOf(w.depth), Brief: sess.Brief, Tickets: sess.Plan.Tickets,
		Requirements: []requirement{}, Evidence: code.Evidence,
	}
	for _, r := range spec.Requirements {
		q.Requirements = append(q.Requirements, requirement{r.ID, r.Kind, r.Text, r.Critical})
	}
	// The old design can repeat what the code says, of the present repo and of the one that it was written from.
	if spec.Design != nil && !closed(sess) && !restsOnClosed(sess, hash) {
		q.Design = withoutNumbers(*spec.Design)
	}
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(q); err != nil {
		return fail(fmt.Errorf("encode the data for the model: %w", err))
	}
	request := llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	answer, err := llm.Ask(ctx, provider, request, func(d plan.Design) error { return w.check(w.tidy(d)) })
	if err != nil {
		return fail(err)
	}
	return w.tidy(answer), code, nil
}

type writer struct {
	plan   plan.Plan
	spec   plan.Spec
	code   session.DesignCode
	depth  string
	noCode string           // the current state if there is no evidence, otherwise empty
	files  []*regexp.Regexp // names of the files that were read
}

// check returns every reason at once, because the model gets only one more try.
func (w *writer) check(d plan.Design) error {
	spec := w.spec
	spec.Design = &d
	known := []string{}
	for _, e := range w.code.Evidence {
		known = append(known, e.ID)
	}
	var reasons []error
	for _, problem := range slices.Concat(plan.CheckDesign(w.plan, spec), plan.CheckDesignEvidence(d, known)) {
		reasons = append(reasons, errors.New(problem.Text))
	}
	// Whoever names a file that was read says something about the code.
	for _, part := range d.Parts {
		if part.Topic != plan.TopicCurrentState && len(part.Evidence) == 0 && w.namesFile(part.Text) {
			reasons = append(reasons, fmt.Errorf("the part about %q names a file of the repo, but no evidence", plan.TopicName(part.Topic)))
		}
	}
	for i, one := range d.Decisions {
		if len(one.Evidence) == 0 && w.namesFile(one.What+"\n"+one.Why) {
			reasons = append(reasons, fmt.Errorf("decision %d (%q) names a file of the repo, but no evidence", i+1, one.What))
		}
	}
	return errors.Join(reasons...)
}

func (w *writer) namesFile(text string) bool {
	return slices.ContainsFunc(w.files, func(name *regexp.Regexp) bool { return name.MatchString(text) })
}

// fileName finds the path as a word of its own: not a.go in data.go.
func fileName(path string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^\w./-])` + regexp.QuoteMeta(path) + `($|[^\w/-])`)
}

// tidy sets what the model does not decide: the depth, topics that this depth does not need, and the current state
// when there is no evidence for it.
func (w *writer) tidy(given plan.Design) plan.Design {
	d := plan.Design{Depth: w.depth, Parts: []plan.DesignPart{}, Decisions: []plan.DesignDecision{}, NotNeeded: []plan.DesignSkip{}}
	needed := plan.TopicsOf(w.depth)
	surplus := func(topic string) bool { // an unknown topic stays, so that it is refused
		return slices.Contains(plan.AllTopics(), topic) && !slices.Contains(needed, topic) ||
			topic == plan.TopicCurrentState && w.noCode != ""
	}
	if w.noCode != "" {
		d.Parts = append(d.Parts, plan.DesignPart{Topic: plan.TopicCurrentState, Text: w.noCode, Evidence: []string{}})
	}
	for _, part := range given.Parts {
		if !surplus(part.Topic) {
			d.Parts = append(d.Parts, plan.DesignPart{Topic: part.Topic, Text: strings.TrimSpace(part.Text), Evidence: filled(part.Evidence)})
		}
	}
	slices.SortStableFunc(d.Parts, func(a, b plan.DesignPart) int {
		return slices.Index(needed, a.Topic) - slices.Index(needed, b.Topic)
	})
	for _, one := range given.Decisions {
		d.Decisions = append(d.Decisions, plan.DesignDecision{
			What: strings.TrimSpace(one.What), Why: strings.TrimSpace(one.Why),
			Alternatives: filled(one.Alternatives), Evidence: filled(one.Evidence),
		})
	}
	for _, skip := range given.NotNeeded {
		if !surplus(skip.Topic) {
			d.NotNeeded = append(d.NotNeeded, plan.DesignSkip{Topic: skip.Topic, Why: strings.TrimSpace(skip.Why)})
		}
	}
	return d
}

// filled returns the texts that are not blank, each once.
func filled(list []string) []string {
	out := []string{}
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// closed reports whether nobody allowed the model to have the code of the present repo, which is private.
func closed(sess *session.Session) bool {
	code := sess.Code[sess.Repo]
	return code.Private && !code.Allowed
}

// restsOnClosed reports whether the design of the plan with that hash was written from code that the model may not have
// now. Nobody can tell whether a repo without an entry in Code is private, so it counts as closed.
func restsOnClosed(sess *session.Session, hash string) bool {
	repo := sess.DesignCode[hash].Repo
	if repo == "" {
		return false // it rests on no code
	}
	code, known := sess.Code[repo]
	return !known || code.Private && !code.Allowed
}

// codeOf returns what the model may get of the code of the present repo.
func codeOf(sess *session.Session) session.DesignCode {
	code := sess.Code[sess.Repo]
	if closed(sess) || len(code.Evidence) == 0 {
		return session.DesignCode{Evidence: []session.Evidence{}}
	}
	return session.DesignCode{Repo: sess.Repo, Commit: code.Commit, Evidence: slices.Clone(code.Evidence)}
}

// withoutEvidence says why nothing is known about the code. Go writes it, so that no model can invent a state.
func withoutEvidence(sess *session.Session) string {
	code := sess.Code[sess.Repo]
	switch {
	case sess.Repo == "":
		return "There is no repo yet, so there is no code that this plan builds on."
	case closed(sess) || code.Commit == "" || len(code.Files) == 0:
		return "The code of " + sess.Repo + " was not read, so this design says nothing about it."
	default:
		return "The code of " + sess.Repo + " was read at commit " + code.Commit + ", and nothing in it was found that matters for this plan."
	}
}

// withoutNumbers returns the design without evidence, because its numbers can mean something else now.
func withoutNumbers(d plan.Design) *plan.Design {
	d.Parts = slices.Clone(d.Parts)
	for i := range d.Parts {
		d.Parts[i].Evidence = []string{}
	}
	d.Decisions = slices.Clone(d.Decisions)
	for i := range d.Decisions {
		d.Decisions[i].Evidence = []string{}
	}
	return &d
}
