// Package requirements lets a model word the acceptance criteria of a plan as requirements with scenarios, and makes
// sure that none is lost and none is invented.
package requirements

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

//go:embed requirements.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["requirements", "sizes"], "properties": {
"requirements": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["name", "kind", "text", "critical", "from", "scenarios"], "properties": {
"name": {"type": "string"},
"kind": {"type": "string", "enum": ["functional", "quality", "security", "privacy", "compatibility", "operation"]},
"text": {"type": "string", "description": "One sentence with one SHALL, at most 500 characters"},
"critical": {"type": "boolean"},
"from": {"type": "array", "items": {"type": "integer"}, "description": "Numbers of statements"},
"scenarios": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["name", "given", "when", "then", "of", "test"], "properties": {
"name": {"type": "string"},
"given": {"type": "array", "items": {"type": "string"}},
"when": {"type": "array", "items": {"type": "string"}, "description": "One step for each condition"},
"then": {"type": "array", "items": {"type": "string"}, "description": "One step for each result"},
"of": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["ticket", "text"], "properties": {
"ticket": {"type": "string"},
"text": {"type": "string", "description": "The criterion, word for word"}}}},
"test": {"type": "string"}}}}}}},
"sizes": {"type": "array", "description": "One entry for each ticket of the epic", "items": {
"type": "object", "additionalProperties": false, "required": ["ticket", "size"], "properties": {
"ticket": {"type": "string", "description": "The key of the ticket"},
"size": {"type": "string", "enum": ["small", "medium", "large"]}}}}}}`

var kinds = []string{"functional", "quality", "security", "privacy", "compatibility", "operation"}

// ErrNoModel means that there is no model that could word the criteria.
var ErrNoModel = errors.New("there is no model")

// question is what the model gets for one epic.
type question struct {
	Epic         plan.Epic          `json:"epic"`
	Tickets      []plan.Ticket      `json:"tickets"`
	Criteria     []plan.Criterion   `json:"criteria"` // the ones to word now
	Statements   []statement        `json:"statements"`
	Evidence     []session.Evidence `json:"evidence,omitempty"`
	Requirements []existing         `json:"requirements"`
	Existing     []offered          `json:"existing,omitempty"` // what the repo has already
}

type statement struct {
	Number    int    `json:"number"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Confirmed bool   `json:"confirmed"`
	Needs     bool   `json:"needs_requirement,omitempty"` // a person said that this decision needs a requirement
	New       bool   `json:"new_answer,omitempty"`        // a person gave this answer after the requirements were written
}

// existing is what the model sees of a requirement that stays.
type existing struct {
	ID       string `json:"id"`
	Epic     string `json:"epic"`
	Name     string `json:"name"`
	Text     string `json:"text"`
	NoSource bool   `json:"no_source,omitempty"` // it names no statement and is no careful detail yet
	NoDetail bool   `json:"no_detail,omitempty"` // a person said that nobody needs it

	// The rest is there only for a requirement that a new answer may change, see isCorrectable.
	Correctable bool            `json:"correctable,omitempty"`
	Critical    bool            `json:"critical,omitempty"`
	From        []int           `json:"from,omitempty"`
	Scenarios   []plan.Scenario `json:"scenarios,omitempty"`
}

// answer has requirements without numbers: a number in it does not count.
type answer struct {
	Requirements []plan.Requirement `json:"requirements"`
}

// sizedAnswer is an answer with the sizes of the tickets, the decisions without a requirement and the careful details. They
// stay raw, because none of them refuses an answer.
type sizedAnswer struct {
	answer
	Sizes         json.RawMessage    `json:"sizes"`
	NoRequirement json.RawMessage    `json:"no_requirement"`
	Details       json.RawMessage    `json:"details"`
	Corrected     []plan.Requirement `json:"corrected"` // can be missing; unlike the others it refuses an answer
}

// sizesOf returns the sizes of these tickets, without what is no size and without other tickets.
func (a sizedAnswer) sizesOf(tickets []plan.Ticket) map[string]string {
	var entries []json.RawMessage
	if json.Unmarshal(a.Sizes, &entries) != nil {
		return nil
	}
	sizes := map[string]string{}
	for _, entry := range entries {
		var one struct{ Ticket, Size string }
		if json.Unmarshal(entry, &one) == nil && plan.IsSize(one.Size) &&
			slices.ContainsFunc(tickets, func(t plan.Ticket) bool { return t.Key == one.Ticket }) {
			sizes[one.Ticket] = one.Size
		}
	}
	return sizes
}

// refusal is why an answer goes back to the model.
type refusal struct{ reasons []string }

func (r *refusal) Error() string { return strings.Join(r.reasons, "\n") }

// Write returns the specification of the present plan of the session. It asks the model once for each epic that has a
// criterion without a scenario or with only a plain one. All other requirements keep their words and their numbers, and
// so does one that a person edited, also with a plain scenario.
// A new answer of the person, see session.NewAnswers, can correct the others too, but not one that a person edited. The model is
// then asked also for an epic without such a criterion.
// What the model does not word in two answers gets a plain requirement. The same answers give the sizes of the tickets.
//
// The specification is complete also when there is an error, which says what the model failed to do. Write changes
// neither the plan nor the session.
func Write(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Spec, error) {
	spec, _, err := WriteAll(ctx, provider, sess)
	return spec, err
}

// WriteAll is Write that also returns the decisions of which the model says that they need no requirement, by the number
// of the statement, for Session.NoteNoRequirement.
func WriteAll(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Spec, map[string]session.NoRequirement, error) {
	spec, without, _, err := WriteWithDetails(ctx, provider, sess)
	return spec, without, err
}

// WriteWithDetails is WriteAll that also returns the requirements without a source that the model calls a careful detail, by
// their number in the specification, for Session.NoteDetails, which leaves out what does not count.
func WriteWithDetails(ctx context.Context, provider llm.Provider, sess *session.Session) (plan.Spec, map[string]session.NoRequirement, map[string]session.Detail, error) {
	if sess.Plan == nil {
		return plan.Spec{}, nil, nil, errors.New("write the requirements: the session has no plan")
	}
	p, old := *sess.Plan, sess.Specs[plan.Hash(*sess.Plan)]
	w := writer{
		plan: p, old: old, spec: old, statements: statementsOf(sess), existing: specsOf(sess), without: map[int]string{}, answers: sess.NewAnswers(),
		sess: sess, details: map[wording]session.Detail{}, detailsByID: map[string]session.Detail{},
	}
	evidence := evidenceOf(sess)

	var failed []error
	seen := map[string]bool{}
	for _, epic := range p.Epics {
		open := w.open(epic.Key)
		if seen[epic.Key] || len(open) == 0 && !w.hasCorrectable(epic.Key) {
			continue
		}
		seen[epic.Key] = true
		if provider == nil {
			failed = append(failed, ErrNoModel)
			break
		}
		if err := w.askFor(ctx, provider, epic, open, evidence); err != nil {
			failed = append(failed, fmt.Errorf("the epic %q: %w", epic.Key, err))
			// Another epic would only wait as long again.
			if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
				break
			}
		}
	}

	spec, err := plan.ReplaceSpec(p, old, w.spec, sess.LastScenarios)
	if err != nil {
		spec = plan.Complete(p, old)
		failed = append(failed, fmt.Errorf("give the numbers: %w", err))
	}
	if len(failed) > 0 {
		return spec, w.noRequirement(spec), w.detailsOf(spec), fmt.Errorf("write the requirements: %w", errors.Join(failed...))
	}
	return spec, w.noRequirement(spec), w.detailsOf(spec), nil
}

// writer collects the specification epic by epic.
type writer struct {
	plan       plan.Plan
	old        plan.Spec // what is stored
	spec       plan.Spec // the same with the new requirements, which have no numbers yet
	statements []statement
	existing   []session.Capability // what the repo has already
	answers    []session.Statement  // of the person, which the requirements were not written with yet
	without    map[int]string       // number of a statement -> why it needs no requirement, as the model says

	sess        *session.Session
	details     map[wording]session.Detail // those of new requirements, which have no number yet
	detailsByID map[string]session.Detail  // those of requirements that were there before
}

// open returns the criteria of the epic that no scenario carries, or only a plain one that no person edited.
func (w *writer) open(epic string) []plan.Criterion {
	done := map[plan.Criterion]bool{}
	for _, r := range w.spec.Requirements {
		for _, s := range r.Scenarios {
			for _, c := range s.Of {
				done[c] = done[c] || !s.Plain || r.Edited
			}
		}
	}
	open := []plan.Criterion{}
	for _, t := range w.plan.Tickets {
		for _, text := range t.Acceptance {
			c := plan.Criterion{Ticket: t.Key, Text: text}
			if t.Epic == epic && strings.TrimSpace(text) != "" && !done[c] {
				done[c] = true
				open = append(open, c)
			}
		}
	}
	return open
}

// askFor adds the requirements for the open criteria of one epic and corrects those that a new answer changes. An answer with a problem goes back once. Of the last
// answer the requirements without a problem are used, so the others are missing and get a plain one later.
func (w *writer) askFor(ctx context.Context, provider llm.Provider, epic plan.Epic, open []plan.Criterion, evidence []session.Evidence) error {
	base := without(w.spec, open)
	q := question{
		Epic: epic, Tickets: []plan.Ticket{}, Criteria: open,
		Statements: w.statements, Evidence: evidence, Requirements: []existing{},
	}
	for _, t := range w.plan.Tickets {
		if t.Epic == epic.Key {
			q.Tickets = append(q.Tickets, t)
		}
	}
	careful := w.sess.CarefulDetails(w.old)
	for _, r := range base.Requirements {
		_, isDetail := careful[r.ID]
		q.Requirements = append(q.Requirements, w.show(existing{
			ID: r.ID, Epic: r.Epic, Name: r.Name, Text: r.Text,
			NoSource: len(r.From) == 0 && !isDetail && r.ID != "", NoDetail: w.sess.RefusedDetail(r),
		}, r, epic.Key))
	}
	system, form := rules, schema
	if q.Existing = w.offer(epic, q.Tickets, base); len(q.Existing) > 0 {
		system, form = rules+existingRules, changeSchema
	}
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(q); err != nil {
		return fmt.Errorf("encode the data for the model: %w", err)
	}

	var last []plan.Requirement
	var sizes map[string]string
	var reasons map[int]string
	var details []GivenDetail
	var fixes []correction
	form = askingForDetails(askingForNoRequirement(form))
	if len(w.answers) > 0 {
		form = askingForCorrections(form)
	}
	request := llm.Request{System: system, Prompt: prompt.String(), Schema: json.RawMessage(form)}
	_, err := llm.Ask(ctx, provider, request, func(a sizedAnswer) error {
		reasons, details = a.reasons(), ReadDetails(a.Details)
		if len(open) > 0 { // otherwise the epic is asked only because of an answer, and its sizes stay
			sizes = a.sizesOf(q.Tickets)
		}
		last = w.tidy(a.Requirements, epic.Key)
		var refused []string
		fixes, refused = w.corrections(a.Corrected, base, epic.Key)
		usable, more := w.usableCorrections(base, fixes)
		return w.check(corrected(base, usable), last, open, append(refused, more...))
	})
	usable, _ := w.usableCorrections(base, fixes)
	w.spec = corrected(w.spec, usable)
	w.spec = w.withUsable(last, open)
	maps.Copy(w.without, reasons)
	w.note(details, last)
	if len(sizes) > 0 {
		all := maps.Clone(w.spec.Sizes) // the map belongs to the session
		if all == nil {
			all = map[string]string{}
		}
		maps.Copy(all, sizes)
		w.spec.Sizes = all
	}
	var refused *refusal
	if errors.As(err, &refused) {
		return nil // the model did answer; what it left out gets a plain requirement
	}
	return err
}

// check returns every reason at once, after those that are known already, because the model gets only one more try. Problems of requirements that were
// there before are no reason: the model cannot correct them.
func (w *writer) check(base plan.Spec, added []plan.Requirement, open []plan.Criterion, reasons []string) error {
	found, others := w.problems(base, added, open)
	for i, r := range added {
		for _, text := range found[i] {
			reasons = append(reasons, fmt.Sprintf("requirement %d (%q): %s", i+1, r.Name, text))
		}
	}
	for _, problem := range others {
		if slices.ContainsFunc(open, func(c plan.Criterion) bool { return c.Ticket == problem.Key }) {
			reasons = append(reasons, fmt.Sprintf("the ticket %q: %s", problem.Key, problem.Text))
		}
	}
	if len(reasons) > 0 {
		return &refusal{reasons}
	}
	return nil
}

// withUsable returns the specification with the added requirements that have no problem. A plain scenario goes away
// only when one of them carries its criterion.
func (w *writer) withUsable(added []plan.Requirement, open []plan.Criterion) plan.Spec {
	for {
		carried := []plan.Criterion{}
		for _, r := range added {
			for _, s := range r.Scenarios {
				carried = append(carried, s.Of...)
			}
		}
		base := without(w.spec, carried)
		found, _ := w.problems(base, added, open)
		good := []plan.Requirement{}
		for i, r := range added {
			if len(found[i]) == 0 {
				good = append(good, r)
			}
		}
		if len(good) == len(added) {
			base.Requirements = append(base.Requirements, added...)
			return base
		}
		added = good // again, because a plain scenario can be back now
	}
}

// problems returns what is wrong with each of the added requirements, by its index, and what plan.CheckSpec finds
// beside them.
func (w *writer) problems(base plan.Spec, added []plan.Requirement, open []plan.Criterion) (map[int][]string, []plan.Problem) {
	found := map[int][]string{}
	base.Requirements = slices.Concat(base.Requirements, added)
	// A plan without tickets, so that only numbers are given and nothing is completed.
	numbered, err := plan.ReplaceSpec(plan.Plan{}, w.old, base, nil)
	if err != nil {
		for i := range added {
			found[i] = append(found[i], err.Error())
		}
		return found, nil
	}
	index := map[string]int{} // number of an added requirement or its scenario -> its index
	names := map[string]string{}
	for i, r := range numbered.Requirements[len(numbered.Requirements)-len(added):] {
		index[r.ID] = i
		for _, s := range r.Scenarios {
			index[s.ID] = i
			names[s.ID] = s.Name
		}
	}
	others := []plan.Problem{}
	for _, problem := range plan.CheckSpec(w.plan, numbered) {
		i, ok := index[problem.Key]
		if !ok {
			others = append(others, problem)
			continue
		}
		text := problem.Text
		if name, ok := names[problem.Key]; ok {
			text = fmt.Sprintf("in the scenario %q %s", name, text)
		}
		found[i] = append(found[i], text)
	}
	for i, r := range added {
		found[i] = append(found[i], w.ownProblems(r, open)...)
		if len(w.existing) > 0 && r.Name != "" && !w.isUnread(r) {
			found[i] = append(found[i], openspec.Problems(w.existing, r)...)
			found[i] = append(found[i], w.silentChanges(r)...)
		}
	}
	return found, others
}

// ownProblems finds what plan.CheckSpec does not look at.
func (w *writer) ownProblems(r plan.Requirement, open []plan.Criterion) []string {
	var texts []string
	add := func(format string, args ...any) { texts = append(texts, fmt.Sprintf(format, args...)) }
	if r.Name == "" {
		add("the requirement has no name")
	}
	if !slices.Contains(kinds, r.Kind) {
		add("the kind %q does not exist, use one of %s", r.Kind, strings.Join(kinds, ", "))
	}
	for _, n := range r.From {
		if !slices.ContainsFunc(w.statements, func(s statement) bool { return s.Number == n }) {
			add("from names the statement %d, which does not exist", n)
		}
	}
	for _, s := range r.Scenarios {
		if s.Name == "" {
			add("a scenario has no name")
		}
		for _, c := range s.Of {
			if !slices.Contains(open, c) && w.inPlan(c) {
				add("in the scenario %q the criterion %q of the ticket %q is not one of criteria: leave it out", s.Name, c.Text, c.Ticket)
			}
		}
	}
	return texts
}

func (w *writer) inPlan(c plan.Criterion) bool {
	return slices.ContainsFunc(w.plan.Tickets, func(t plan.Ticket) bool {
		return t.Key == c.Ticket && slices.Contains(t.Acceptance, c.Text)
	})
}

// tidy returns the requirements of an answer without what the model does not decide: numbers, the epic and plain.
func (w *writer) tidy(given []plan.Requirement, epic string) []plan.Requirement {
	list := []plan.Requirement{}
	for _, r := range given {
		name := r.Name
		r.ID, r.Epic, r.Name, r.Text = "", epic, oneLine(r.Name), oneLine(r.Text)
		r.Critical = r.Critical || w.isCritical(r)
		scenarios := []plan.Scenario{}
		for _, s := range r.Scenarios {
			s.ID, s.Plain, s.Name, s.Test = "", false, oneLine(s.Name), oneLine(s.Test)
			s.Given, s.When, s.Then = steps(s.Given), steps(s.When), steps(s.Then)
			scenarios = append(scenarios, s)
		}
		r.Scenarios = scenarios
		list = append(list, w.tidyChange(r, name))
	}
	return list
}

// isCritical reports whether security, privacy, a confirmed decision or the outcome depends on the requirement.
func (w *writer) isCritical(r plan.Requirement) bool {
	return r.Kind == "security" || r.Kind == "privacy" || slices.ContainsFunc(w.statements, func(s statement) bool {
		return slices.Contains(r.From, s.Number) &&
			(s.Kind == session.KindOutcome || s.Kind == session.KindDecision && s.Confirmed)
	})
}

// without returns a copy of the specification in which no plain scenario carries one of the criteria. Plain scenarios
// and requirements that carried nothing else are gone. What a person edited stays as it is.
func without(spec plan.Spec, criteria []plan.Criterion) plan.Spec {
	kept := []plan.Requirement{}
	for _, r := range spec.Requirements {
		if r.Edited {
			kept = append(kept, r)
			continue
		}
		scenarios := []plan.Scenario{}
		for _, s := range r.Scenarios {
			if s.Plain {
				of := slices.DeleteFunc(slices.Clone(s.Of), func(c plan.Criterion) bool { return slices.Contains(criteria, c) })
				if len(of) == 0 && len(s.Of) > 0 {
					continue
				}
				s.Of = of
			}
			scenarios = append(scenarios, s)
		}
		if len(scenarios) == 0 && len(r.Scenarios) > 0 {
			continue
		}
		r.Scenarios = scenarios
		kept = append(kept, r)
	}
	spec.Requirements = kept
	return spec
}

// statementsOf returns what is settled now, by number. What is gone counts no more.
func statementsOf(sess *session.Session) []statement {
	list, answers := []statement{}, sess.NewAnswers()
	for id, s := range sess.Statements {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "S")); err == nil && !s.Gone {
			isNew := slices.ContainsFunc(answers, func(a session.Statement) bool { return a.ID == id })
			list = append(list, statement{n, s.Kind, s.Text, s.Confirmed, sess.NeedsRequirement(id), isNew})
		}
	}
	slices.SortFunc(list, func(a, b statement) int { return a.Number - b.Number })
	return list
}

// evidenceOf returns what the code of the present repo says. That of a private repo goes to the model only while a
// person allows it.
func evidenceOf(sess *session.Session) []session.Evidence {
	code := sess.Code[sess.Repo]
	if code.Private && !code.Allowed {
		return nil
	}
	return code.Evidence
}

// steps returns the steps that are not blank, each in one line.
func steps(list []string) []string {
	out := []string{}
	for _, s := range list {
		if s = oneLine(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
