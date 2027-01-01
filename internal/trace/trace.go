// Package trace follows each statement of the person to its requirement, scenario, ticket, test and issue, and
// names what is missing, double or left alone. It asks no model and changes nothing.
package trace

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// Kinds of gaps.
const (
	NotSpecified  = "not_specified"  // a confirmed statement without the requirement that it needs
	NotBuilt      = "not_built"      // a requirement without a ticket
	NotTested     = "not_tested"     // a scenario without a test
	WithoutSource = "without_source" // a requirement, scenario, ticket or criterion that nothing leads to
	Unknown       = "unknown"        // a link to nothing
	Double        = "double"         // two requirements with the same words, or with the same criterion
	NotPublished  = "not_published"  // a ticket without an issue, after publishing
)

// belowText is what plan.Complete writes in place of a criterion that is too long. It says nothing by itself, so two
// requirements with it are not the same.
const belowText = "The system SHALL meet the criterion in the scenario below."

// Trace is what Of finds. Its lists are never nil.
type Trace struct {
	Links   []Link `json:"links"`
	Gaps    []Gap  `json:"gaps"`
	Needed  int    `json:"needed"`  // how many statements need a requirement
	Covered int    `json:"covered"` // how many of them lead to a ticket and a test on one path
}

// Link is one path from a statement to an issue, as far as it goes. What is missing on it is empty.
type Link struct {
	Statement   string `json:"statement"`   // S1
	Requirement string `json:"requirement"` // R1
	Scenario    string `json:"scenario"`    // R1.1
	Ticket      string `json:"ticket"`      // its key
	Test        string `json:"test"`        // of the scenario
	Issue       int    `json:"issue"`       // number of the issue of the ticket, 0 without one
}

// Gap is one place where the trace is broken.
type Gap struct {
	Kind     string   `json:"kind"`
	Numbers  []string `json:"numbers"`  // of statements, requirements, scenarios and issues, and keys of tickets
	Text     string   `json:"text"`     // a sentence that says what to do
	Critical bool     `json:"critical"` // it touches a critical requirement, the outcome or a decision
}

// tracer holds what is known while Of works.
type tracer struct {
	sess     *session.Session
	plan     plan.Plan
	spec     plan.Spec
	tickets  map[string]bool
	criteria map[plan.Criterion]bool
	carried  map[plan.Criterion]bool
	named    map[string]bool           // keys of tickets that a scenario names, also of missing ones
	critical map[string]bool           // those that a critical requirement names
	excused  map[string]string         // number of a decision that needs no requirement -> why
	details  map[string]session.Detail // careful details, which need no source, by the number of the requirement
	trace    Trace
}

// Of returns the links and the gaps of the present plan with its specification. Without one of them it is empty.
// The gaps come in a fixed order: statements, requirements, doubles, tickets, issues.
func Of(sess *session.Session) Trace {
	t := &tracer{
		sess: sess, tickets: map[string]bool{}, criteria: map[plan.Criterion]bool{}, carried: map[plan.Criterion]bool{},
		named: map[string]bool{}, critical: map[string]bool{}, trace: Trace{Links: []Link{}, Gaps: []Gap{}},
	}
	if sess.Plan == nil {
		return t.trace
	}
	spec, ok := sess.Specs[plan.Hash(*sess.Plan)]
	if !ok {
		return t.trace
	}
	spec = sess.FollowSpec(spec)
	t.plan, t.spec, t.excused, t.details = *sess.Plan, spec, sess.WithoutRequirement(spec), sess.CarefulDetails(spec)
	for _, ticket := range t.plan.Tickets {
		t.tickets[ticket.Key] = true
		for _, text := range ticket.Acceptance {
			if strings.TrimSpace(text) != "" {
				t.criteria[plan.Criterion{Ticket: ticket.Key, Text: text}] = true
			}
		}
	}
	for _, r := range spec.Requirements {
		for _, s := range r.Scenarios {
			for _, c := range s.Of {
				t.carried[c], t.named[c.Ticket] = true, true
				t.critical[c.Ticket] = t.critical[c.Ticket] || t.isCritical(r)
			}
		}
	}

	t.link()
	t.checkStatements()
	for _, r := range spec.Requirements {
		t.checkRequirement(r)
	}
	t.checkDoubles()
	t.checkTickets()
	t.checkIssues()
	return t.trace
}

func (t *tracer) gap(kind string, critical bool, numbers []string, format string, args ...any) {
	t.trace.Gaps = append(t.trace.Gaps, Gap{Kind: kind, Numbers: numbers, Text: fmt.Sprintf(format, args...), Critical: critical})
}

// link writes the paths: by statement, then those of requirements without one, then the tickets that no requirement names.
func (t *tracer) link() {
	from := map[int][]plan.Requirement{} // number of a statement -> its requirements
	var alone []plan.Requirement
	for _, r := range t.spec.Requirements {
		sourced := false
		for _, n := range unique(r.From) {
			if _, ok := t.statement(n); ok {
				from[n] = append(from[n], r)
				sourced = true
			}
		}
		if !sourced {
			alone = append(alone, r)
		}
	}
	needed := map[string]bool{}
	for _, st := range t.sess.ConfirmedStatements() {
		if t.needsRequirement(st) {
			needed[st.ID] = true
			if n, err := strconv.Atoi(strings.TrimPrefix(st.ID, "S")); err == nil {
				if _, ok := from[n]; !ok {
					from[n] = nil // it gets a link of its own, also without a requirement
				}
			}
		}
	}
	t.trace.Needed = len(needed)
	for _, n := range slices.Sorted(maps.Keys(from)) {
		id := statementID(n)
		if len(from[n]) == 0 {
			t.trace.Links = append(t.trace.Links, Link{Statement: id})
		}
		covered := false
		for _, r := range from[n] {
			for _, l := range t.paths(r) {
				l.Statement = id
				t.trace.Links = append(t.trace.Links, l)
				covered = covered || l.Ticket != "" && l.Test != ""
			}
		}
		if covered && needed[id] {
			t.trace.Covered++
		}
	}
	for _, r := range alone {
		t.trace.Links = append(t.trace.Links, t.paths(r)...)
	}
	for _, ticket := range t.plan.Tickets {
		if !t.named[ticket.Key] {
			t.trace.Links = append(t.trace.Links, Link{Ticket: ticket.Key, Issue: t.sess.Issues[ticket.Key].Number})
		}
	}
}

// paths returns the ways from a requirement on, at least one.
func (t *tracer) paths(r plan.Requirement) []Link {
	var links []Link
	for _, s := range r.Scenarios {
		link := Link{Requirement: r.ID, Scenario: s.ID, Test: strings.TrimSpace(s.Test)}
		found := false
		for _, key := range ticketsOf(s) {
			if t.tickets[key] {
				link.Ticket, link.Issue, found = key, t.sess.Issues[key].Number, true
				links = append(links, link)
			}
		}
		if !found {
			links = append(links, link)
		}
	}
	if len(links) == 0 {
		return []Link{{Requirement: r.ID}}
	}
	return links
}

func (t *tracer) checkStatements() {
	specified := map[string]bool{}
	for _, r := range t.spec.Requirements {
		for _, n := range r.From {
			specified[statementID(n)] = true
		}
	}
	for _, st := range t.sess.ConfirmedStatements() {
		if t.needsRequirement(st) && !specified[st.ID] {
			t.gap(NotSpecified, isWeighty(st), []string{st.ID}, "Write a requirement for %s, or name %s as the source of one that fits: no requirement says %q.", st.ID, st.ID, st.Text)
		}
	}
}

func (t *tracer) checkRequirement(r plan.Requirement) {
	critical := t.isCritical(r)
	for _, n := range unique(r.From) {
		id := statementID(n)
		if _, ok := t.statement(n); ok {
			continue
		}
		if st, ok := t.sess.Statements[id]; ok {
			t.gap(Unknown, critical || isWeighty(st), []string{r.ID, id}, "Take %s out of the sources of %s, or change the requirement: the statement %q is not in the brief any more.", id, r.ID, st.Text)
		} else {
			t.gap(Unknown, critical, []string{r.ID, id}, "Correct the sources of %s: the statement %s does not exist.", r.ID, id)
		}
	}

	var missing []string // keys that the scenarios name and the plan does not have
	built := false
	for _, s := range r.Scenarios {
		for _, key := range ticketsOf(s) {
			if t.tickets[key] {
				built = true
			} else {
				missing = append(missing, strconv.Quote(key))
			}
		}
	}
	// What leads to no ticket at all is one gap, and not one more for each scenario.
	switch {
	case built:
		if _, isDetail := t.details[r.ID]; len(r.From) == 0 && !isDetail {
			t.gap(WithoutSource, critical, []string{r.ID}, "Name the statement on which %s rests, or take the requirement out: nobody is known to have asked for it.", r.ID)
		}
		for _, s := range r.Scenarios {
			t.checkCriteria(s, critical)
		}
	case len(missing) > 0:
		t.gap(NotBuilt, critical, []string{r.ID}, "Add a ticket that builds %s, or take the requirement out: the plan does not have the ticket that it names, %s.", r.ID, strings.Join(unique(missing), ", "))
	default:
		t.gap(NotBuilt, critical, []string{r.ID}, "Add a ticket that builds %s, or take the requirement out: no ticket does.", r.ID)
	}
	for _, s := range r.Scenarios {
		if strings.TrimSpace(s.Test) == "" {
			t.gap(NotTested, critical, []string{s.ID}, "Say how the scenario %s is tested: it has no test.", s.ID)
		}
	}
}

// checkCriteria looks at what a scenario carries.
func (t *tracer) checkCriteria(s plan.Scenario, critical bool) {
	if len(s.Of) == 0 {
		t.gap(WithoutSource, critical, []string{s.ID}, "Name the acceptance criterion that the scenario %s shows, or take it out: it belongs to none.", s.ID)
	}
	for _, key := range ticketsOf(s) {
		if !t.tickets[key] {
			t.gap(Unknown, critical, []string{s.ID, key}, "Correct the scenario %s: the ticket %q does not exist.", s.ID, key)
		}
	}
	for _, c := range unique(s.Of) {
		if t.tickets[c.Ticket] && !t.criteria[c] {
			t.gap(Unknown, critical, []string{s.ID, c.Ticket}, "Correct the scenario %s: the ticket %q does not have the criterion %q.", s.ID, c.Ticket, c.Text)
		}
	}
}

// checkDoubles finds requirements that say the same. Capital letters and spaces do not count.
func (t *tracer) checkDoubles() {
	var texts []string
	var criteria []plan.Criterion
	sameText := map[string][]int{} // -> places in the list of requirements
	sameCriterion := map[plan.Criterion][]int{}
	for i, r := range t.spec.Requirements {
		if text := wordsOf(r); text != "" {
			if sameText[text] == nil {
				texts = append(texts, text)
			}
			sameText[text] = append(sameText[text], i)
		}
		var of []plan.Criterion
		for _, s := range r.Scenarios {
			of = append(of, s.Of...)
		}
		for _, c := range unique(of) {
			if !t.criteria[c] {
				continue // unknown already
			}
			if sameCriterion[c] == nil {
				criteria = append(criteria, c)
			}
			sameCriterion[c] = append(sameCriterion[c], i)
		}
	}

	named := map[string]bool{} // requirements that are one gap already, so that the same ones are not two
	for _, text := range texts {
		if places := sameText[text]; len(places) > 1 {
			ids, critical := t.describe(places)
			named[fmt.Sprint(places)] = true
			t.gap(Double, critical, ids, "Keep one of %s and take the others out: they have the same words.", strings.Join(ids, ", "))
		}
	}
	for _, c := range criteria {
		if places := sameCriterion[c]; len(places) > 1 && !named[fmt.Sprint(places)] {
			ids, critical := t.describe(places)
			t.gap(Double, critical, ids, "Leave the criterion %q of the ticket %q in only one of %s.", c.Text, c.Ticket, strings.Join(ids, ", "))
		}
	}
}

// describe returns the numbers of the requirements at these places, and whether one of them is critical.
func (t *tracer) describe(places []int) (ids []string, critical bool) {
	for _, i := range places {
		r := t.spec.Requirements[i]
		ids = append(ids, r.ID)
		critical = critical || t.isCritical(r)
	}
	return ids, critical
}

func (t *tracer) checkTickets() {
	for _, ticket := range t.plan.Tickets {
		if !t.named[ticket.Key] {
			t.gap(WithoutSource, false, []string{ticket.Key}, "Write a requirement for the ticket %q, or take the ticket out: no requirement needs it.", ticket.Key)
			continue
		}
		for _, text := range unique(ticket.Acceptance) {
			c := plan.Criterion{Ticket: ticket.Key, Text: text}
			if t.criteria[c] && !t.carried[c] {
				t.gap(WithoutSource, t.critical[ticket.Key], []string{ticket.Key}, "Write a scenario for the criterion %q of the ticket %q, or take the criterion out: no requirement carries it.", text, ticket.Key)
			}
		}
	}
	if t.sess.Stage != session.StagePublished {
		return
	}
	for _, ticket := range t.plan.Tickets {
		if t.sess.Issues[ticket.Key].Number > 0 {
			continue
		}
		if double, ok := t.sess.Double(ticket); ok && double.Choice == session.ChoiceLeave {
			continue // the old issue stands for it
		}
		t.gap(NotPublished, t.critical[ticket.Key], []string{ticket.Key}, "Publish the plan again: the ticket %q has no issue.", ticket.Key)
	}
}

// checkIssues finds issues of tickets and epics that left the plan.
func (t *tracer) checkIssues() {
	known := maps.Clone(t.tickets)
	for _, e := range t.plan.Epics {
		known[e.Key] = true
	}
	for _, key := range slices.Sorted(maps.Keys(t.sess.Issues)) {
		if known[key] {
			continue
		}
		numbers, name := []string{key}, "issue"
		if one := t.sess.Issues[key]; one.Number > 0 {
			number := issueName(one)
			numbers, name = append(numbers, number), "issue "+number
		}
		t.gap(Unknown, t.critical[key], numbers, "Look at the %s of %q and close it if nobody needs it: the plan has no such ticket or epic.", name, key)
	}
}

// statement returns the statement with that number if it is still in the brief.
func (t *tracer) statement(n int) (session.Statement, bool) {
	st, ok := t.sess.Statements[statementID(n)]
	return st, ok && !st.Gone
}

// IsCritical reports whether a requirement is critical as in a Gap: it is called so, or rests on the outcome or a decision.
func IsCritical(sess *session.Session, r plan.Requirement) bool {
	r.From = sess.Sources(r.From)
	return (&tracer{sess: sess}).isCritical(r)
}

// isCritical reports whether a requirement is called so, or rests on the outcome or a decision.
func (t *tracer) isCritical(r plan.Requirement) bool {
	return r.Critical || slices.ContainsFunc(r.From, func(n int) bool {
		st, ok := t.statement(n)
		return ok && isWeighty(st)
	})
}

func isWeighty(st session.Statement) bool {
	return st.Kind == session.KindOutcome || st.Kind == session.KindDecision
}

// needsRequirement leaves out what is confirmed and asks for nothing, such as what is out of scope, and a decision that is
// not about what the program does.
func (t *tracer) needsRequirement(st session.Statement) bool {
	if _, ok := t.excused[st.ID]; ok {
		return false
	}
	return isWeighty(st) || st.Kind == session.KindInScope || st.Kind == session.KindConstraint
}

func statementID(n int) string { return "S" + strconv.Itoa(n) }

func issueName(one session.Issue) string {
	if issue.IsJira(one.Repo) {
		return issue.JiraKey(one.Repo) + "-" + strconv.Itoa(one.Number)
	}
	return "#" + strconv.Itoa(one.Number)
}

// ticketsOf returns the keys of the tickets that a scenario names, each once.
func ticketsOf(s plan.Scenario) []string {
	var keys []string
	for _, c := range s.Of {
		keys = append(keys, c.Ticket)
	}
	return unique(keys)
}

// wordsOf returns what is compared to find doubles, "" for a requirement that says nothing.
func wordsOf(r plan.Requirement) string {
	text := plainWords(r.Text)
	if text != plainWords(belowText) {
		return text
	}
	var criteria []string
	for _, s := range r.Scenarios {
		for _, c := range s.Of {
			criteria = append(criteria, plainWords(c.Text))
		}
	}
	if len(criteria) == 0 {
		return "" // nobody knows what it points to
	}
	return strings.Join(criteria, "\n")
}

func plainWords(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// unique returns a new list with each entry once, in the same order.
func unique[T comparable](list []T) []T {
	var once []T
	for _, one := range list {
		if !slices.Contains(once, one) {
			once = append(once, one)
		}
	}
	return once
}
