package openspec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

var (
	comment      = regexp.MustCompile(`(?s)<!--.*?-->`)
	header       = regexp.MustCompile(`^(#{1,4})\s+(\S.*)$`)
	requirementH = regexp.MustCompile(`(?i)^Requirement:\s*(\S.*)$`)
	scenarioH    = regexp.MustCompile(`(?i)^Scenario:\s*`)
	existingStep = regexp.MustCompile(`^\s*(?:[-*+]\s+)?(?:\*\*(?i:(GIVEN|WHEN|THEN|AND)):?\*\*:?|(GIVEN|WHEN|THEN|AND):?)\s+(\S.*)$`)
)

// Parse reads the specification of the capability name, which is the text of openspec/specs/<name>/spec.md. What
// stands outside of Purpose and Requirements does not count. Comments, such as the numbers of Ideamill, are left out.
func Parse(name, text string) session.Capability {
	c := session.Capability{Name: name, Requirements: []session.ExistingRequirement{}}
	var part string
	var body []string // since the last heading
	var requirement *session.ExistingRequirement
	var scenario *session.ExistingScenario
	flush := func() {
		text := strings.TrimSpace(strings.Join(body, "\n"))
		body = nil
		switch {
		case part == "purpose":
			c.Purpose = joinParts(c.Purpose, text)
		case scenario != nil:
			readSteps(scenario, text)
			requirement.Scenarios = append(requirement.Scenarios, *scenario)
			scenario = nil
		case requirement != nil:
			requirement.Text = joinParts(requirement.Text, text)
		}
	}
	closeRequirement := func() {
		flush()
		if requirement != nil {
			c.Requirements = append(c.Requirements, *requirement)
			requirement = nil
		}
	}
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	fence := ""
	for _, line := range strings.Split(comment.ReplaceAllString(text, ""), "\n") {
		if mark := fenceOf(line); mark != "" && (fence == "" || strings.HasPrefix(mark, fence)) {
			if fence == "" {
				fence = mark
			} else {
				fence = ""
			}
			body = append(body, line)
			continue
		}
		parts := header.FindStringSubmatch(line)
		if fence != "" || parts == nil {
			body = append(body, line)
			continue
		}
		title := strings.TrimSpace(parts[2])
		switch len(parts[1]) {
		case 1, 2:
			closeRequirement()
			part = strings.ToLower(title)
		case 3:
			if part != "requirements" {
				body = append(body, line)
				continue
			}
			closeRequirement()
			if found := requirementH.FindStringSubmatch(title); found != nil {
				requirement = &session.ExistingRequirement{Name: found[1], Scenarios: []session.ExistingScenario{}}
			}
		case 4:
			if requirement == nil {
				body = append(body, line)
				continue
			}
			flush()
			scenario = &session.ExistingScenario{
				Name:  strings.TrimSpace(scenarioH.ReplaceAllString(title, "")),
				Given: []string{}, When: []string{}, Then: []string{},
			}
		}
	}
	closeRequirement()
	return c
}

func joinParts(a, b string) string { return strings.TrimSpace(a + "\n\n" + b) }

// fenceOf returns the first three characters of a line that starts or ends a block of code.
func fenceOf(line string) string {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
		return line[:3]
	}
	return ""
}

// readSteps fills the steps, or Text if they cannot be written as GIVEN, WHEN and THEN without a loss.
func readSteps(s *session.ExistingScenario, text string) {
	order := []string{"GIVEN", "WHEN", "THEN"}
	lists := map[string]*[]string{"GIVEN": &s.Given, "WHEN": &s.When, "THEN": &s.Then}
	at, last := -1, ""
	understood := !strings.Contains(text, "```") && !strings.Contains(text, "~~~")
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := existingStep.FindStringSubmatch(line)
		if parts == nil {
			// A step can go on in the next line, but a list below it would lose its form.
			rest := strings.TrimSpace(line)
			if last == "" || rest == line || startsBlock.MatchString(rest) {
				understood = false
				break
			}
			list := lists[last]
			(*list)[len(*list)-1] += " " + rest
			continue
		}
		kind := strings.ToUpper(parts[1] + parts[2])
		if kind == "AND" {
			kind = last
		} else if i := slices.Index(order, kind); i > at {
			at = i
		} else {
			kind = "" // the second WHEN of a scenario is another case
		}
		if kind == "" {
			understood = false
			break
		}
		last = kind
		*lists[kind] = append(*lists[kind], strings.TrimSpace(parts[3]))
	}
	if !understood || len(s.When) == 0 || len(s.Then) == 0 {
		s.Given, s.When, s.Then, s.Text = []string{}, []string{}, []string{}, text
	}
}

// existingSpecs are the specifications of the repo by the name of their capability.
type existingSpecs map[string]session.Capability

func byName(list []session.Capability) existingSpecs {
	specs := existingSpecs{}
	for _, c := range list {
		specs[c.Name] = c
	}
	return specs
}

// find returns the requirement with exactly this name.
func (e existingSpecs) find(folder, name string) (session.ExistingRequirement, bool) {
	list := e[folder].Requirements
	i := slices.IndexFunc(list, func(r session.ExistingRequirement) bool { return r.Name == name })
	if i < 0 {
		return session.ExistingRequirement{}, false
	}
	return list[i], true
}

// has reports whether a new requirement with this name would be hard to tell from one that exists. The case of the
// letters does not count, as inside of a change.
func (e existingSpecs) has(folder, name string) bool {
	return slices.ContainsFunc(e[folder].Requirements, func(r session.ExistingRequirement) bool { return sameName(r.Name, name) })
}

func sameName(a, b string) bool { return scenarioKey(a) == scenarioKey(b) }

// scenarioKey is equal for names that are the same in a file.
func scenarioKey(name string) string { return strings.ToLower(inline(name)) }

func fileOf(folder string) string { return "openspec/specs/" + folder + "/spec.md" }

// Target returns the existing requirement that r changes, if there is one with exactly that name.
func Target(existing []session.Capability, r plan.Requirement) (session.ExistingRequirement, bool) {
	if r.IsNew() {
		return session.ExistingRequirement{}, false
	}
	return byName(existing).find(r.Folder(), strings.TrimSpace(r.Target()))
}

// Problems returns what is wrong with a requirement in view of the specifications that the repo has: an unknown
// capability or target, a new name that exists, and scenarios that get lost without a word in Reason. What
// plan.CheckSpec finds is not repeated.
func Problems(existing []session.Capability, r plan.Requirement) []string {
	return byName(existing).problems(r)
}

func (e existingSpecs) problems(r plan.Requirement) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	folder := r.Folder()
	if _, known := e[folder]; !known && (r.Spec != "" && r.Spec != r.Epic || !r.IsNew()) {
		target := ""
		if !r.IsNew() {
			target = fmt.Sprintf(", so there is no requirement %q to change", r.Target())
		}
		add("the repo has no specification %s%s", fileOf(folder), target)
		return out
	}
	if r.IsNew() {
		if e.has(folder, r.Name) {
			add("the requirement %q is added, but %s has one with this name", r.Name, fileOf(folder))
		}
		return out
	}
	old, ok := e.find(folder, strings.TrimSpace(r.Target()))
	if !ok {
		add("the requirement %q, which is %s, does not stand in %s", r.Target(), r.Change, fileOf(folder))
		return out
	}
	if r.Change == plan.Renamed && !sameName(r.Name, old.Name) && e.has(folder, r.Name) {
		add("the new name %q stands in %s already", r.Name, fileOf(folder))
	}
	if r.Change != plan.Removed {
		for _, name := range unnamed(lostScenarios(old, scenarioNames(r)), scenarioNames(r), r.Reason) {
			add("the requirement %q loses the scenario %q, and the reason does not name it", old.Name, name)
		}
	}
	return out
}

func scenarioNames(r plan.Requirement) []string {
	var names []string
	for _, s := range r.Scenarios {
		names = append(names, s.Name)
	}
	return names
}

// lostScenarios returns the names of the scenarios of old that are not among names. A name that old has twice has to
// be there twice.
func lostScenarios(old session.ExistingRequirement, names []string) []string {
	left := map[string]int{}
	for _, name := range names {
		left[scenarioKey(name)]++
	}
	var lost []string
	for _, s := range old.Scenarios {
		if key := scenarioKey(s.Name); left[key] > 0 {
			left[key]--
		} else {
			lost = append(lost, s.Name)
		}
	}
	return lost
}

// unnamed returns the lost names that do not stand in the reason. The longest names are looked up first, also those that
// stay, so that "Limit reached" does not count for "Limit" too.
func unnamed(lost, stay []string, reason string) []string {
	reason = scenarioKey(reason)
	all := slices.Concat(lost, stay)
	slices.SortStableFunc(all, func(a, b string) int { return len(b) - len(a) })
	said := map[string]bool{}
	for _, name := range all {
		if key := scenarioKey(name); key != "" && strings.Contains(reason, key) {
			said[key] = true
			reason = strings.ReplaceAll(reason, key, "\n")
		}
	}
	return slices.DeleteFunc(slices.Clone(lost), func(name string) bool { return said[scenarioKey(name)] })
}

// alsoChanges reports whether a renamed requirement has another text or other scenarios than before.
func alsoChanges(old session.ExistingRequirement, r plan.Requirement) bool {
	if block(old.Text) != block(r.Text) || len(old.Scenarios) != len(r.Scenarios) {
		return true
	}
	for i, s := range r.Scenarios {
		was := old.Scenarios[i]
		if inline(was.Name) != inline(s.Name) || !sameSteps(was.Given, s.Given) || !sameSteps(was.When, s.When) || !sameSteps(was.Then, s.Then) {
			return true
		}
	}
	return false
}

func sameSteps(a, b []string) bool { return slices.Equal(prefixed("", a), prefixed("", b)) }
