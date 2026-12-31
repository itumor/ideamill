// Package openspec writes a brief and its plan as the files of an OpenSpec change. The format is
// in docs/reference/openspec-format.md. It writes nothing to the disk and asks no model.
package openspec

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// ErrNoRequirement means that no acceptance criterion of the plan states a condition and a
// result. OpenSpec refuses a change without a requirement.
var ErrNoRequirement = errors.New("no acceptance criterion states a condition and a result")

const (
	statement  = "The system SHALL meet this criterion: "
	purposeEnd = "This capability is one part of the plan that was made with Ideamill."
)

// File is one file of the change. Name is its path with slashes, from the root of a repo.
type File struct{ Name, Text string }

// capability is what a change says about one folder of openspec/specs. Each epic has the one with its key.
type capability struct {
	epic         plan.Epic // without a key if the requirements only change what the repo has
	folder       string
	exists       bool // the repo has this capability already
	elsewhere    bool // requirements of the epic stand in other capabilities
	requirements []requirement
}

// requirement has no id if the plan has no specification.
type requirement struct {
	id, name, text string
	scenarios      []scenario

	change            string // as in plan.Requirement, empty if it is added
	was               string // the old name of a renamed one
	alsoChanges       bool   // it is renamed and has another text or other scenarios too
	reason, migration string
	before            []session.ExistingScenario // as they stand in the repo, unless it is removed
	lost              []string                   // names of the scenarios that go away
}

// isWhole reports whether the requirement stands in the file with its text and all its scenarios.
func (r requirement) isWhole() bool {
	return r.change == "" || r.change == plan.Modified || r.change == plan.Renamed && r.alsoChanges
}

type scenario struct {
	name              string
	given, when, then []string
}

// leftOut is a criterion that is no requirement.
type leftOut struct{ ticket, text string }

// Files returns the files of the change ideamill-<sessionID>: proposal.md, design.md, tasks.md
// and a spec.md for each epic that has a requirement. The result has passed Check.
func Files(sessionID string, brief session.Brief, p plan.Plan) ([]File, error) {
	return FilesWithExisting(sessionID, brief, p, nil)
}

// FilesWithExisting is Files for a repo that has these specifications: a capability that exists gets no second purpose,
// and no requirement gets the name of one that exists. A requirement for a capability that was not read is a *SpecError.
// Without a specification of the plan nothing says what changes.
func FilesWithExisting(sessionID string, brief session.Brief, p plan.Plan, existing []session.Capability) ([]File, error) {
	known := byName(existing)
	waves, err := plan.Order(p)
	if err != nil {
		return nil, fmt.Errorf("write the OpenSpec files: %w", err)
	}
	capabilities, others, err := sortCriteria(p, known)
	if err != nil {
		return nil, fmt.Errorf("write the OpenSpec files: %w", err)
	}

	folder := "openspec/changes/ideamill-" + sessionID + "/"
	files := []File{
		{folder + "proposal.md", proposal(brief, p, capabilities, nil)},
		{folder + "design.md", designWithout(brief, p, capabilities, others)},
		{folder + "tasks.md", tasks(waves, nil)},
	}
	found := false
	for _, c := range capabilities {
		if len(c.requirements) > 0 {
			found = true
			files = append(files, File{folder + "specs/" + c.folder + "/spec.md", specOf(c)})
		}
	}
	if !found {
		return nil, ErrNoRequirement
	}
	if err := checkFiles(files, known); err != nil {
		return nil, fmt.Errorf("check the OpenSpec files: %w", err)
	}
	return files, nil
}

// Zip writes the files as a ZIP archive. It refuses a name that is not one of a change.
func Zip(w io.Writer, files []File) error {
	z := zip.NewWriter(w)
	for _, f := range files {
		if !fileName.MatchString(f.Name) && !specFileName.MatchString(f.Name) {
			return fmt.Errorf("pack the OpenSpec files: %q is not the name of a file of a change", f.Name)
		}
		part, err := z.Create(f.Name)
		if err != nil {
			return fmt.Errorf("pack %s: %w", f.Name, err)
		}
		if _, err := io.WriteString(part, f.Text); err != nil {
			return fmt.Errorf("pack %s: %w", f.Name, err)
		}
	}
	if err := z.Close(); err != nil {
		return fmt.Errorf("pack the OpenSpec files: %w", err)
	}
	return nil
}

// sortCriteria returns a capability for each epic, and the criteria that are no requirement.
func sortCriteria(p plan.Plan, known existingSpecs) ([]capability, []leftOut, error) {
	capabilities := make([]capability, len(p.Epics))
	byKey := map[string]*capability{}
	for i, e := range p.Epics {
		_, exists := known[e.Key]
		capabilities[i] = capability{epic: e, folder: e.Key, exists: exists}
		byKey[e.Key] = &capabilities[i]
	}
	names := map[string]bool{} // epic and name of a requirement, in small letters
	var others []leftOut
	var problems []string
	for _, t := range p.Tickets {
		c := byKey[t.Epic]
		if c == nil {
			return nil, nil, fmt.Errorf("the ticket %q names the epic %q, which does not exist", t.Key, t.Epic)
		}
		title := first(inline(t.Title), t.Key)
		for _, criterion := range t.Acceptance {
			criterion = oneLine(criterion)
			if criterion == "" {
				continue
			}
			when, then, ok := split(criterion)
			text := statement + inline(criterion)
			if !ok || length(text) > maxRequirement {
				others = append(others, leftOut{t.Key, criterion})
				continue
			}
			name := title
			for n := 2; names[nameKey(t.Epic, name)] || known.has(t.Epic, name); n++ {
				name = fmt.Sprintf("%s (%d)", title, n)
			}
			names[nameKey(t.Epic, name)] = true
			problems = append(problems, known.problems(plan.Requirement{Epic: t.Epic, Name: name})...)
			c.requirements = append(c.requirements, requirement{name: name, text: text, scenarios: []scenario{
				{name: inline(when), when: []string{inline(when)}, then: []string{inline(then)}},
			}})
		}
	}
	if len(problems) > 0 {
		return nil, nil, &SpecError{problems}
	}
	return capabilities, others, nil
}

func nameKey(epic, name string) string { return epic + "\n" + strings.ToLower(name) }

// proposal returns the text of proposal.md. Without entries it is that of the brief and the plan.
func proposal(brief session.Brief, p plan.Plan, capabilities []capability, more entries) string {
	d := document{}
	d.line("# Proposal")
	d.line("## Why")
	d.line(first(block(brief.Problem), block(p.Summary), "The brief names no problem."))
	d.labelled("Outcome", brief.Outcome)
	more.writeWhy(&d)

	d.line("## What Changes")
	d.line(block(p.Summary))
	var changes, news, modified, lost []string
	for _, c := range capabilities {
		text := first(joined(c.epic.Title, c.epic.Goal), c.epic.Key)
		if c.epic.Key != "" {
			changes = append(changes, block(text))
		}
		switch {
		case len(c.requirements) == 0:
		case c.exists:
			modified = append(modified, "`"+c.folder+"`: "+changesOf(c))
			for _, r := range c.requirements {
				for _, name := range r.lost {
					lost = append(lost, goesAway(c.folder, r.name, name)+r.reason)
				}
			}
		default:
			news = append(news, "`"+c.folder+"`: "+inline(text))
		}
	}
	d.list(append(changes, lost...))

	d.line("## Capabilities")
	d.line("### New Capabilities")
	if len(news) == 0 && len(modified) > 0 {
		d.line(noCapability)
	}
	d.list(news)
	if len(modified) > 0 {
		d.line(modifiedHeading)
		d.list(modified)
	}

	d.line("## Impact")
	d.labelled("Users", brief.Users)
	impact := append(more.impact(brief), prefixed("Constraint: ", brief.Constraints)...)
	for _, t := range p.Tickets {
		if t.Risk == "high" {
			impact = append(impact, "High risk: "+inline(joined(t.Key, t.Title)))
		}
	}
	if len(impact) == 0 && oneLine(brief.Users) == "" {
		d.line("The brief names no users and no constraints.")
	}
	d.list(impact)
	return d.String()
}

const (
	modifiedHeading = "### Modified Capabilities"
	noCapability    = "None."
)

// changesOf says in one line which requirements of an existing capability are touched.
func changesOf(c capability) string {
	var out []string
	for _, r := range c.requirements {
		switch {
		case r.change == plan.Renamed && r.alsoChanges:
			out = append(out, fmt.Sprintf("renames and changes \"%s\" to \"%s\"", inline(r.was), inline(r.name)))
		case r.change == plan.Renamed:
			out = append(out, fmt.Sprintf("renames \"%s\" to \"%s\"", inline(r.was), inline(r.name)))
		case r.change == plan.Modified:
			out = append(out, fmt.Sprintf("changes \"%s\"", inline(r.name)))
		case r.change == plan.Removed:
			out = append(out, fmt.Sprintf("removes \"%s\"", inline(r.name)))
		default:
			out = append(out, fmt.Sprintf("adds \"%s\"", inline(r.name)))
		}
	}
	return strings.Join(out, ", ")
}

// goesAway starts the item of proposal.md about a scenario that a requirement loses. The reason stands behind it.
func goesAway(folder, requirement, scenario string) string {
	return fmt.Sprintf("`%s`: the requirement \"%s\" loses the scenario \"%s\". Reason: ", folder, inline(requirement), inline(scenario))
}

// design returns what both kinds of a plan say. Its last part is Risks / Trade-offs. What nobody answered yet stands
// there only without a technical design, which has a part of its own for it.
func design(brief session.Brief, p plan.Plan, more entries, tech technical) document {
	d := document{}
	d.line("# Design")
	d.line("## Context")
	d.line(first(block(brief.Problem), block(p.Summary), "The brief names no problem."))
	context := prefixed("Constraint: ", brief.Constraints)
	context = append(context, prefixed("Assumption: ", brief.Assumptions)...)
	for _, t := range brief.Terms {
		context = append(context, prefixed("Term: ", []string{joined(t.Name, t.Meaning)})...)
	}
	d.list(context)
	tech.writeContext(&d)

	d.line("## Goals / Non-Goals")
	d.line("**Goals:**")
	d.listOr(blocks(brief.InScope), "The brief names none.")
	d.line("**Non-Goals:**")
	nonGoals := blocks(brief.OutOfScope)
	for _, t := range p.Tickets {
		nonGoals = append(nonGoals, prefixed("Not in `"+t.Key+"`: ", t.NotIn)...)
	}
	d.listOr(nonGoals, "The brief names none.")

	d.line("## Decisions")
	var decisions []string
	for _, one := range brief.Decisions {
		what, why := block(one.What), inline(one.Why)
		if what != "" && why != "" {
			what += " Why: " + why
		}
		if what != "" {
			decisions = append(decisions, what)
		}
	}
	d.listOr(decisions, "The brief names none.")
	more.writeAlternatives(&d)
	tech.writeDecisions(&d)

	d.line("## Risks / Trade-offs")
	risks := blocks(brief.Risks)
	if tech.design != nil {
		risks = blocks(slices.DeleteFunc(slices.Clone(brief.Risks), func(risk string) bool { return strings.HasPrefix(risk, session.OpenPointMark) }))
	} else {
		for _, t := range p.Tickets {
			risks = append(risks, prefixed("Open question of `"+t.Key+"`: ", t.Open)...)
		}
	}
	d.listOr(risks, "The brief names none.")
	return d
}

// designWithout is the design.md of a plan without a specification. It names what is no requirement.
func designWithout(brief session.Brief, p plan.Plan, capabilities []capability, others []leftOut) string {
	d := design(brief, p, nil, technical{})
	if len(others) > 0 {
		d.line("These acceptance criteria are not requirements in the specification, because they do not state one condition and one result, or are too long:")
		var items []string
		for _, one := range others {
			items = append(items, "`"+one.ticket+"`: "+inline(one.text))
		}
		d.list(items)
	}
	if without := withoutSpec(capabilities); len(without) > 0 {
		d.line("These epics have no spec.md, because none of their criteria is a requirement:")
		d.list(without)
	}
	return d.String()
}

// withoutSpec names the epics without a requirement.
func withoutSpec(capabilities []capability) []string {
	var without []string
	for _, c := range capabilities {
		if len(c.requirements) == 0 && !c.elsewhere {
			without = append(without, "`"+c.epic.Key+"`: "+inline(first(oneLine(c.epic.Title), c.epic.Key)))
		}
	}
	return without
}

// tasks has a group for each ticket. A ticket comes after the ones that it waits for. notes has
// what stands at the end of the heading of a ticket, by its key.
func tasks(waves [][]plan.Ticket, notes map[string]string) string {
	d := document{}
	d.line("# Tasks")
	n := 0
	for _, wave := range waves {
		for _, t := range wave {
			n++
			d.line(fmt.Sprintf("## %d. %s (%s)%s", n, first(inline(t.Title), "Ticket"), t.Key, notes[t.Key]))
			items := append(prefixed("", t.Build), prefixed("Test: ", t.Tests)...)
			if len(items) == 0 {
				items = []string{first(inline(t.Goal), "Build the ticket "+t.Key)}
			}
			for i, item := range items {
				items[i] = fmt.Sprintf("[ ] %d.%d %s", n, i+1, item)
			}
			d.list(items)
		}
	}
	return d.String()
}

func specOf(c capability) string {
	d := document{}
	d.line("# Spec Delta")
	if !c.exists {
		d.line("## Purpose")
		d.line(purpose(c.epic))
	}
	var added, modified, removed, renamed []requirement
	for _, r := range c.requirements {
		switch {
		case r.change == plan.Removed:
			removed = append(removed, r)
		case r.change == "":
			added = append(added, r)
		case r.isWhole():
			modified = append(modified, r)
		}
		if r.change == plan.Renamed {
			renamed = append(renamed, r)
		}
	}
	d.requirements(addedPart, added)
	d.requirements(modifiedPart, modified)
	if len(removed) > 0 {
		d.line("## " + removedPart)
	}
	for _, r := range removed {
		d.line("### Requirement: " + r.name)
		d.line("**Reason**: " + r.reason)
		d.line("**Migration**: " + r.migration)
	}
	if len(renamed) > 0 {
		d.line("## " + renamedPart)
	}
	for _, r := range renamed {
		d.list([]string{"FROM: `### Requirement: " + r.was + "`", "TO: `### Requirement: " + r.name + "`"})
	}
	return d.String()
}

// requirements writes a part with whole requirements, unless it is empty.
func (d *document) requirements(part string, list []requirement) {
	if len(list) == 0 {
		return
	}
	d.line("## " + part)
	for _, r := range list {
		d.line("### Requirement: " + r.name)
		d.line(r.text)
		if r.id != "" {
			d.line("<!-- " + r.id + " -->")
		}
		for _, s := range r.scenarios {
			d.line("#### Scenario: " + s.name)
			d.list(slices.Concat(steps("GIVEN", s.given), steps("WHEN", s.when), steps("THEN", s.then)))
		}
	}
}

// steps marks the first text with its kind and each further one with AND.
func steps(kind string, texts []string) []string {
	var out []string
	for _, text := range texts {
		out = append(out, "**"+kind+"** "+text)
		kind = "AND"
	}
	return out
}

func purpose(e plan.Epic) string {
	text := first(block(e.Goal), block(e.Title))
	if length(text) >= minPurpose {
		return text
	}
	if text != "" && !strings.ContainsAny(text[len(text)-1:], ".!?") {
		text += "."
	}
	return strings.TrimSpace(text + " " + purposeEnd)
}

// document collects blocks with an empty line between them. Its texts are harmless already.
type document struct{ blocks []string }

func (d *document) line(text string) {
	if text != "" {
		d.blocks = append(d.blocks, text)
	}
}

func (d *document) labelled(label, text string) {
	if text = inline(text); text != "" {
		d.line(label + ": " + text)
	}
}

func (d *document) list(items []string) {
	if len(items) > 0 {
		d.line("- " + strings.Join(items, "\n- "))
	}
}

func (d *document) listOr(items []string, otherwise string) {
	if len(items) == 0 {
		d.line(otherwise)
	}
	d.list(items)
}

func (d *document) String() string { return strings.Join(d.blocks, "\n\n") + "\n" }
