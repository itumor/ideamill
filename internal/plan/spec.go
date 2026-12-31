package plan

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// maxRequirement is the number of characters that the text of a requirement can have, at most.
const maxRequirement = 500

const (
	meets      = "The system SHALL meet this criterion: "
	meetsBelow = "The system SHALL meet the criterion in the scenario below."
)

// Spec holds the requirements that are made from the criteria of a plan, and its technical design.
type Spec struct {
	Last         int           `json:"last"` // the highest number given, also to a requirement that is gone
	Requirements []Requirement `json:"requirements"`

	// Design is nil if there is none. It is left out of the JSON then, so that the hash of such a specification stays.
	Design *Design `json:"design,omitempty"`

	// Sizes has one of the sizes below by the key of a ticket. A ticket without an entry has no known size. Like Design
	// it is left out of the JSON if there is none.
	Sizes map[string]string `json:"sizes,omitempty"`
}

// The sizes of a ticket. A large one should be split.
const (
	SizeSmall  = "small"
	SizeMedium = "medium"
	SizeLarge  = "large"
)

// IsSize reports whether the size is one of the three.
func IsSize(size string) bool { return size == SizeSmall || size == SizeMedium || size == SizeLarge }

// RequirementsOf returns the requirements that a ticket builds: those with a scenario that carries one of its criteria.
func (s Spec) RequirementsOf(ticket string) []Requirement {
	var found []Requirement
	for _, r := range s.Requirements {
		if slices.ContainsFunc(r.Scenarios, func(one Scenario) bool { return one.IsOf(ticket) }) {
			found = append(found, r)
		}
	}
	return found
}

// Requirement is one thing that the system has to do or to be.
type Requirement struct {
	ID        string     `json:"id"`   // R1, given by Go and never given again
	Epic      string     `json:"epic"` // key of the epic
	Name      string     `json:"name"` // unique in the epic
	Kind      string     `json:"kind"` // functional, quality, security, privacy, compatibility, operation
	Text      string     `json:"text"` // with SHALL or MUST, at most 500 characters
	Critical  bool       `json:"critical"`
	From      []int      `json:"from"` // numbers of statements
	Scenarios []Scenario `json:"scenarios"`

	// Edited says that a person corrected it, so no model words it again. It is left out of the JSON otherwise, so
	// that the hash of a specification without it stays.
	Edited bool `json:"edited,omitempty"`

	// The rest says what happens to a requirement that the repo has already.
	Change    string `json:"change,omitempty"`    // one of the kinds below; empty means added
	Spec      string `json:"spec,omitempty"`      // folder of the capability in openspec/specs; empty means the epic
	Was       string `json:"was,omitempty"`       // the old name of a renamed one
	Reason    string `json:"reason,omitempty"`    // why it is removed, or why a scenario goes away, which it names
	Migration string `json:"migration,omitempty"` // what takes the place of a removed one
}

// The kinds of a change of a requirement. A renamed one can have another text and other scenarios too.
const (
	Added    = "added"
	Modified = "modified"
	Removed  = "removed"
	Renamed  = "renamed"
)

// Folder returns the name of the capability to which the requirement belongs.
func (r Requirement) Folder() string {
	if r.Spec != "" {
		return r.Spec
	}
	return r.Epic
}

// IsNew reports whether the requirement is added.
func (r Requirement) IsNew() bool { return r.Change == "" || r.Change == Added }

// Target returns the name of the existing requirement that changes, or "" for one that is added.
func (r Requirement) Target() string {
	switch {
	case r.IsNew():
		return ""
	case r.Change == Renamed:
		return r.Was
	}
	return r.Name
}

// Scenario is one case that shows whether a requirement is met.
type Scenario struct {
	ID    string      `json:"id"` // R1.1
	Name  string      `json:"name"`
	Given []string    `json:"given"`
	When  []string    `json:"when"`
	Then  []string    `json:"then"`
	Of    []Criterion `json:"of"`    // the criteria that it carries
	Test  string      `json:"test"`  // how it is checked
	Plain bool        `json:"plain"` // Go wrote it without a model
}

// IsOf reports whether the scenario carries a criterion of the ticket.
func (s Scenario) IsOf(ticket string) bool {
	return slices.ContainsFunc(s.Of, func(c Criterion) bool { return c.Ticket == ticket })
}

// Criterion is one acceptance criterion of a ticket.
type Criterion struct {
	Ticket string `json:"ticket"` // key of the ticket
	Text   string `json:"text"`   // word for word
}

// Complete returns the specification with a plain requirement for each criterion of the plan that
// no scenario carries. It changes neither the plan nor the specification that it gets.
func Complete(plan Plan, spec Spec) Spec {
	spec.Requirements = slices.Clone(spec.Requirements)
	carried := map[Criterion]bool{}
	names := map[string]bool{}
	for _, r := range spec.Requirements {
		if n, ok := requirementNumber(r.ID); ok {
			spec.Last = max(spec.Last, n)
		}
		names[nameKey(r.Epic, r.Name)] = true
		names[nameKey(r.Folder(), r.Name)] = true
		names[nameKey(r.Folder(), r.Was)] = true
		for _, s := range r.Scenarios {
			for _, c := range s.Of {
				carried[c] = true
			}
		}
	}
	for _, t := range plan.Tickets {
		title := oneLine(t.Title)
		if title == "" {
			title = t.Key
		}
		for _, text := range t.Acceptance {
			c := Criterion{Ticket: t.Key, Text: text}
			if strings.TrimSpace(text) == "" || carried[c] {
				continue
			}
			carried[c] = true
			name := title
			for n := 2; names[nameKey(t.Epic, name)]; n++ {
				name = fmt.Sprintf("%s (%d)", title, n)
			}
			names[nameKey(t.Epic, name)] = true
			spec.Last++
			spec.Requirements = append(spec.Requirements, plainRequirement(spec.Last, t.Epic, name, title, c))
		}
	}
	return spec
}

// plainRequirement says only what the criterion says.
func plainRequirement(number int, epic, name, title string, c Criterion) Requirement {
	id := fmt.Sprintf("R%d", number)
	s := Scenario{ID: id + ".1", Name: name, Of: []Criterion{c}, Plain: true}
	if when, then, ok := Split(oneLine(c.Text)); ok {
		s.Name, s.When, s.Then = when, []string{when}, []string{then}
	} else {
		s.When, s.Then = []string{`the ticket "` + title + `" is checked`}, []string{c.Text}
	}
	text := meets + c.Text
	if length(text) > maxRequirement {
		text = meetsBelow
	}
	return Requirement{ID: id, Epic: epic, Name: name, Kind: "functional", Text: text, Scenarios: []Scenario{s}}
}

// requirementID has a limit of digits, so that the next number always fits into an int.
var requirementID = regexp.MustCompile(`^R([1-9][0-9]{0,8})$`)

// requirementNumber returns 12 for R12, and false for everything that is not such an identifier.
func requirementNumber(id string) (int, bool) {
	parts := requirementID.FindStringSubmatch(id)
	if parts == nil {
		return 0, false
	}
	n, err := strconv.Atoi(parts[1])
	return n, err == nil
}

// nameKey is equal for names that differ only in the case of their letters.
func nameKey(epic, name string) string { return epic + "\n" + strings.ToLower(oneLine(name)) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// length counts characters as OpenSpec does, which is a program in JavaScript.
func length(s string) int { return len(utf16.Encode([]rune(s))) }
