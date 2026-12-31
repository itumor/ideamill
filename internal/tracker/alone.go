package tracker

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// This file writes the issues of a plan with a specification. Somebody who sees only such an issue can build it. The
// texts have only headings, paragraphs and flat lists, because the client of Jira understands nothing else.

// definitionOfDone is the same for every ticket.
var definitionOfDone = []string{
	`All criteria below "Done when" hold.`,
	"The named tests pass.",
	"Documents that became wrong are corrected.",
	"Nothing outside the scope of this ticket changed.",
}

// specified is a plan with its specification and with what the texts of its issues rest on.
type specified struct {
	session *session.Session
	spec    plan.Spec
	design  plan.Design        // empty without one
	code    session.DesignCode // without evidence if it is of another repo than the one that is published to
	foreign bool               // the design was written with the code of another repo
	about   map[string]map[string]bool
	weigh   func(word string) float64
}

// specifiedIn returns nil if the plan with this hash has no specification.
func specifiedIn(sess *session.Session, hash string) *specified {
	spec, ok := sess.Specs[hash]
	if !ok {
		return nil
	}
	s := &specified{session: sess, spec: spec, code: sess.DesignCode[hash], about: map[string]map[string]bool{}}
	if spec.Design != nil {
		s.design = *spec.Design
	}
	if s.code.Repo != "" && !strings.EqualFold(s.code.Repo, sess.Repo) {
		s.code, s.foreign = session.DesignCode{}, true
	}
	in := map[string]int{} // word -> how many tickets have it
	for _, t := range sess.Plan.Tickets {
		texts := slices.Concat([]string{t.Key, t.Title, t.Goal}, t.Build, t.Acceptance, t.Tests)
		for _, r := range spec.RequirementsOf(t.Key) {
			texts = append(texts, r.ID, r.Name, r.Text)
		}
		s.about[t.Key] = words(strings.Join(texts, "\n"))
		for word := range s.about[t.Key] {
			in[word]++
		}
	}
	// A word that all tickets have tells nothing apart, so it weighs nothing.
	s.weigh = func(word string) float64 { return math.Log(float64(len(s.about)) / float64(in[word])) }
	return s
}

// concerns reports whether a text of the design or the code is about the ticket. No model said so, therefore words
// decide: it is about the ticket with which it shares the most, about all that come near to it, and about every ticket
// if it fits none. One ticket too many reads a text in vain, one too few would lack it.
func (s *specified) concerns(key, text string) bool {
	set := words(text)
	mine, best := 0.0, 0.0
	for ticket, about := range s.about {
		// In a fixed order, because a sum of fractions depends on it, and the same plan must always give the same text.
		var shared []float64
		for word := range set {
			if about[word] {
				shared = append(shared, s.weigh(word))
			}
		}
		slices.Sort(shared)
		sum := 0.0
		for _, weight := range shared {
			sum += weight
		}
		best = max(best, sum)
		if ticket == key {
			mine = sum
		}
	}
	return mine >= best/2
}

// aloneBody is ticketBody for a plan with a specification. If it is longer than the tracker allows, it leaves out
// Guidance, then Context too, and says so. Nothing else is ever left out.
func (k *kind) aloneBody(s *specified, t plan.Ticket, waits, like []string) string {
	requirements := s.spec.RequirementsOf(t.Key)
	assumptions := s.assumptions(requirements)
	guidance, cited := k.guidance(s, t)
	security, more := k.security(s, t, requirements)
	background := k.background(s, t, assumptions, append(cited, more...))

	write := func(background, guidance string, cut ...string) string {
		var b strings.Builder
		k.paragraph(&b, "Goal", t.Goal)
		k.requirements(&b, t, requirements)
		list(&b, "What to build", "- ", k.clean(t.Build))
		list(&b, "Done when", "- [ ] ", k.clean(t.Acceptance))
		list(&b, "Tests", "- ", k.clean(t.Tests))
		part(&b, "Context", background)
		part(&b, "Guidance", guidance)
		part(&b, "Security", security)
		list(&b, "Not in this ticket", "- ", k.clean(t.NotIn))
		list(&b, "Waits for", "- ", waits)
		list(&b, "Looks like", "- ", like)
		list(&b, "Assumptions", "- ", k.clean(s.withStates(assumptions)))
		list(&b, "Open questions", "- ", k.clean(t.Open))
		list(&b, "Definition of done", "- ", k.clean(definitionOfDone))
		if len(cut) > 0 {
			fmt.Fprintf(&b, "## Left out\n\nThis text was longer than %s allows. It has no %s. The plan in Ideamill has it all.\n\n",
				k.name, strings.Join(cut, " and no "))
		}
		b.WriteString(marker(s.session.ID, t.Key))
		return b.String()
	}
	body := write(background, guidance)
	var cut []string
	if guidance != "" && k.length(body) > k.maxBody {
		cut = append(cut, "Guidance")
		body = write(background, "", cut...)
	}
	if background != "" && k.length(body) > k.maxBody {
		cut = append(cut, "Context")
		body = write("", "", cut...)
	}
	return body
}

// aloneEpicBody is epicBody for a plan with a specification. It names the requirements; their texts are in the tickets.
func (k *kind) aloneEpicBody(s *specified, e plan.Epic) string {
	var names []string
	for _, r := range s.spec.Requirements {
		if r.Epic != e.Key {
			continue
		}
		name := r.ID + " " + r.Name
		if !r.IsNew() {
			name += " (" + r.Change + ")"
		}
		names = append(names, name)
	}
	var b strings.Builder
	b.WriteString(k.epicStart(e, s.session.Plan.Milestones))
	list(&b, "Requirements", "- ", k.clean(names))
	list(&b, "Not in this epic", "- ", k.clean(s.leftOutOf(e.Key)))
	b.WriteString(marker(s.session.ID, e.Key))
	return b.String()
}

// leftOutOf returns what the whole idea leaves out, and what all tickets of the epic do. What only some of them leave
// out can be the work of another one.
func (s *specified) leftOutOf(epic string) []string {
	var all []string
	first := true
	for _, t := range s.session.Plan.Tickets {
		if t.Epic != epic {
			continue
		}
		if first {
			all, first = t.NotIn, false
			continue
		}
		all = slices.DeleteFunc(slices.Clone(all), func(item string) bool {
			return !slices.ContainsFunc(t.NotIn, func(other string) bool { return session.SameText(item, other) })
		})
	}
	var out []string
	for _, item := range slices.Concat(s.session.Brief.OutOfScope, all) {
		if !slices.ContainsFunc(out, func(other string) bool { return session.SameText(item, other) }) {
			out = append(out, item)
		}
	}
	return out
}

// requirements writes number, name, text and scenarios. Scenarios that only other tickets carry are named, so that
// nobody builds them here.
func (k *kind) requirements(b *strings.Builder, t plan.Ticket, requirements []plan.Requirement) {
	if len(requirements) == 0 {
		return
	}
	b.WriteString("## Requirements\n\n")
	for _, r := range requirements {
		fmt.Fprintf(b, "### %s\n\n", k.markdown(r.ID+" "+r.Name))
		switch r.Change {
		case plan.Modified:
			k.prose(b, "This changes a requirement that the repo has already.")
		case plan.Renamed:
			k.prose(b, "The repo has this requirement already, with the name: "+oneLine(r.Was))
		case plan.Removed:
			k.prose(b, "This takes a requirement away that the repo has now. Its text was:")
		}
		k.prose(b, r.Text)
		if reason := oneLine(r.Reason); reason != "" {
			k.prose(b, "Why it changes: "+reason)
		}
		if migration := oneLine(r.Migration); migration != "" {
			k.prose(b, "Instead: "+migration)
		}
		var scenarios, others []string
		for _, one := range r.Scenarios {
			if len(one.Of) > 0 && !one.IsOf(t.Key) {
				others = append(others, one.ID)
				continue
			}
			scenarios = append(scenarios, scenarioText(one))
		}
		k.items(b, scenarios)
		if len(others) > 0 {
			k.prose(b, "Not here, but in other tickets: "+strings.Join(others, ", "))
		}
	}
}

func scenarioText(s plan.Scenario) string {
	text := s.ID + " " + oneLine(s.Name) + ":"
	for _, step := range []struct {
		word  string
		items []string
	}{{"GIVEN", s.Given}, {"WHEN", s.When}, {"THEN", s.Then}} {
		for i, item := range step.items {
			word := step.word
			if i > 0 {
				word = "AND"
			}
			text += " " + word + " " + oneLine(item)
		}
	}
	if test := oneLine(s.Test); test != "" {
		text += " (Check: " + test + ")"
	}
	return text
}

// assumptions returns those on which the requirements rest, by number.
func (s *specified) assumptions(requirements []plan.Requirement) []session.Statement {
	needed := map[string]bool{}
	for _, r := range requirements {
		for _, n := range r.From {
			needed[fmt.Sprintf("S%d", n)] = true
		}
	}
	return slices.DeleteFunc(s.session.Assumptions(), func(a session.Statement) bool { return !needed[a.ID] })
}

func (s *specified) withStates(assumptions []session.Statement) []string {
	var texts []string
	for _, a := range assumptions {
		state := "not checked"
		switch s.session.Checks[a.ID].State {
		case session.CheckConfirmed:
			state = "confirmed by the code"
		case session.CheckRefuted:
			state = "refuted by the code"
		case session.CheckUnknown:
			state = "unknown, the code does not tell"
		}
		texts = append(texts, fmt.Sprintf("%s (%s): %s", a.ID, state, a.Text))
	}
	return texts
}

// background is the part Context: the current state and the evidence. cited has the numbers that other parts name.
func (k *kind) background(s *specified, t plan.Ticket, assumptions []session.Statement, cited []string) string {
	var b strings.Builder
	for _, one := range s.design.Parts {
		if one.Topic == plan.TopicCurrentState && !s.foreign { // it tells what the code of the repo is like
			k.prose(&b, one.Text)
		}
	}
	var items []string
	for _, e := range s.code.Evidence {
		if slices.Contains(cited, e.ID) || s.concerns(t.Key, e.File+"\n"+e.Says) {
			items = append(items, e.ID+", "+evidenceText(e.File, e.Line, s.commitText(), e.Says, e.Quote))
		}
	}
	for _, a := range assumptions {
		for _, proof := range s.session.Checks[a.ID].Evidence {
			if strings.EqualFold(proof.Repo, s.session.Repo) {
				items = append(items, "On "+a.ID+", "+evidenceText(proof.File, proof.Line, s.versionOf(proof), proof.Says, proof.Quote))
			}
		}
	}
	k.items(&b, items)
	return b.String()
}

func evidenceText(file string, line int, version, says, quote string) string {
	return fmt.Sprintf("%s, line %d, %s: %s Quote: %s", oneLine(file), line, version, sentence(says), oneLine(quote))
}

func (s *specified) commitText() string {
	return "commit " + cmp.Or(oneLine(s.code.Commit), "unknown")
}

// versionOf names the commit of a proof if the evidence of the design has the same place. A proof itself stores no
// commit, only the hash of the file as it was read.
func (s *specified) versionOf(proof session.Proof) string {
	if s.code.Commit != "" && slices.ContainsFunc(s.code.Evidence, func(e session.Evidence) bool {
		return e.File == proof.File && e.Line == proof.Line && e.Quote == proof.Quote
	}) {
		return s.commitText()
	}
	return "commit not stored, SHA-256 of the file " + cmp.Or(oneLine(proof.Hash), "unknown")
}

// guidance is the part Guidance: the decisions and the parts of the design that concern the ticket. It also returns the
// numbers of the evidence that they name.
func (k *kind) guidance(s *specified, t plan.Ticket) (text string, cited []string) {
	var b strings.Builder
	var items []string
	for _, one := range s.design.Decisions {
		about := slices.Concat([]string{one.What, one.Why}, one.Alternatives)
		if oneLine(one.What) == "" || !s.concerns(t.Key, strings.Join(about, "\n")) {
			continue
		}
		item := sentence(one.What)
		if why := oneLine(one.Why); why != "" {
			item += " Why: " + sentence(why)
		}
		var others []string
		for _, other := range one.Alternatives {
			if other = oneLine(other); other != "" {
				others = append(others, other)
			}
		}
		if len(others) > 0 {
			item += " Not taken: " + sentence(strings.Join(others, "; "))
		}
		known := s.known(one.Evidence)
		if len(known) > 0 {
			item += " Code: " + strings.Join(known, ", ")
		}
		items, cited = append(items, item), append(cited, known...)
	}
	k.items(&b, items)
	for _, topic := range plan.AllTopics() {
		if topic == plan.TopicCurrentState || topic == plan.TopicSecurity { // they have parts of their own
			continue
		}
		for _, one := range s.design.Parts {
			// The architecture is what all tickets build together.
			if one.Topic != topic || oneLine(one.Text) == "" || topic != plan.TopicArchitecture && !s.concerns(t.Key, one.Text) {
				continue
			}
			name := plan.TopicName(topic)
			fmt.Fprintf(&b, "### %s\n\n", strings.ToUpper(name[:1])+name[1:])
			cited = append(cited, k.designPart(&b, s, one)...)
		}
	}
	return b.String(), cited
}

// security is the part Security: which requirements are about it, and what the design says. It also returns the numbers
// of the evidence that it names.
func (k *kind) security(s *specified, t plan.Ticket, requirements []plan.Requirement) (text string, cited []string) {
	var b strings.Builder
	var items []string
	for _, r := range requirements {
		if r.Kind == "security" || r.Kind == "privacy" {
			items = append(items, fmt.Sprintf("%s is a requirement about %s: %s", r.ID, r.Kind, r.Name))
		}
	}
	k.items(&b, items)
	for _, one := range s.design.Parts {
		if one.Topic == plan.TopicSecurity && (len(items) > 0 || s.concerns(t.Key, one.Text)) {
			cited = append(cited, k.designPart(&b, s, one)...)
		}
	}
	return b.String(), cited
}

func (k *kind) designPart(b *strings.Builder, s *specified, part plan.DesignPart) (cited []string) {
	k.prose(b, part.Text)
	if cited = s.known(part.Evidence); len(cited) > 0 {
		k.prose(b, "Code: "+strings.Join(cited, ", "))
	}
	return cited
}

// known returns the numbers for which there is evidence of the repo that is published to.
func (s *specified) known(ids []string) []string {
	var out []string
	for _, e := range s.code.Evidence {
		if slices.Contains(ids, e.ID) {
			out = append(out, e.ID)
		}
	}
	return out
}

// part writes a heading with a text that is harmless already, and nothing without a text.
func part(b *strings.Builder, heading, text string) {
	if text != "" {
		fmt.Fprintf(b, "## %s\n\n%s", heading, text)
	}
}

// items writes a list without a heading.
func (k *kind) items(b *strings.Builder, items []string) {
	items = k.clean(items)
	if len(items) == 0 {
		return
	}
	for _, item := range items {
		b.WriteString("- " + item + "\n")
	}
	b.WriteString("\n")
}

// prose writes each line of the text of a model as a paragraph. Lines that start with "- " become a list.
func (k *kind) prose(b *strings.Builder, text string) {
	var items []string
	for line := range strings.Lines(text) {
		if item, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			items = append(items, item)
			continue
		}
		if line = k.markdown(line); line != "" {
			k.items(b, items)
			items = nil
			b.WriteString(line + "\n\n")
		}
	}
	k.items(b, items)
}

// sentence ends a text with a full stop, unless it has an end.
func sentence(s string) string {
	if s = oneLine(s); s == "" || strings.ContainsAny(s[len(s)-1:], ".!?:;") {
		return s
	}
	return s + "."
}
