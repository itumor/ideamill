package loop

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/requirements"
	"github.com/itumor/ideamill/internal/session"
)

//go:embed improve.md
var rules string

const (
	textList = `{"type": "array", "items": {"type": "string"}}`
	schema   = `{"type": "object", "additionalProperties": false, "required": ["requirements", "design", "tickets", "questions"], "properties": {
"requirements": {"type": "array", "description": "Only changed and new ones", "items": {
"type": "object", "additionalProperties": false,
"required": ["id", "epic", "name", "kind", "text", "critical", "from", "scenarios"], "properties": {
"id": {"type": "string", "description": "Empty for a new one"},
"epic": {"type": "string"}, "name": {"type": "string"},
"kind": {"type": "string", "enum": ["functional", "quality", "security", "privacy", "compatibility", "operation"]},
"text": {"type": "string"}, "critical": {"type": "boolean"},
"from": {"type": "array", "items": {"type": "integer"}},
"scenarios": {"type": "array", "description": "All of them", "items": {
"type": "object", "additionalProperties": false, "required": ["id", "name", "given", "when", "then", "of", "test"], "properties": {
"id": {"type": "string", "description": "Empty for a new one"}, "name": {"type": "string"},
"given": ` + textList + `, "when": ` + textList + `, "then": ` + textList + `,
"of": {"type": "array", "items": {"type": "object", "additionalProperties": false, "required": ["ticket", "text"], "properties": {
"ticket": {"type": "string"}, "text": {"type": "string", "description": "Word for word"}}}},
"test": {"type": "string"}}}}}}},
"take_out": {"type": "array", "description": "Requirements and scenarios that say the same as another one", "items": {
"type": "object", "additionalProperties": false, "required": ["id", "stays"], "properties": {
"id": {"type": "string", "description": "Goes away, such as R2 or R2.1"},
"stays": {"type": "string", "description": "Stays and says the same: a requirement for a requirement, a scenario for a scenario"}}}},
` + requirements.DetailsSchema + `,
"design": {"type": "object", "additionalProperties": false, "required": ["parts", "decisions", "not_needed"], "properties": {
"parts": {"type": "array", "items": {"type": "object", "additionalProperties": false, "required": ["topic", "text", "evidence"], "properties": {
"topic": {"type": "string"}, "text": {"type": "string"}, "evidence": ` + textList + `}}},
"decisions": {"type": "array", "items": {"type": "object", "additionalProperties": false, "required": ["what", "why", "alternatives", "evidence"], "properties": {
"what": {"type": "string"}, "why": {"type": "string"}, "alternatives": ` + textList + `, "evidence": ` + textList + `}}},
"not_needed": {"type": "array", "items": {"type": "object", "additionalProperties": false, "required": ["topic", "why"], "properties": {
"topic": {"type": "string"}, "why": {"type": "string"}}}}}},
"tickets": {"type": "array", "description": "Only changed ones", "items": {
"type": "object", "additionalProperties": false, "required": ["key", "title", "goal", "build", "acceptance", "tests", "not_in"], "properties": {
"key": {"type": "string"}, "title": {"type": "string"}, "goal": {"type": "string"},
"build": ` + textList + `, "acceptance": ` + textList + `, "tests": ` + textList + `, "not_in": ` + textList + `}}},
"questions": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["finding", "title", "text", "recommended"], "properties": {
"finding": {"type": "integer"}, "title": {"type": "string"}, "text": {"type": "string"}, "recommended": {"type": "string"}}}}}}`
)

// requirement is what the model sees of a requirement and can change in it. Go keeps the rest.
type requirement struct {
	ID        string     `json:"id"`
	Epic      string     `json:"epic"` // counts only for a new one
	Name      string     `json:"name"`
	Kind      string     `json:"kind"` // counts only for a new one
	Text      string     `json:"text"`
	Critical  bool       `json:"critical"`
	From      []int      `json:"from"`
	Scenarios []scenario `json:"scenarios"`
	Locked    bool       `json:"locked,omitempty"`    // only in the question
	NoDetail  bool       `json:"no_detail,omitempty"` // only in the question: a person said that nobody needs it

	detail *session.Detail // the entry of details about it, see placeDetails
}

type scenario struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Given []string         `json:"given"`
	When  []string         `json:"when"`
	Then  []string         `json:"then"`
	Of    []plan.Criterion `json:"of"`
	Test  string           `json:"test"`
}

type ticket struct {
	Key        string   `json:"key"`
	Title      string   `json:"title"`
	Goal       string   `json:"goal"`
	Build      []string `json:"build"`
	Acceptance []string `json:"acceptance"`
	Tests      []string `json:"tests"`
	NotIn      []string `json:"not_in"`
	Locked     bool     `json:"locked,omitempty"` // only in the question
}

// design has the entries of the technical design that change, or all of them in the question.
type design struct {
	Parts     []plan.DesignPart     `json:"parts"`
	Decisions []plan.DesignDecision `json:"decisions"`
	NotNeeded []plan.DesignSkip     `json:"not_needed"`
	Locked    []string              `json:"locked,omitempty"` // topics and decisions; only in the question
}

// double is a requirement or a scenario that goes away, and the one that stays and says the same.
type double struct {
	ID    string `json:"id"`
	Stays string `json:"stays"`
}

// answer is what the model returns.
type answer struct {
	Requirements []requirement   `json:"requirements"`
	TakeOut      []double        `json:"take_out"`          // can be missing
	Details      json.RawMessage `json:"details,omitempty"` // can be missing, and refuses nothing
	Design       design          `json:"design"`
	Tickets      []ticket        `json:"tickets"`
	Questions    []struct {
		Finding     int    `json:"finding"`
		Title       string `json:"title"`
		Text        string `json:"text"`
		Recommended string `json:"recommended"`
	} `json:"questions"`

	detailsByID map[string]session.Detail // those of requirements that the answer does not return, see placeDetails
}

type statement struct {
	Number    int    `json:"number"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Confirmed bool   `json:"confirmed"`
}

type epic struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// question is what the model gets.
type question struct {
	Findings      []task             `json:"findings"`
	Messages      []string           `json:"messages"` // only those of the person
	Statements    []statement        `json:"statements"`
	Evidence      []session.Evidence `json:"evidence"`
	OpenQuestions []string           `json:"open_questions"`
	Epics         []epic             `json:"epics"`
	Tickets       []ticket           `json:"tickets"`
	Requirements  []requirement      `json:"requirements"`
	Details       []detail           `json:"details,omitempty"`
	Design        *design            `json:"design,omitempty"`
}

// write asks the model once for an improvement of the best revision and returns the revision with it. An answer that Go
// refuses goes back once. Of a second one the changes stay that Go does not refuse; if there is none, it is errRefused.
func (r *runner) write(ctx context.Context, work []task) (revision, error) {
	ctx, cancel := r.step(ctx)
	defer cancel()
	q := r.questionAbout(work)
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(q); err != nil {
		return revision{}, fmt.Errorf("encode the data for the model: %w", err)
	}
	var next revision
	var second *answer // only if Go could read it
	used, before := 0, r.calls
	request := llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	given, err := llm.Ask(ctx, r.Writer, request, func(a answer) error {
		a.placeDetails()
		if r.calls == before+2 {
			second = &a
		}
		c := r.apply(a, q)
		next, used = c.next, c.used
		return c.err()
	})
	left := 0
	if err != nil && r.failed == nil { // the model answered, and Go did not take it
		rest, ok := r.leaveOut(second, q)
		if !ok {
			r.refused.whole = true
			return revision{}, fmt.Errorf("%w: %w", errRefused, err)
		}
		next, given, left, used, err = rest.next, rest.answer, rest.left, rest.used, nil
	}
	if err != nil {
		return revision{}, err
	}
	r.refused.note(left, used)
	for _, one := range given.Questions {
		about := work[one.Finding-1]
		r.ask(session.Question{Title: one.Title, Text: one.Text, Recommended: one.Recommended}, about.Place, about.Evidence, about.Wrong)
	}
	return next, nil
}

func (r *runner) questionAbout(work []task) question {
	q := question{
		Findings: work, Messages: []string{}, Statements: []statement{}, Evidence: []session.Evidence{}, OpenQuestions: []string{},
		Epics: []epic{}, Tickets: []ticket{}, Requirements: []requirement{},
	}
	for _, m := range r.sess.Messages {
		if m.Role == "person" {
			q.Messages = append(q.Messages, m.Text)
		}
	}
	for _, st := range r.sess.LiveStatements() {
		q.Statements = append(q.Statements, statement{numberOf(st), st.Kind, st.Text, st.Confirmed})
	}
	for _, one := range r.sess.Questions {
		q.OpenQuestions = append(q.OpenQuestions, one.Text)
	}
	q.OpenQuestions = append(q.OpenQuestions, r.sess.Brief.OpenPoints()...)
	for _, e := range r.best.plan.Epics {
		q.Epics = append(q.Epics, epic{e.Key, e.Title})
	}
	for _, t := range r.best.plan.Tickets {
		q.Tickets = append(q.Tickets, ticket{t.Key, t.Title, t.Goal, t.Build, t.Acceptance, t.Tests, t.NotIn, r.sess.HandEdited[t.Key]})
		q.OpenQuestions = append(q.OpenQuestions, t.Open...)
	}
	for _, one := range r.best.spec.Requirements {
		if r.hidden(one) {
			continue
		}
		seen := requirement{
			ID: one.ID, Epic: one.Epic, Name: one.Name, Kind: one.Kind, Text: one.Text, Critical: one.Critical, From: r.sess.Sources(one.From),
			Scenarios: []scenario{}, Locked: one.Edited, NoDetail: r.sess.RefusedDetail(one),
		}
		for _, s := range one.Scenarios {
			seen.Scenarios = append(seen.Scenarios, seenScenario(s))
		}
		q.Requirements = append(q.Requirements, seen)
	}
	q.Details = r.detailsInQuestion()
	if d := r.best.spec.Design; d != nil && !r.closed() {
		q.Evidence = append(q.Evidence, r.best.code.Evidence...)
		seen := design{Parts: d.Parts, Decisions: d.Decisions, NotNeeded: d.NotNeeded}
		for _, part := range d.Parts {
			if r.partLocked(part) {
				seen.Locked = append(seen.Locked, part.Topic)
			}
		}
		for _, one := range d.Decisions {
			if r.sess.DecisionCorrected(one) {
				seen.Locked = append(seen.Locked, one.What)
			}
		}
		for _, skip := range d.NotNeeded {
			if r.sess.SkipCorrected(skip) {
				seen.Locked = append(seen.Locked, skip.Topic)
			}
		}
		q.Design = &seen
	}
	return q
}

func seenScenario(s plan.Scenario) scenario {
	return scenario{s.ID, s.Name, s.Given, s.When, s.Then, s.Of, s.Test}
}

// closed reports whether the model may not have the code of the repo, or not the one on which the design rests. Nobody can
// tell whether a repo without an entry in Code is private, so it counts as closed.
func (r *runner) closed() bool {
	if repo := r.best.code.Repo; repo != "" {
		if code, known := r.sess.Code[repo]; !known || code.Private && !code.Allowed {
			return true
		}
	}
	return r.repoClosed()
}

func (r *runner) repoClosed() bool {
	code := r.sess.Code[r.sess.Repo]
	return code.Private && !code.Allowed
}

// hidden reports whether the model may not see the requirement, because it repeats texts of a closed repo.
func (r *runner) hidden(one plan.Requirement) bool { return !one.IsNew() && r.repoClosed() }

// partLocked is also true for a current state without evidence: Go wrote it, so that no model can invent one.
func (r *runner) partLocked(part plan.DesignPart) bool {
	return r.sess.PartCorrected(part) || part.Topic == plan.TopicCurrentState && len(r.best.code.Evidence) == 0
}

// change is an answer that is put into the best revision. It collects the reasons against it.
type change struct {
	*runner
	a       answer
	next    revision // counts only without a reason
	used    int      // changes of the answer that are in next
	q       question
	source  map[string]bool // every number that stands somewhere in the question
	doubles []double        // what the answer takes out, without the entries that name nothing
	outAt   map[string]int  // where the answer has the entry of doubles with this ID
	givenAt []int           // where the answer has each of the requirements, -1 for one that stays as it is
	about   []entry         // what the next reasons are about
	blamed  []entry         // what all reasons so far are about
	reasons []error
}

func (c *change) refuse(format string, args ...any) {
	c.reasons = append(c.reasons, fmt.Errorf(format, args...))
	c.blamed = append(c.blamed, c.about...)
}

func (c *change) err() error { return errors.Join(c.reasons...) }

// apply puts the improvement into the best revision, or finds every reason against it at once, because the model gets only
// one more try.
func (r *runner) apply(a answer, q question) *change {
	c := &change{runner: r, a: a, q: q, source: map[string]bool{}, outAt: map[string]int{}}
	for _, text := range q.texts() {
		for _, n := range numbersIn(text) {
			c.source[n] = true
		}
	}
	next := r.best
	next.review = nil
	next.plan.Tickets = c.tickets(a.Tickets)
	spec := r.best.spec
	c.takeOut(a.TakeOut)
	spec.Requirements = c.requirements(a.Requirements)
	taken := c.checkTakenOut(spec)
	spec.Design = c.design(a.Design)
	c.checkCriteria(next.plan, spec)
	for i, one := range a.Questions {
		c.about = []entry{{inQuestions, i}}
		if one.Finding < 1 || one.Finding > len(q.Findings) {
			c.refuse("question %d names the finding %d, which does not exist", i+1, one.Finding)
		}
		if blank(one.Title) || blank(one.Text) || blank(one.Recommended) {
			c.refuse("question %d needs a title, a text and a recommended answer", i+1)
		}
	}
	if len(c.reasons) > 0 {
		return c
	}
	c.about = nil

	spec, err := plan.ReplaceSpec(next.plan, r.best.spec, spec, r.sess.LastScenarios)
	if err != nil {
		c.refuse("%w", err)
		return c
	}
	for _, one := range taken {
		c.about = []entry{{inTakeOut, c.outAt[one.ID]}}
		if _, ok := requirementOf(spec, one.Stays); !ok {
			c.refuse("%s cannot stay for %s: it is a plain requirement, which goes away for the worded one with its criteria", one.Stays, one.ID)
		}
	}
	next.spec, next.takenOut = spec, slices.Concat(r.best.takenOut, taken)
	if old, now := plan.Hash(r.best.plan), plan.Hash(next.plan); next.code.Plan == old {
		next.code.Plan = now // the design was looked at together with the new plan
	}
	next.details = c.details(next)
	c.checkWhole(next)
	c.next, c.used = next, c.used+len(c.doubles)
	return c
}

func (c *change) tickets(given []ticket) []plan.Ticket {
	tickets := slices.Clone(c.best.plan.Tickets)
	seen := map[string]bool{}
	for at, g := range given {
		c.about = []entry{{inTickets, at}}
		i := slices.IndexFunc(tickets, func(t plan.Ticket) bool { return t.Key == g.Key })
		if i < 0 || seen[g.Key] {
			c.about = c.ticketEntries(g.Key) // nobody knows which of two counts
			c.refuse("the ticket %q is not in the plan, or you return it twice: return only changed tickets, each once", g.Key)
			continue
		}
		seen[g.Key] = true
		old, t := tickets[i], tickets[i]
		t.Title, t.Goal = strings.TrimSpace(g.Title), strings.TrimSpace(g.Goal)
		t.Build, t.Acceptance, t.Tests, t.NotIn = filled(g.Build), filledAsIs(g.Acceptance, old.Acceptance), filled(g.Tests), filled(g.NotIn)
		if reflect.DeepEqual(t, old) {
			continue
		}
		name := fmt.Sprintf("the ticket %q", g.Key)
		if c.sess.HandEdited[g.Key] {
			c.refuse("%s was corrected by a person: leave it out", name)
			continue
		}
		for _, text := range old.Acceptance {
			if !blank(text) && !slices.Contains(t.Acceptance, text) {
				c.refuse("%s lost the criterion %q: every criterion stays word for word", name, text)
			}
		}
		for _, text := range old.Build {
			if strings.HasPrefix(text, "Assumption: ") && !slices.Contains(t.Build, strings.TrimSpace(text)) {
				c.refuse("%s lost %q: an assumption stays word for word", name, text)
			}
		}
		if t.Title == "" || t.Goal == "" || len(t.Build) == 0 || len(t.Tests) < min(1, len(old.Tests)) || len(t.NotIn) < min(1, len(old.NotIn)) {
			c.refuse("%s lost one of its texts: return the whole ticket", name)
		}
		c.keepSmall(name, "things to build", old.Build, t.Build, readiness.MaxBuild)
		c.keepSmall(name, "acceptance criteria", old.Acceptance, t.Acceptance, readiness.MaxAcceptance)
		c.keepStatements(name, textsOfTicket(old), textsOfTicket(t))
		c.keepNumbers(name, []string{old.Title, old.Goal}, []string{t.Title, t.Goal}, false)
		c.keepNumbers(name, old.Build, t.Build, false)
		c.keepNumbers(name, old.Acceptance, t.Acceptance, false)
		c.keepNumbers(name, old.NotIn, t.NotIn, false)
		c.keepNumbers(name, old.Tests, t.Tests, true)
		tickets[i] = t
		c.used++
	}
	return tickets
}

// keepSmall refuses a list that is over the limit, unless the old one had as many entries or more.
func (c *change) keepSmall(name, what string, old, next []string, limit int) {
	if before, n := len(filled(old)), len(filled(next)); n > limit && n > before {
		c.refuse("%s is too large with %d %s: at most %d are allowed, and it had %d", name, n, what, limit, before)
	}
}

// requirements returns those of the best revision with the changes, and without what the answer takes out.
func (c *change) requirements(given []requirement) []plan.Requirement {
	all := []plan.Requirement{}
	for _, one := range c.best.spec.Requirements {
		if c.goes(one.ID) {
			continue
		}
		one.Scenarios = slices.DeleteFunc(slices.Clone(one.Scenarios), func(s plan.Scenario) bool { return c.goes(s.ID) })
		all, c.givenAt = append(all, one), append(c.givenAt, -1)
	}
	seen := map[string]bool{}
	for i, g := range given {
		c.about = []entry{{inRequirements, i}}
		if c.goes(g.ID) {
			continue // whatever it says, it goes away
		}
		g.Scenarios = slices.DeleteFunc(slices.Clone(g.Scenarios), func(s scenario) bool { return c.goes(s.ID) })
		var old plan.Requirement
		at := slices.IndexFunc(all, func(one plan.Requirement) bool { return g.ID != "" && one.ID == g.ID })
		if g.ID != "" {
			if at < 0 || seen[g.ID] || c.hidden(all[at]) {
				c.about = c.requirementsNamed(g.ID)
				c.refuse("the requirement %q does not exist, or you return it twice: leave the id of a new one empty", g.ID)
				continue
			}
			seen[g.ID] = true
			old = all[at]
		}
		one := c.requirement(old, g)
		switch {
		case at < 0:
			if !slices.ContainsFunc(c.q.Epics, func(e epic) bool { return e.Key == g.Epic }) {
				c.refuse("the new requirement %q names the epic %q, which does not exist", g.Name, g.Epic)
			}
			all, c.givenAt = append(all, one), append(c.givenAt, i)
			c.used++
		case reflect.DeepEqual(tidy(one), tidy(old)):
		case old.Edited:
			c.refuse("the requirement %s was corrected by a person: leave it out", g.ID)
		default:
			all[at], c.givenAt[at] = one, i
			c.used++
		}
	}
	return all
}

// goes reports whether the answer takes out the requirement or the scenario with this number.
func (c *change) goes(id string) bool {
	return slices.ContainsFunc(c.doubles, func(d double) bool { return d.ID == id })
}

// takeOut notes what goes away. It refuses an entry that names nothing, that a person corrected on one of its sides, or
// without one that stays.
func (c *change) takeOut(given []double) {
	for i, d := range given {
		c.about = []entry{{inTakeOut, i}}
		d.ID, d.Stays = strings.TrimSpace(d.ID), strings.TrimSpace(d.Stays)
		gone, one, ok := c.numbered(d.ID)
		kept, other, found := c.numbered(d.Stays)
		switch {
		case !ok || !found:
			c.refuse("take_out names %q and %q: both have to be numbers of requirements or scenarios that exist", d.ID, d.Stays)
			continue
		case d.ID == d.Stays || (one == nil) != (other == nil):
			c.refuse("%s cannot stay for %s: name another requirement for a requirement, and another scenario for a scenario", d.Stays, d.ID)
			continue
		case c.goes(d.ID):
			c.about = append(c.about, entry{inTakeOut, c.outAt[d.ID]}) // nobody knows which of the two counts
			c.refuse("take_out has %s twice", d.ID)
			continue
		case gone.Edited:
			c.refuse("%s was corrected by a person: it is not taken out", d.ID)
		case kept.Edited:
			c.refuse("%s was corrected by a person: nothing is taken out for it", d.Stays)
		case !gone.IsNew():
			c.refuse("%s changes what the repo has already: it is not taken out", d.ID)
		}
		c.doubles, c.outAt[d.ID] = append(c.doubles, d), i
	}
	for _, d := range c.doubles {
		c.about = []entry{{inTakeOut, c.outAt[d.ID]}}
		if kept, _, _ := c.numbered(d.Stays); !c.goesWhole(d) && (c.goes(d.Stays) || c.goes(kept.ID)) {
			c.refuse("%s cannot stay for %s: it is taken out too", d.Stays, d.ID)
		}
	}
}

// goesWhole reports whether d is a scenario whose whole requirement goes away, so that the entry of that one counts.
func (c *change) goesWhole(d double) bool {
	r, s, _ := c.numbered(d.ID)
	return s != nil && c.goes(r.ID)
}

// numbered returns the requirement of the best revision with this number. For the number of a scenario it returns the
// scenario too. What the model may not see does not exist for it.
func (c *change) numbered(id string) (plan.Requirement, *plan.Scenario, bool) {
	for _, r := range c.best.spec.Requirements {
		if c.hidden(r) || id == "" {
			continue
		}
		if r.ID == id {
			return r, nil, true
		}
		for i := range r.Scenarios {
			if r.Scenarios[i].ID == id {
				return r, &r.Scenarios[i], true
			}
		}
	}
	return plan.Requirement{}, nil, false
}

// checkTakenOut refuses what would be lost with the things that go away: a criterion, a statement in from, or the words of a
// confirmed statement. It returns the requirements among them, and the ones that stay for them get as critical as they were.
func (c *change) checkTakenOut(spec plan.Spec) []TakenOut {
	taken := []TakenOut{}
	after := carried(spec)
	for _, d := range c.doubles {
		if c.goesWhole(d) {
			continue
		}
		c.about = []entry{{inTakeOut, c.outAt[d.ID]}}
		gone, one, _ := c.numbered(d.ID)
		kept, _, _ := c.numbered(d.Stays)
		at := slices.IndexFunc(spec.Requirements, func(r plan.Requirement) bool { return r.ID == kept.ID })
		if at < 0 {
			continue // it is taken out too, which takeOut refused
		}
		kept = spec.Requirements[at]
		old, next, scenarios := textsOf(gone), textsOf(kept), gone.Scenarios
		if one != nil {
			rest, _ := requirementOf(spec, gone.ID)
			old, next, scenarios = textsOfScenario(*one), append(next, textsOf(rest)...), []plan.Scenario{*one}
		}
		criteria := []plan.Criterion{}
		for _, s := range scenarios {
			for _, of := range s.Of {
				if slices.Contains(criteria, of) {
					continue
				}
				criteria = append(criteria, of)
				if !after[of] {
					c.refuse("without %s no scenario names the criterion %q of the ticket %q: name it in of of one that stays", d.ID, of.Text, of.Ticket)
				}
			}
		}
		c.keepStatements("taking out "+d.ID, old, next)
		if one != nil {
			continue
		}
		for _, n := range c.sess.Sources(gone.From) {
			if !slices.Contains(c.sess.Sources(kept.From), n) {
				c.refuse("%s has the statement %d in from, and %s does not: add it there if it says that too, or leave %s in", d.ID, n, d.Stays, d.ID)
			}
		}
		spec.Requirements[at].Critical = kept.Critical || gone.Critical
		taken = append(taken, TakenOut{ID: d.ID, Stays: d.Stays, Criteria: criteria})
	}
	return taken
}

func requirementOf(spec plan.Spec, id string) (plan.Requirement, bool) {
	for _, r := range spec.Requirements {
		if r.ID == id {
			return r, true
		}
	}
	return plan.Requirement{}, false
}

// requirement puts the words of the model into the old requirement, which has no ID if there is none.
func (c *change) requirement(old plan.Requirement, g requirement) plan.Requirement {
	isNew := old.ID == ""
	name := "the requirement " + old.ID
	if isNew {
		name = fmt.Sprintf("the new requirement %q", g.Name)
	}
	one := old
	one.Text, one.From = strings.TrimSpace(g.Text), c.storedSources(old.From, g.From)
	one.Critical = old.Critical || g.Critical // nothing gets less important, or a check would pass by it
	if old.IsNew() {
		one.Name = oneLine(g.Name) // the repo knows every other one by its name
	}
	if isNew {
		one.Epic, one.Kind = g.Epic, g.Kind
	}

	live := map[int]bool{}
	before, after := c.sess.Sources(old.From), c.sess.Sources(one.From)
	for _, st := range c.q.Statements {
		live[st.Number] = true
		if slices.Contains(before, st.Number) && !slices.Contains(after, st.Number) {
			c.refuse("%s lost the statement %d in from: its numbers stay", name, st.Number)
		}
	}
	for _, n := range one.From {
		if !live[n] && !slices.Contains(old.From, n) {
			c.refuse("%s names the statement %d, which does not exist", name, n)
		}
	}

	one.Scenarios = []plan.Scenario{}
	for _, s := range g.Scenarios {
		i := slices.IndexFunc(old.Scenarios, func(was plan.Scenario) bool { return s.ID != "" && was.ID == s.ID })
		if i < 0 && s.ID != "" {
			c.refuse("%s has no scenario %q: leave the id of a new one empty", name, s.ID)
			continue
		}
		next := plan.Scenario{ID: s.ID, Name: oneLine(s.Name), Given: filled(s.Given), When: filled(s.When), Then: filled(s.Then), Of: s.Of, Test: oneLine(s.Test)}
		if i >= 0 {
			was := old.Scenarios[i]
			same := slices.Equal(filled(was.Given), next.Given) && slices.Equal(filled(was.When), next.When) && slices.Equal(filled(was.Then), next.Then)
			next.Plain = was.Plain && same // the same steps are still those that Go made
			c.keepNumbers("the scenario "+s.ID, slices.Concat([]string{was.Name}, was.Then), slices.Concat([]string{next.Name}, next.Then), false)
			c.keepNumbers("the scenario "+s.ID, slices.Concat([]string{was.Test}, was.Given, was.When), slices.Concat([]string{next.Test}, next.Given, next.When), true)
			if !blank(was.Test) && next.Test == "" {
				c.refuse("the scenario %s lost its test", s.ID)
			}
		} else {
			c.keepNumbers(name, nil, slices.Concat([]string{next.Name}, next.Then), false)
		}
		one.Scenarios = append(one.Scenarios, next)
	}
	for _, was := range old.Scenarios {
		if !slices.ContainsFunc(one.Scenarios, func(s plan.Scenario) bool { return s.ID == was.ID }) {
			c.refuse("%s lost the scenario %s: return all of its scenarios", name, was.ID)
		}
	}
	c.keepNumbers(name, []string{old.Name, old.Text}, []string{one.Name, one.Text}, false)
	c.keepStatements(name, textsOf(old), textsOf(one))
	return one
}

// storedSources returns the sources that the model gave, but with the old numbers where the requirement has them: the model
// sees the numbers that count now, and what is stored is not rewritten because of that.
func (c *change) storedSources(old, given []int) []int {
	now := c.sess.Sources(old)
	switch {
	case slices.Equal(now, old):
		return slices.Clone(given)
	case slices.Equal(now, given):
		return slices.Clone(old)
	}
	from := []int{}
	add := func(n int) {
		if !slices.Contains(from, n) {
			from = append(from, n)
		}
	}
	for _, n := range given {
		if !slices.Contains(now, n) {
			add(n)
		}
		for _, was := range old {
			if c.sess.Sources([]int{was})[0] == n {
				add(was)
			}
		}
	}
	return from
}

func (c *change) design(given design) *plan.Design {
	if len(given.Parts)+len(given.Decisions)+len(given.NotNeeded) == 0 {
		return c.best.spec.Design
	}
	if c.q.Design == nil {
		c.about = c.designEntries("")
		c.refuse("there is no design that you could change: leave its lists empty")
		return c.best.spec.Design
	}
	d := *c.best.spec.Design
	d.Parts, d.Decisions, d.NotNeeded = slices.Clone(d.Parts), slices.Clone(d.Decisions), slices.Clone(d.NotNeeded)
	seen := map[string]bool{}
	once := func(name string) bool {
		if seen[name] {
			c.refuse("the design has %s twice", name)
		}
		defer func() { seen[name] = true }()
		return !seen[name]
	}

	for at, part := range given.Parts {
		c.about = []entry{{inParts, at}}
		part.Text, part.Evidence = strings.TrimSpace(part.Text), filled(part.Evidence)
		name := fmt.Sprintf("the part %q of the design", part.Topic)
		if !once(name) {
			continue
		}
		i := slices.IndexFunc(d.Parts, func(was plan.DesignPart) bool { return was.Topic == part.Topic })
		if i < 0 {
			if slices.ContainsFunc(d.NotNeeded, func(skip plan.DesignSkip) bool { return skip.Topic == part.Topic && c.sess.SkipCorrected(skip) }) {
				c.refuse("a person wrote why %q does not apply: leave it out", part.Topic)
				continue
			}
			d.NotNeeded = slices.DeleteFunc(d.NotNeeded, func(skip plan.DesignSkip) bool { return skip.Topic == part.Topic })
			c.keepNumbers(name, nil, []string{part.Text}, false)
			d.Parts = append(d.Parts, part)
			c.used++
			continue
		}
		was := d.Parts[i]
		if was.Text == part.Text && slices.Equal(was.Evidence, part.Evidence) {
			continue
		}
		if c.partLocked(was) {
			c.refuse("%s is locked: leave it out", name)
			continue
		}
		if part.Text == "" {
			c.refuse("%s lost its text", name)
		}
		c.keepNumbers(name, []string{was.Text}, []string{part.Text}, false)
		c.keepStatements(name, []string{was.Text}, []string{part.Text})
		d.Parts[i] = part
		c.used++
	}
	for at, one := range given.Decisions {
		c.about = []entry{{inDecisions, at}}
		one.What, one.Why, one.Alternatives, one.Evidence = strings.TrimSpace(one.What), strings.TrimSpace(one.Why), filled(one.Alternatives), filled(one.Evidence)
		name := fmt.Sprintf("the decision %q of the design", one.What)
		if !once(name) {
			continue
		}
		i := slices.IndexFunc(d.Decisions, func(was plan.DesignDecision) bool { return strings.TrimSpace(was.What) == one.What })
		if i < 0 {
			c.keepNumbers(name, nil, append([]string{one.What, one.Why}, one.Alternatives...), false)
			d.Decisions = append(d.Decisions, one)
			c.used++
			continue
		}
		was := d.Decisions[i]
		one.What = was.What
		if was.Why == one.Why && slices.Equal(was.Alternatives, one.Alternatives) && slices.Equal(was.Evidence, one.Evidence) {
			continue
		}
		if c.sess.DecisionCorrected(was) {
			c.refuse("%s was corrected by a person: leave it out", name)
			continue
		}
		before, after := textsOfDecision(was), textsOfDecision(one)
		c.keepNumbers(name, before, after, false)
		c.keepStatements(name, before, after)
		d.Decisions[i] = one
		c.used++
	}
	for at, skip := range given.NotNeeded {
		c.about = []entry{{inNotNeeded, at}}
		skip.Why = strings.TrimSpace(skip.Why)
		name := fmt.Sprintf("the topic %q that does not apply", skip.Topic)
		if !once(name) {
			continue
		}
		if slices.ContainsFunc(d.Parts, func(part plan.DesignPart) bool { return part.Topic == skip.Topic }) {
			c.refuse("the design has a part about %q: it cannot be called not needed", skip.Topic)
			continue
		}
		i := slices.IndexFunc(d.NotNeeded, func(was plan.DesignSkip) bool { return was.Topic == skip.Topic })
		if i < 0 {
			c.keepNumbers(name, nil, []string{skip.Why}, false)
			d.NotNeeded = append(d.NotNeeded, skip)
			c.used++
			continue
		}
		was := d.NotNeeded[i]
		if was.Why == skip.Why {
			continue
		}
		if c.sess.SkipCorrected(was) {
			c.refuse("%s was corrected by a person: leave it out", name)
			continue
		}
		c.keepNumbers(name, []string{was.Why}, []string{skip.Why}, false)
		c.keepStatements(name, []string{was.Why}, []string{skip.Why})
		d.NotNeeded[i] = skip
		c.used++
	}
	return &d
}

// checkCriteria wants a scenario for each criterion that had one before and for each new one.
func (c *change) checkCriteria(p plan.Plan, spec plan.Spec) {
	before, after := carried(c.best.spec), carried(spec)
	exists := map[plan.Criterion]bool{}
	old := map[plan.Criterion]bool{}
	for _, t := range c.best.plan.Tickets {
		for _, text := range t.Acceptance {
			old[plan.Criterion{Ticket: t.Key, Text: text}] = true
		}
	}
	for _, t := range p.Tickets {
		for _, text := range t.Acceptance {
			one := plan.Criterion{Ticket: t.Key, Text: text}
			exists[one] = true
			if !blank(text) && !after[one] && (before[one] || !old[one]) {
				c.about = c.without(one)
				if !old[one] {
					c.about = c.ticketEntries(t.Key)
				}
				c.refuse("no scenario carries the criterion %q of the ticket %q: name it in of, word for word", text, t.Key)
			}
		}
	}
	for i, r := range spec.Requirements {
		c.about = c.requirementEntry(i)
		for _, s := range r.Scenarios {
			for _, one := range s.Of {
				if !exists[one] && !before[one] {
					c.refuse("a scenario of %q names the criterion %q, which the ticket %q does not have", r.Name, one.Text, one.Ticket)
				}
			}
		}
	}
}

func carried(spec plan.Spec) map[plan.Criterion]bool {
	all := map[plan.Criterion]bool{}
	for _, r := range spec.Requirements {
		for _, s := range r.Scenarios {
			for _, one := range s.Of {
				all[one] = true
			}
		}
	}
	return all
}

// checkWhole refuses a revision with a problem of form that the best one does not have.
func (c *change) checkWhole(next revision) {
	problems := func(rev revision) []plan.Problem {
		all := append(plan.Check(rev.plan, plan.Input{InScope: c.sess.Brief.InScope}), plan.CheckSpec(rev.plan, rev.spec)...)
		if rev.spec.Design != nil {
			known := []string{}
			for _, e := range rev.code.Evidence {
				known = append(known, e.ID)
			}
			all = append(all, plan.CheckDesignEvidence(*rev.spec.Design, known)...)
		}
		return all
	}
	old := problems(c.best)
	for _, problem := range problems(next) {
		if !slices.Contains(old, problem) {
			c.about = c.entriesAt(next.spec, problem.Key, problem.Text)
			c.refuse("%s: %s", problem.Key, problem.Text)
		}
	}
	files := func(rev revision) []quality.Reason {
		for _, check := range quality.MandatoryChecks(c.at(rev), &c.Rubric) {
			if check.Name == quality.MustFiles {
				return check.Reasons
			}
		}
		return nil
	}
	if len(c.reasons) == 0 && len(files(c.best)) == 0 {
		for _, reason := range files(next) {
			c.about = c.entriesAt(next.spec, reason.Place, reason.Text)
			c.refuse("%s", reason.Text)
		}
	}
}

// keepStatements refuses a change that takes a confirmed statement out of the texts in which it stands word for word.
func (c *change) keepStatements(name string, old, next []string) {
	for _, st := range lostStatements(c.sess.ConfirmedStatements(), old, next) {
		c.refuse("%s changes the confirmed statement %q: it stays word for word", name, st.Text)
	}
}

// lostStatements returns the statements that stand word for word in old and not in next.
func lostStatements(statements []session.Statement, old, next []string) []session.Statement {
	before, after := words(strings.Join(old, "\n")), words(strings.Join(next, "\n"))
	lost := []session.Statement{}
	for _, st := range statements {
		if text := words(st.Text); text != "" && hasWords(before, text) && !hasWords(after, text) {
			lost = append(lost, st)
		}
	}
	return lost
}

// ErrConfirmedMeanwhile means that the result of a run words a statement in another way that was confirmed during the run.
var ErrConfirmedMeanwhile = errors.New("a decision was confirmed meanwhile")

// CheckConfirmed compares the result of a run with the statements that are confirmed now, by the rule that each improvement
// keeps for those that it knows. before is the session with which the run began: what was confirmed there is no news.
func CheckConfirmed(before *session.Session, result *Result, confirmed []session.Statement) error {
	known := before.ConfirmedStatements()
	fresh := []session.Statement{}
	for _, st := range confirmed {
		if !slices.ContainsFunc(known, func(old session.Statement) bool { return words(old.Text) == words(st.Text) }) {
			fresh = append(fresh, st)
		}
	}
	if !result.Changed || len(fresh) == 0 || before.Plan == nil {
		return nil
	}
	next := textsByPlace(result.Plan, result.Spec)
	for _, one := range slices.Backward(result.TakenOut) { // from the last one, because what stayed first can be taken out later
		next[placeOf(one.ID)] = next[placeOf(one.Stays)]
	}
	for place, old := range textsByPlace(*before.Plan, before.Specs[plan.Hash(*before.Plan)]) {
		if lost := lostStatements(fresh, old, next[place]); len(lost) > 0 {
			return fmt.Errorf("%w: %s changes %q", ErrConfirmedMeanwhile, place, lost[0].Text)
		}
	}
	return nil
}

// textsByPlace returns the texts of each ticket, requirement and entry of the design. A topic is one place, whether the
// design has a part about it or says why it does not apply.
func textsByPlace(p plan.Plan, spec plan.Spec) map[string][]string {
	places := map[string][]string{}
	for _, t := range p.Tickets {
		places["the ticket "+t.Key] = textsOfTicket(t)
	}
	for _, one := range spec.Requirements {
		places[placeOf(one.ID)] = textsOf(one)
	}
	if spec.Design == nil {
		return places
	}
	add := func(place string, texts ...string) { places[place] = append(places[place], texts...) }
	for _, part := range spec.Design.Parts {
		add("the topic "+part.Topic, part.Text)
	}
	for _, skip := range spec.Design.NotNeeded {
		add("the topic "+skip.Topic, skip.Why)
	}
	for _, one := range spec.Design.Decisions {
		add("the decision "+strings.TrimSpace(one.What), textsOfDecision(one)...)
	}
	return places
}

func placeOf(requirement string) string { return "the requirement " + requirement }

// hasWords reports whether part stands in text as whole words. Both come from words.
func hasWords(text, part string) bool { return strings.Contains(" "+text+" ", " "+part+" ") }

// keepNumbers refuses a change that loses a number, or that has one from nowhere. An example may have a new one.
func (c *change) keepNumbers(name string, old, next []string, example bool) {
	left := numbersIn(strings.Join(next, "\n"))
	for _, n := range numbersIn(strings.Join(old, "\n")) {
		i := slices.Index(left, n)
		if i < 0 {
			c.refuse("%s lost the number %s: each number stays as it is", name, n)
			continue
		}
		left = slices.Delete(left, i, i+1)
	}
	for _, n := range left {
		if !example && !c.source[n] {
			c.refuse("%s has the number %s, which nobody said: leave it open, or ask", name, n)
		}
	}
}

var number = regexp.MustCompile(`\p{Nd}+(?:[.,:]\p{Nd}+)*`)

func numbersIn(text string) []string { return number.FindAllString(text, -1) }

// texts returns what the model may take numbers from. What the findings say comes from a model or from a rule, so a
// number in them counts only if it stands somewhere else too.
func (q question) texts() []string {
	texts := slices.Clone(q.Messages)
	for _, st := range q.Statements {
		texts = append(texts, st.Text)
	}
	for _, e := range q.Evidence {
		texts = append(texts, e.Quote, e.Says)
	}
	for _, t := range q.Tickets {
		texts = append(texts, t.Title, t.Goal)
		texts = slices.Concat(texts, t.Build, t.Acceptance, t.NotIn)
	}
	for _, r := range q.Requirements {
		texts = append(texts, r.Name, r.Text)
		for _, s := range r.Scenarios {
			texts = append(append(texts, s.Name), s.Then...)
		}
	}
	if q.Design != nil {
		for _, part := range q.Design.Parts {
			texts = append(texts, part.Text)
		}
		for _, one := range q.Design.Decisions {
			texts = append(append(texts, one.What, one.Why), one.Alternatives...)
		}
	}
	return texts
}

// textsOfTicket leaves the criteria out, because each of them stays word for word anyway.
func textsOfTicket(t plan.Ticket) []string {
	return slices.Concat([]string{t.Title, t.Goal}, t.Build, t.Tests, t.NotIn)
}

func textsOfDecision(d plan.DesignDecision) []string {
	return append([]string{d.Why}, d.Alternatives...)
}

func textsOf(r plan.Requirement) []string {
	texts := []string{r.Name, r.Text}
	for _, s := range r.Scenarios {
		texts = append(texts, textsOfScenario(s)...)
	}
	return texts
}

func textsOfScenario(s plan.Scenario) []string {
	return slices.Concat([]string{s.Name}, s.Given, s.When, s.Then)
}

// tidy makes a requirement comparable with one that the model returned unchanged.
func tidy(r plan.Requirement) plan.Requirement {
	r.Name, r.Text, r.From = oneLine(r.Name), strings.TrimSpace(r.Text), append([]int{}, r.From...)
	r.Scenarios = append([]plan.Scenario{}, r.Scenarios...)
	for i := range r.Scenarios {
		s := &r.Scenarios[i]
		s.Name, s.Test = oneLine(s.Name), oneLine(s.Test)
		s.Given, s.When, s.Then = filled(s.Given), filled(s.When), filled(s.Then)
		s.Of = append([]plan.Criterion{}, s.Of...)
	}
	return r
}

// numberOf returns 4 for S4.
func numberOf(st session.Statement) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(st.ID, "S")) // Go gave the ID
	return n
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// filled returns the texts that are not blank, trimmed. It never returns nil.
func filled(list []string) []string {
	out := []string{}
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// filledAsIs is filled, but a text that stands in old keeps its spaces, because a criterion counts character by character.
func filledAsIs(list, old []string) []string {
	out := []string{}
	for _, s := range list {
		if i := slices.IndexFunc(old, func(was string) bool { return strings.TrimSpace(was) == strings.TrimSpace(s) }); i >= 0 {
			s = old[i]
		} else {
			s = strings.TrimSpace(s)
		}
		if !blank(s) {
			out = append(out, s)
		}
	}
	return out
}
