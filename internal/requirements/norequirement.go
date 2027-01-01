package requirements

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// askingForNoRequirement adds the list no_requirement to schema or changeSchema. The list is required there, because strict
// schemas have no optional fields, but an answer without it is accepted.
var askingForNoRequirement = strings.NewReplacer(
	`"required": ["requirements", "sizes"], "properties": {`, `"required": ["requirements", "sizes", "no_requirement"], "properties": {
"no_requirement": {"type": "array", "description": "Decisions that are not about what the program does; empty if there is none", "items": {
"type": "object", "additionalProperties": false, "required": ["statement", "reason"], "properties": {
"statement": {"type": "integer", "description": "Number of a statement of the kind decision"},
"reason": {"type": "string", "description": "One sentence"}}}},`,
).Replace

// reasons returns why statements need no requirement, by their number, without what is no such entry.
func (a sizedAnswer) reasons() map[int]string {
	var entries []json.RawMessage
	if json.Unmarshal(a.NoRequirement, &entries) != nil {
		return nil
	}
	reasons := map[int]string{}
	for _, entry := range entries {
		var one struct {
			Statement int
			Reason    string
		}
		if json.Unmarshal(entry, &one) == nil && oneLine(one.Reason) != "" {
			reasons[one.Statement] = oneLine(one.Reason)
		}
	}
	return reasons
}

// noRequirement returns the entries that count: for a decision that no requirement of spec names and of which no person said
// that it needs one. The model is asked for each epic, so only the whole specification shows what is named.
func (w *writer) noRequirement(spec plan.Spec) map[string]session.NoRequirement {
	entries := map[string]session.NoRequirement{}
	for _, st := range w.statements {
		reason, ok := w.without[st.Number]
		named := slices.ContainsFunc(spec.Requirements, func(r plan.Requirement) bool { return slices.Contains(r.From, st.Number) })
		if ok && st.Kind == session.KindDecision && !st.Needs && !named {
			entries["S"+strconv.Itoa(st.Number)] = session.NoRequirement{Text: st.Text, Reason: reason}
		}
	}
	return entries
}
