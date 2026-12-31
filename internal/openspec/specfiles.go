package openspec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	// manyRequirements is how many requirements a change can have before design.md says so.
	manyRequirements = 10

	// below is the text of a plain requirement whose criterion is too long for it, as in plan.Complete.
	below = "The system SHALL meet the criterion in the scenario below."

	unknown = "-" // in a cell of traceability.md
)

var (
	requirementID = regexp.MustCompile(`^R[1-9][0-9]*$`)
	scenarioID    = regexp.MustCompile(`^(R[1-9][0-9]*)\.[1-9][0-9]*$`)
	pipe          = regexp.MustCompile(`(\\*)\|`)
)

// SpecError means that the specification has problems that make valid files impossible.
type SpecError struct{ Problems []string }

func (e *SpecError) Error() string {
	return "the specification has problems: " + strings.Join(e.Problems, "; ")
}

// SpecFiles returns the files of the change of a plan with a specification: those of Files, with
// all requirements of spec, and traceability.md. spec is the result of plan.Complete, statements
// are those of the session. The result has passed CheckSpecFiles. A problem that a person can
// correct in the specification is a *SpecError.
func SpecFiles(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement) ([]File, error) {
	return SpecFilesWithProposalAndChecks(sessionID, brief, p, spec, statements, nil, nil)
}

// SpecFilesWithProposal is SpecFiles with the entries of Session.Proposal in proposal.md and
// design.md. Without an entry the files are those of SpecFiles.
func SpecFilesWithProposal(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, more map[string][]session.ProposalEntry) ([]File, error) {
	return SpecFilesWithProposalAndChecks(sessionID, brief, p, spec, statements, more, nil)
}

// SpecFilesWithDesign is SpecFilesWithProposal with the code that the design of spec rests on, so that design.md can
// link to it. Without a design the files are those of SpecFilesWithProposal.
func SpecFilesWithDesign(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, more map[string][]session.ProposalEntry, code session.DesignCode) ([]File, error) {
	return SpecFilesWithDesignAndChecks(sessionID, brief, p, spec, statements, more, nil, code)
}

// SpecFilesWithChecks is SpecFiles, and design.md says of each assumption with an entry in checks what the code says
// about it and where. checks are those of the session, by the number of the statement.
func SpecFilesWithChecks(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, checks map[string]session.Check) ([]File, error) {
	return SpecFilesWithProposalAndChecks(sessionID, brief, p, spec, statements, nil, checks)
}

// SpecFilesWithProposalAndChecks is SpecFiles with what both SpecFilesWithProposal and SpecFilesWithChecks add.
func SpecFilesWithProposalAndChecks(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, more map[string][]session.ProposalEntry, checks map[string]session.Check) ([]File, error) {
	return SpecFilesWithDesignAndChecks(sessionID, brief, p, spec, statements, more, checks, session.DesignCode{})
}

// SpecFilesWithDesignAndChecks is SpecFiles with what both SpecFilesWithDesign and SpecFilesWithProposalAndChecks add.
func SpecFilesWithDesignAndChecks(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, more map[string][]session.ProposalEntry, checks map[string]session.Check, code session.DesignCode) ([]File, error) {
	return SpecFilesWithDesignAndExisting(sessionID, brief, p, spec, statements, more, checks, code, nil)
}

// SpecFilesWithExisting is SpecFilesWithDesignAndExisting without the code of a design. Without existing the files are
// those of SpecFilesWithProposalAndChecks.
func SpecFilesWithExisting(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, more map[string][]session.ProposalEntry, checks map[string]session.Check, existing []session.Capability) ([]File, error) {
	return SpecFilesWithDesignAndExisting(sessionID, brief, p, spec, statements, more, checks, session.DesignCode{}, existing)
}

// SpecFilesWithDesignAndExisting is SpecFilesWithDesignAndChecks for a repo that has these specifications. A requirement
// with a change of them stands in the spec.md of the capability that it changes. Everything that OpenSpec would refuse or
// lose because of them is a *SpecError. Without existing the files are those of SpecFilesWithDesignAndChecks.
func SpecFilesWithDesignAndExisting(sessionID string, brief session.Brief, p plan.Plan, spec plan.Spec, statements map[string]session.Statement, more map[string][]session.ProposalEntry, checks map[string]session.Check, code session.DesignCode, existing []session.Capability) ([]File, error) {
	known := byName(existing)
	waves, err := plan.Order(p)
	if err != nil {
		return nil, fmt.Errorf("write the OpenSpec files: %w", err)
	}
	if len(spec.Requirements) == 0 {
		return nil, ErrNoRequirement
	}
	requirements, err := readSpec(p, spec, known)
	if err != nil {
		return nil, fmt.Errorf("write the OpenSpec files: %w", err)
	}
	capabilities := sortRequirements(p, spec, requirements, known)

	folder := "openspec/changes/ideamill-" + sessionID + "/"
	files := []File{
		{folder + "proposal.md", proposal(brief, p, capabilities, more)},
		{folder + "design.md", designWith(withStates(brief, statements, checks), p, capabilities, len(requirements), more, technical{spec.Design, code})},
		{folder + "tasks.md", tasks(waves, groupNotes(waves, spec))},
		{folder + "traceability.md", traceability(spec, requirements, statements)},
	}
	for _, c := range capabilities {
		if len(c.requirements) > 0 {
			files = append(files, File{folder + "specs/" + c.folder + "/spec.md", specOf(c)})
		}
	}
	if err := CheckSpecFilesWithExisting(files, existing); err != nil {
		return nil, fmt.Errorf("check the OpenSpec files: %w", err)
	}
	return files, nil
}

// sortRequirements returns a capability for each epic, and then one for each other capability of the repo that a
// requirement names. requirements are those of spec, in the same order.
func sortRequirements(p plan.Plan, spec plan.Spec, requirements []requirement, known existingSpecs) []capability {
	var capabilities []capability
	index := map[string]int{}
	add := func(e plan.Epic, folder string) {
		if _, ok := index[folder]; !ok {
			index[folder] = len(capabilities)
		}
		_, exists := known[folder]
		capabilities = append(capabilities, capability{epic: e, folder: folder, exists: exists})
	}
	for _, e := range p.Epics {
		add(e, e.Key)
	}
	for i, r := range spec.Requirements {
		folder := r.Folder()
		if _, ok := index[folder]; !ok {
			add(plan.Epic{}, folder)
		}
		c := &capabilities[index[folder]]
		c.requirements = append(c.requirements, requirements[i])
		if folder != r.Epic {
			capabilities[index[r.Epic]].elsewhere = true
		}
	}
	return capabilities
}

// readSpec returns the requirements of spec, in the same order, with harmless texts.
func readSpec(p plan.Plan, spec plan.Spec, known existingSpecs) ([]requirement, error) {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	epics := map[string]bool{}
	for _, e := range p.Epics {
		epics[e.Key] = true
	}
	// The names that somebody chose come first, so that only a plain requirement gets another one.
	names := map[string]bool{}
	take := func(r plan.Requirement, name string) {
		key := nameKey(r.Folder(), name)
		if names[key] && r.Spec == "" {
			add("two requirements of the epic %q have the name %q", r.Epic, name)
		} else if names[key] {
			add("two requirements of the capability %q have the name %q", r.Spec, name)
		}
		names[key] = true
	}
	for _, r := range spec.Requirements {
		if name := inline(r.Name); !isPlain(r) && name != "" {
			take(r, name)
		}
		if was := inline(r.Was); r.Change == plan.Renamed && was != "" && !sameName(was, r.Name) {
			take(r, was)
		}
	}

	ids := map[string]bool{}
	var out []requirement
	for _, r := range spec.Requirements {
		if !requirementID.MatchString(r.ID) {
			add("the number %q of a requirement is not like R1", r.ID)
		} else if ids[r.ID] {
			add("two requirements have the number %s", r.ID)
		}
		ids[r.ID] = true
		if !epics[r.Epic] {
			add("%s names the epic %q, which does not exist", r.ID, r.Epic)
		}
		one := requirement{id: r.ID, name: inline(r.Name), text: block(r.Text)}
		if isPlain(r) {
			title := one.name
			if title == "" && len(r.Scenarios[0].Of) > 0 {
				title = inline(r.Scenarios[0].Of[0].Ticket)
			}
			one.name = title
			for n := 2; title != "" && (names[nameKey(r.Folder(), one.name)] || known.has(r.Folder(), one.name)); n++ {
				one.name = fmt.Sprintf("%s (%d)", title, n)
			}
			names[nameKey(r.Folder(), one.name)] = true
			// Go wrote this text, and it was short enough before it became harmless.
			if strings.HasPrefix(r.Text, statement) && length(r.Text) <= maxRequirement && length(one.text) > maxRequirement {
				one.text = below
			}
		}
		if one.name == "" {
			add("%s has no name", r.ID)
		}
		for _, text := range one.readChange(r, known) {
			add("%s: %s", r.ID, text)
		}
		if n := length(one.text); n > maxRequirement && one.isWhole() && one.change != plan.Renamed {
			add("the text of %s has %d characters in the file, at most %d are allowed", r.ID, n, maxRequirement)
		}
		if !duty.MatchString(one.text) && one.isWhole() && one.change != plan.Renamed {
			add("the text of %s has neither SHALL nor MUST", r.ID)
		}
		if len(r.Scenarios) == 0 {
			add("%s has no scenario", r.ID)
		}
		used := map[int]bool{} // of one.before
		for _, s := range r.Scenarios {
			if parts := scenarioID.FindStringSubmatch(s.ID); parts == nil || parts[1] != r.ID {
				add("the number %q of a scenario is not like %s.1", s.ID, r.ID)
			} else if ids[s.ID] {
				add("two scenarios have the number %s", s.ID)
			}
			ids[s.ID] = true
			was, stays := scenarioBefore(one.before, used, s.Name)
			steps := scenario{given: stepsOf(was.Given, s.Given), when: stepsOf(was.When, s.When), then: stepsOf(was.Then, s.Then)}
			if len(steps.when) == 0 {
				add("the scenario %s has no when", s.ID)
			}
			if len(steps.then) == 0 {
				add("the scenario %s has no then", s.ID)
			}
			steps.name = first(append([]string{inline(s.Name)}, steps.when...)...)
			if stays && was.Name != "" {
				steps.name = was.Name
			}
			one.scenarios = append(one.scenarios, steps)
		}
		out = append(out, one)
	}
	if len(problems) > 0 {
		return nil, &SpecError{problems}
	}
	return out, nil
}

// readChange fills what a changed requirement has beside the others, and returns what makes the change impossible.
func (one *requirement) readChange(r plan.Requirement, known existingSpecs) []string {
	var problems []string
	switch r.Change {
	case "", plan.Added:
		if one.name == "" {
			return nil
		}
		r.Name = one.name // a plain one can have got another
		return known.problems(r)
	case plan.Modified, plan.Removed, plan.Renamed:
	default:
		return []string{fmt.Sprintf("the change %q does not exist", r.Change)}
	}
	one.change, one.reason, one.migration = r.Change, inline(r.Reason), inline(r.Migration)
	if r.Change != plan.Renamed && oneLine(r.Was) != "" {
		problems = append(problems, fmt.Sprintf("the requirement %q has the old name %q, but is not renamed", r.Name, r.Was))
	}
	if r.Change == plan.Removed && (one.reason == "" || one.migration == "") {
		problems = append(problems, fmt.Sprintf("the requirement %q is removed without a reason or without a migration", r.Name))
	}
	if r.Change == plan.Renamed && strings.TrimSpace(r.Was) == strings.TrimSpace(r.Name) {
		problems = append(problems, fmt.Sprintf("the requirement %q is renamed, but the new name is the old one", r.Name))
	}
	problems = append(problems, known.problems(r)...)
	old, ok := known.find(r.Folder(), strings.TrimSpace(r.Target()))
	if !ok {
		return problems
	}
	one.text = textOf(old, r.Text)
	// OpenSpec looks for exactly the name that stands in the repo, so that one is not made harmless.
	if r.Change == plan.Renamed {
		one.was, one.alsoChanges = old.Name, alsoChanges(old, r)
	} else {
		one.name = old.Name
	}
	if r.Change != plan.Removed {
		one.before, one.lost = old.Scenarios, lostScenarios(old, scenarioNames(r))
	}
	return problems
}

// isPlain reports whether plan.Complete made the requirement from one criterion.
func isPlain(r plan.Requirement) bool {
	return r.IsNew() && len(r.Scenarios) == 1 && r.Scenarios[0].Plain
}

// withStates returns the brief with the state and the places of the code behind each assumption that has a check.
func withStates(brief session.Brief, statements map[string]session.Statement, checks map[string]session.Check) session.Brief {
	brief.Assumptions = slices.Clone(brief.Assumptions)
	for i, text := range brief.Assumptions {
		for id, check := range checks {
			st, ok := statements[id]
			if ok && !st.Gone && st.Kind == session.KindAssumption && session.SameText(st.Text, text) {
				brief.Assumptions[i] = sentence(text) + " " + stateOf(check)
			}
		}
	}
	return brief
}

func stateOf(check session.Check) string {
	text := "State: " + check.State
	if check.Critical {
		text += " (critical)"
	}
	if len(check.Evidence) == 0 {
		return text + "."
	}
	var places []string
	for _, p := range check.Evidence {
		places = append(places, fmt.Sprintf("%s:%d: %s", p.File, p.Line, strings.TrimRight(p.Says, ". \n")))
	}
	return sentence(text + ". Code: " + strings.Join(places, "; "))
}

// sentence ends a text with a full stop if it has no such end.
func sentence(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasSuffix(text, ".") || strings.HasSuffix(text, "!") || strings.HasSuffix(text, "?") {
		return text
	}
	return text + "."
}

func designWith(brief session.Brief, p plan.Plan, capabilities []capability, requirements int, more entries, tech technical) string {
	d := design(brief, p, more, tech)
	if requirements > manyRequirements {
		d.line(fmt.Sprintf("This change has %d requirements. More than %d in one change are hard to review, so think about splitting it.", requirements, manyRequirements))
	}
	if without := withoutSpec(capabilities); len(without) > 0 {
		d.line("These epics have no spec.md, because no requirement belongs to them:")
		d.list(without)
	}
	tech.writeEnd(&d, brief, p)
	return d.String()
}

// groupNotes returns for each ticket the numbers of the requirements that it builds and of the
// groups in tasks.md that it waits for, such as " (R1, R4), waits for 1, 2".
func groupNotes(waves [][]plan.Ticket, spec plan.Spec) map[string]string {
	builds := map[string][]string{}
	for _, r := range spec.Requirements {
		for _, key := range ticketsOf(r.Scenarios...) {
			builds[key] = append(builds[key], r.ID)
		}
	}
	notes := map[string]string{}
	group := map[string]int{}
	for _, wave := range waves {
		for _, t := range wave {
			group[t.Key] = len(group) + 1
			if ids := builds[t.Key]; len(ids) > 0 {
				notes[t.Key] = " (" + strings.Join(ids, ", ") + ")"
			}
			var after []int
			for _, key := range t.After {
				after = append(after, group[key]) // in an earlier wave
			}
			slices.Sort(after)
			if after = slices.Compact(after); len(after) > 0 {
				notes[t.Key] += ", waits for " + strings.Trim(strings.ReplaceAll(fmt.Sprint(after), " ", ", "), "[]")
			}
		}
	}
	return notes
}

// ticketsOf returns the tickets whose criteria the scenarios carry, each once.
func ticketsOf(scenarios ...plan.Scenario) []string {
	var keys []string
	for _, s := range scenarios {
		for _, c := range s.Of {
			if !slices.Contains(keys, c.Ticket) {
				keys = append(keys, c.Ticket)
			}
		}
	}
	return keys
}

// traceability has a row for each scenario. requirements are those of spec, in the same order.
func traceability(spec plan.Spec, requirements []requirement, statements map[string]session.Statement) string {
	rows := []string{"| Statement | Requirement | Scenario | Ticket | Test |", "| --- | --- | --- | --- | --- |"}
	for i, r := range spec.Requirements {
		var from []string
		for _, n := range r.From {
			id := fmt.Sprintf("S%d", n)
			if s, ok := statements[id]; ok {
				text := joined(id, s.Text)
				if s.Gone {
					text += " (no longer in the brief)"
				}
				from = append(from, text)
			}
		}
		for j, s := range r.Scenarios {
			cells := []string{
				strings.Join(from, "; "),
				r.ID + " " + requirements[i].name,
				s.ID + " " + requirements[i].scenarios[j].name,
				strings.Join(ticketsOf(s), ", "),
				s.Test,
			}
			for k := range cells {
				cells[k] = cell(cells[k])
			}
			rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		}
	}
	d := document{}
	d.line("# Traceability")
	d.line("Each row leads from what a person said to the test that shows it. `" + unknown + "` means that it is not known.")
	d.line(strings.Join(rows, "\n"))
	return d.String()
}

// cell makes a text harmless in a table. Backslashes before a pipe are doubled, so that they do
// not take away the one that escapes it.
func cell(s string) string { return first(pipe.ReplaceAllString(inline(s), `$1$1\|`), unknown) }
