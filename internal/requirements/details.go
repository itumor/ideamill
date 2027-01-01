package requirements

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// DetailsSchema is the list details in the schema of an answer that also has the list requirements.
const DetailsSchema = `"details": {"type": "array", "description": "Requirements with an empty from that only protect a confirmed statement; empty if there is none", "items": {
"type": "object", "additionalProperties": false, "required": ["requirement", "statement", "reason"], "properties": {
"requirement": {"type": "string", "description": "The place in the list requirements of this answer, counted from 1, such as 2; for one that exists already its number, such as R2"},
"statement": {"type": "integer", "description": "Number of the confirmed statement that it protects"},
"reason": {"type": "string", "description": "One plain sentence"}}}}`

// askingForDetails adds the list details to a schema that askingForNoRequirement returned. It is required there and accepted
// if it is missing, as no_requirement.
var askingForDetails = strings.NewReplacer(
	`"sizes", "no_requirement"], "properties": {`, `"sizes", "no_requirement", "details"], "properties": {
`+DetailsSchema+`,`,
).Replace

// GivenDetail is an entry of the list details as a model returns it. A new requirement has no number yet then, so the entry
// names it by its place in the same answer.
type GivenDetail struct {
	Place  int    // in the list requirements, counted from 1; 0 if ID names the requirement
	ID     string // number of a requirement that exists already: R1
	Detail session.Detail
}

var requirementID = regexp.MustCompile(`^R[0-9]+$`)

// ReadDetails returns the entries of the list details, without what is no such entry. Their Detail has no text yet.
func ReadDetails(list json.RawMessage) []GivenDetail {
	var entries []json.RawMessage
	if json.Unmarshal(list, &entries) != nil {
		return nil
	}
	var given []GivenDetail
	for _, entry := range entries {
		var one struct {
			Requirement any
			Statement   int
			Reason      string
		}
		if json.Unmarshal(entry, &one) != nil || one.Statement < 1 || oneLine(one.Reason) == "" {
			continue
		}
		detail := GivenDetail{Detail: session.Detail{Statement: "S" + strconv.Itoa(one.Statement), Reason: oneLine(one.Reason)}}
		switch name := one.Requirement.(type) {
		case float64:
			detail.Place = int(name)
		case string:
			if name = strings.TrimSpace(name); requirementID.MatchString(name) {
				detail.ID = name
			} else {
				detail.Place, _ = strconv.Atoi(name)
			}
		}
		if detail.ID != "" || detail.Place > 0 {
			given = append(given, detail)
		}
	}
	return given
}

// wording is what tells the new requirements of an answer apart while they have no numbers.
type wording struct{ epic, name, text string }

func wordingOf(r plan.Requirement) wording { return wording{r.Epic, r.Name, r.Text} }

// note keeps the details of an answer: those of its own requirements by their words, and the others by their number.
func (w *writer) note(given []GivenDetail, added []plan.Requirement) {
	for _, one := range given {
		switch {
		case one.ID != "":
			w.detailsByID[one.ID] = one.Detail
		case one.Place <= len(added):
			w.details[wordingOf(added[one.Place-1])] = one.Detail
		}
	}
}

// detailsOf returns the details by the numbers that the requirements without a source have in spec. What belongs to a requirement
// that was left out is not among them.
func (w *writer) detailsOf(spec plan.Spec) map[string]session.Detail {
	entries := map[string]session.Detail{}
	for _, r := range spec.Requirements {
		entry, ok := w.details[wordingOf(r)]
		if w.isOld(r.ID) {
			entry, ok = w.detailsByID[r.ID]
		}
		if ok && len(r.From) == 0 {
			entry.Text = r.Text
			entries[r.ID] = entry
		}
	}
	return entries
}

func (w *writer) isOld(id string) bool {
	for _, r := range w.old.Requirements {
		if r.ID == id {
			return true
		}
	}
	return false
}
