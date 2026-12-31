package plan

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	duty           = regexp.MustCompile(`\b(SHALL|MUST)\b`)
	scenarioNumber = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// CheckSpec returns all problems of the specification of a plan, always in the same order: the
// requirements with their scenarios, then the criteria that no scenario carries, then what
// CheckDesign finds. The key of a
// problem is the identifier of the requirement or the scenario, or the key of the ticket.
// The source of a requirement is what its scenarios carry, so an empty From is no problem. A modified or renamed
// requirement also has the scenarios that stay as they are, and those need no criterion. Whether the repo has the
// requirement that changes is not checked here, so the text of a renamed one is not either: if it is the old one, it
// stands in no file. openspec.Problems looks at it.
func CheckSpec(plan Plan, spec Spec) []Problem {
	var problems []Problem
	add := func(key, format string, args ...any) {
		problems = append(problems, Problem{Key: key, Text: fmt.Sprintf(format, args...)})
	}

	epics := map[string]bool{}
	for _, e := range plan.Epics {
		epics[e.Key] = true
	}
	tickets := map[string]bool{}
	criteria := map[Criterion]bool{}
	for _, t := range plan.Tickets {
		tickets[t.Key] = true
		for _, text := range t.Acceptance {
			if strings.TrimSpace(text) != "" {
				criteria[Criterion{t.Key, text}] = true
			}
		}
	}

	ids := map[string]bool{}
	names := map[string]bool{}
	carried := map[Criterion]bool{}
	for _, r := range spec.Requirements {
		if n, ok := requirementNumber(r.ID); !ok {
			add(r.ID, "the requirement %q has the wrong number %q, it must be like R1", r.Name, r.ID)
		} else if n > spec.Last {
			add(r.ID, "the requirement has a higher number than the last one given, which is %d", spec.Last)
		}
		if ids[r.ID] {
			add(r.ID, "two requirements have the number %q", r.ID)
		}
		ids[r.ID] = true
		if !epics[r.Epic] {
			add(r.ID, "the requirement names the epic %q, which does not exist", r.Epic)
		}
		if key := nameKey(r.Folder(), r.Name); names[key] && r.Spec == "" {
			add(r.ID, "two requirements of the epic %q have the name %q", r.Epic, r.Name)
		} else if names[key] {
			add(r.ID, "two requirements of the capability %q have the name %q", r.Spec, r.Name)
		} else {
			names[key] = true
		}
		checkChange(r, add)
		if key := nameKey(r.Folder(), r.Was); r.Change == Renamed && key != nameKey(r.Folder(), r.Name) {
			if names[key] {
				add(r.ID, "two requirements of the capability %q have the name %q", r.Folder(), r.Was)
			}
			names[key] = true
		}
		if n := length(r.Text); n > maxRequirement && r.Change != Removed && r.Change != Renamed {
			add(r.ID, "the text of the requirement has %d characters, at most %d are allowed", n, maxRequirement)
		}
		if !duty.MatchString(r.Text) && r.Change != Removed && r.Change != Renamed {
			add(r.ID, "the text of the requirement has neither SHALL nor MUST")
		}
		if len(r.Scenarios) == 0 {
			add(r.ID, "the requirement has no scenario")
		}

		sourced := false
		scenarioIDs := map[string]bool{}
		for _, s := range r.Scenarios {
			if number, ok := strings.CutPrefix(s.ID, r.ID+"."); !ok || !scenarioNumber.MatchString(number) {
				add(s.ID, "the scenario %q has the wrong number %q, it must be like %s.1", s.Name, s.ID, r.ID)
			}
			if scenarioIDs[s.ID] {
				add(s.ID, "two scenarios have the number %q", s.ID)
			}
			scenarioIDs[s.ID] = true
			if countFilled(s.When) == 0 {
				add(s.ID, "the scenario has no when")
			}
			if countFilled(s.Then) == 0 {
				add(s.ID, "the scenario has no then")
			}
			if len(s.Of) == 0 && r.Change != Modified && r.Change != Renamed {
				add(s.ID, "the scenario has no source: it names no criterion")
			}
			for _, c := range s.Of {
				sourced = true
				switch {
				case !tickets[c.Ticket]:
					add(s.ID, "the scenario names the ticket %q, which does not exist", c.Ticket)
				case !criteria[c]:
					add(s.ID, "the scenario names the criterion %q, which the ticket %q does not have", c.Text, c.Ticket)
				}
				carried[c] = true
			}
		}
		if !sourced {
			add(r.ID, "the requirement has no source: none of its scenarios names a criterion")
		}
	}

	for _, t := range plan.Tickets {
		for _, text := range t.Acceptance {
			c := Criterion{t.Key, text}
			if criteria[c] && !carried[c] {
				add(t.Key, "no scenario carries the criterion %q", text)
				carried[c] = true // a criterion that is listed twice is one problem
			}
		}
	}
	return append(problems, CheckDesign(plan, spec)...)
}

// checkChange finds what is missing for the kind of the change.
func checkChange(r Requirement, add func(key, format string, args ...any)) {
	switch r.Change {
	case "", Added, Modified, Removed, Renamed:
	default:
		add(r.ID, "the change %q does not exist, use %s, %s, %s or %s", r.Change, Added, Modified, Removed, Renamed)
		return
	}
	if !r.IsNew() && r.Spec == "" {
		add(r.ID, "the requirement is %s, but names no capability in spec", r.Change)
	}
	if r.Change == Removed && (strings.TrimSpace(r.Reason) == "" || strings.TrimSpace(r.Migration) == "") {
		add(r.ID, "the requirement is removed, so it needs a reason and a migration")
	}
	switch was := strings.TrimSpace(r.Was); {
	case r.Change == Renamed && was == "":
		add(r.ID, "the requirement is renamed, but was does not have the old name")
	case r.Change == Renamed && was == strings.TrimSpace(r.Name):
		add(r.ID, "the requirement is renamed, but the old name %q is the new one too", was)
	case r.Change != Renamed && was != "":
		add(r.ID, "the requirement has the old name %q in was, but is not renamed", was)
	}
}
