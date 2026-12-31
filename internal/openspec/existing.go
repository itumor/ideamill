package openspec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

var (
	fence        = regexp.MustCompile("^(`{3,}|~{3,})")
	header       = regexp.MustCompile(`^(#{1,4})\s+(\S.*)$`)
	requirementH = regexp.MustCompile(`(?i)^Requirement:\s*(\S.*)$`)
	scenarioH    = regexp.MustCompile(`(?i)^Scenario:\s*`)
	existingStep = regexp.MustCompile(`^\s*(?:[-*+]\s+)?(?:\*\*(?i:(GIVEN|WHEN|THEN|AND)):?\*\*:?|(GIVEN|WHEN|THEN|AND):?)\s+(\S.*)$`)
)

// Parse reads the specification of the capability name, which is the text of openspec/specs/<name>/spec.md. What
// stands outside of Purpose and Requirements does not count. Comments, such as the numbers of Ideamill, are left out,
// but not in code.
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
	var code codeBlock
	for _, line := range strings.Split(withoutComments(text), "\n") {
		parts := header.FindStringSubmatch(line)
		if code.has(line) || parts == nil {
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

// codeBlock follows the lines of a text. It is the mark of the block of code that is open, or empty.
type codeBlock string

// has reports whether the next line belongs to a block of code, also as its first or last line. Only a mark that is at
// least as long as the first one ends the block, so that one block can show another.
func (b *codeBlock) has(line string) bool {
	line = strings.TrimSpace(line)
	if *b != "" {
		if strings.HasPrefix(line, string(*b)) && strings.Trim(line, string((*b)[:1])) == "" {
			*b = ""
		}
		return true
	}
	mark := fence.FindString(line)
	if mark == "" || mark[0] == '`' && strings.Contains(line[len(mark):], "`") { // the second is code inside of a line
		return false
	}
	*b = codeBlock(mark)
	return true
}

// withoutComments removes the HTML comments. What only looks like one stays, because a changed requirement replaces the
// old one, and nobody would see that something is missing: a comment in code, one that does not end, one that starts
// inside of a paragraph and does not end there, and one with the start of another comment in it.
func withoutComments(text string) string {
	var out strings.Builder
	var code codeBlock
	for text != "" {
		line, _, _ := strings.Cut(text, "\n")
		if code.has(line) || strings.TrimSpace(line) == "" || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			n := min(len(line)+1, len(text))
			out.WriteString(text[:n])
			text = text[n:]
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "<!--") { // such a comment can have empty lines and headings
			if n := commentAt(strings.TrimLeft(text, " ")); n > 0 {
				text = strings.TrimLeft(text, " ")[n:]
				rest, _, _ := strings.Cut(text, "\n")
				out.WriteString(withoutInlineComments(rest))
				text = text[len(rest):]
				if text != "" {
					out.WriteString("\n")
					text = text[1:]
				}
				continue
			}
		}
		n := paragraph(text)
		out.WriteString(withoutInlineComments(text[:n]))
		text = text[n:]
	}
	return out.String()
}

// paragraph returns the length of the lines at the start of text that belong together.
func paragraph(text string) int {
	n := 0
	for line := range strings.Lines(text) {
		trimmed := strings.TrimSpace(line)
		if n > 0 && (trimmed == "" || startsBlock.MatchString(trimmed) || strings.HasPrefix(trimmed, "<!--")) {
			break
		}
		n += len(line)
		if header.MatchString(strings.TrimRight(line, "\n")) {
			break
		}
	}
	return n
}

// withoutInlineComments removes the comments of one paragraph that are not in backticks.
func withoutInlineComments(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		n := 1
		switch {
		case text[i] == '\\' && i+1 < len(text):
			n = 2
		case text[i] == '`':
			n = codeAt(text[i:])
		default:
			if size := commentAt(text[i:]); size > 0 {
				i += size
				continue
			}
		}
		out.WriteString(text[i : i+n])
		i += n
	}
	return out.String()
}

// codeAt returns the length of the code at the start of text, or only of its backticks if as many do not follow.
func codeAt(text string) int {
	mark := len(text) - len(strings.TrimLeft(text, "`"))
	for i := mark; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		n := len(text[i:]) - len(strings.TrimLeft(text[i:], "`"))
		i += n
		if n == mark {
			return i
		}
	}
	return mark
}

// commentAt returns the length of the comment at the start of text, or 0.
func commentAt(text string) int {
	rest, ok := strings.CutPrefix(text, "<!--")
	if !ok {
		return 0
	}
	inside, _, ok := strings.Cut(rest, "-->")
	if !ok || strings.Contains(inside, "<!--") {
		return 0
	}
	return len("<!--") + len(inside) + len("-->")
}

// OldText returns the text of an existing requirement as it stands in the repo if text says the same and differs only
// in its lines and spaces, otherwise text.
func OldText(old session.ExistingRequirement, text string) string {
	if block(old.Text) == block(text) {
		return old.Text
	}
	return text
}

// textOf returns the text for the file. One that stays keeps its paragraphs and lists, because it replaces the old one.
func textOf(old session.ExistingRequirement, text string) string {
	if block(old.Text) != block(text) {
		return block(text)
	}
	var code codeBlock
	for line := range strings.Lines(old.Text) {
		code.has(line)
	}
	if code != "" { // the rest of the file would become code too
		return block(text)
	}
	return old.Text
}

// scenarioBefore returns the first scenario with this name that is not used yet, and marks it.
func scenarioBefore(old []session.ExistingScenario, used map[int]bool, name string) (session.ExistingScenario, bool) {
	for i, s := range old {
		if !used[i] && inline(s.Name) == inline(name) {
			used[i] = true
			return s, true
		}
	}
	return session.ExistingScenario{}, false
}

// stepsOf returns the steps for the file. One that the scenario has already stays exactly as it stands in the repo.
func stepsOf(old, now []string) []string {
	out := prefixed("", now)
	for i, text := range out {
		if j := slices.IndexFunc(old, func(was string) bool { return inline(was) == text }); j >= 0 {
			out[i] = old[j]
		}
	}
	return out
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
	if why := e[folder].Unread; why != "" {
		add("nobody can tell whether the requirement %q stands in %s, because that file was not read: %s", first(r.Target(), r.Name), fileOf(folder), strings.TrimRight(why, ". "))
		return out
	}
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
	if r.Change == plan.Renamed && alsoChanges(old, r) {
		// Only now the text stands in a file.
		if n := length(textOf(old, r.Text)); n > maxRequirement {
			add("the text of the requirement %q has %d characters, at most %d are allowed", r.Name, n, maxRequirement)
		}
		if !duty.MatchString(r.Text) {
			add("the text of the requirement %q has neither SHALL nor MUST", r.Name)
		}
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

// unnamed returns the lost names that do not stand in the reason as words of their own, with the same letters. The
// longest names are looked up first, also those that stay, so that "Limit reached" does not count for "Limit" too.
func unnamed(lost, stay []string, reason string) []string {
	reason = inline(reason)
	all := slices.Concat(lost, stay)
	slices.SortStableFunc(all, func(a, b string) int { return len(b) - len(a) })
	said := map[string]bool{}
	for _, name := range all {
		name = inline(name)
		var found bool
		if reason, found = cutWords(reason, name); found {
			said[name] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(lost), func(name string) bool { return said[inline(name)] })
}

// cutWords replaces each place where words stand in text and are no part of a longer word.
func cutWords(text, words string) (rest string, found bool) {
	if words == "" {
		return text, false
	}
	firstRune, _ := utf8.DecodeRuneInString(words)
	lastRune, _ := utf8.DecodeLastRuneInString(words)
	for at := 0; ; {
		i := strings.Index(text[at:], words)
		if i < 0 {
			return text, found
		}
		start, end := at+i, at+i+len(words)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if inWord(before) && inWord(firstRune) || inWord(lastRune) && inWord(after) {
			_, size := utf8.DecodeRuneInString(text[start:])
			at = start + size
			continue
		}
		text, found = text[:start]+"\n"+text[end:], true
		at = start + 1
	}
}

func inWord(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_')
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
