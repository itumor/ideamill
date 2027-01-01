package session

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Kinds of statements: the fields of the brief.
const (
	KindProblem    = "problem"
	KindUsers      = "users"
	KindOutcome    = "outcome"
	KindInScope    = "in_scope"
	KindOutOfScope = "out_of_scope"
	KindConstraint = "constraint"
	KindDecision   = "decision"
	KindAssumption = "assumption"
	KindRisk       = "risk"
	KindTerm       = "term"
)

// NoMessage is the Message of a statement that no round of the interview made, such as a scope
// item that was moved in the plan, or of one from a file that is older than the numbers.
const NoMessage = -1

const idPrefix = "S"

// Statement is an entry of the brief with a number that is never given to anything else in the
// same session. One that left the brief stays here and is Gone.
type Statement struct {
	ID        string `json:"id"` // S1, S2 and so on
	Kind      string `json:"kind"`
	Text      string `json:"text"`      // of a decision its What, of a term "name: meaning"
	Message   int    `json:"message"`   // index in Session.Messages of what the person said in the round where it appeared, or NoMessage
	Confirmed bool   `json:"confirmed"` // it leaves or changes only with words of the person
	Gone      bool   `json:"gone"`
}

// Replacement says that the person changed a statement or took it back.
type Replacement struct {
	Old   string `json:"old"`   // text of the statement
	New   string `json:"new"`   // its new text, empty if it goes away
	Quote string `json:"quote"` // words of the new message that ask for it
}

// NumberStatements compares Statements with the brief: an equal text of the same kind keeps its
// number, so does one that replaced rewords, a new one gets the next number, and one that is
// missing is gone. A check leaves with its statement and when that is reworded. An assumption that became a decision is gone
// too, and Followed notes the number of that decision. message is the index of what the person said, or NoMessage.
func (s *Session) NumberStatements(message int, replaced []Replacement) {
	statements := make(map[string]Statement, len(s.Statements))
	maps.Copy(statements, s.Statements)
	highest := 0
	left := []string{} // ids of the old statements without a place in the new brief, in order
	for _, id := range sortedIDs(statements) {
		highest = max(highest, number(id))
		if !statements[id].Gone {
			left = append(left, id)
		}
	}
	// keep gives the number of the first statement in left with that text to entry.
	keep := func(entry Statement, text string) bool {
		i := slices.IndexFunc(left, func(id string) bool {
			return statements[id].Kind == entry.Kind && SameText(statements[id].Text, text)
		})
		if i < 0 {
			return false
		}
		old := statements[left[i]]
		old.Text = entry.Text
		statements[left[i]] = old
		left = slices.Delete(left, i, i+1)
		return true
	}

	// All equal texts come first, so that no rewording takes the number of one that stays.
	added := slices.DeleteFunc(s.Brief.statements(), func(entry Statement) bool { return keep(entry, entry.Text) })
	added = slices.DeleteFunc(added, func(entry Statement) bool {
		return slices.ContainsFunc(replaced, func(r Replacement) bool {
			return SameText(r.New, entry.Text) && keep(entry, r.Old)
		})
	})
	for _, id := range left {
		old := statements[id]
		old.Gone = true
		statements[id] = old
	}
	for _, entry := range added {
		highest++
		entry.ID, entry.Message = idPrefix+strconv.Itoa(highest), message
		statements[entry.ID] = entry
	}
	old := s.Statements
	s.Statements = statements
	s.keepChecks(old)
	s.follow(left, replaced)
}

// ConfirmedStatements returns what the person confirmed and did not take back, by number.
func (s *Session) ConfirmedStatements() []Statement {
	confirmed := []Statement{}
	for _, id := range sortedIDs(s.Statements) {
		if st := s.Statements[id]; st.Confirmed && !st.Gone {
			confirmed = append(confirmed, st)
		}
	}
	return confirmed
}

// States reports whether the brief has an entry with that text. An empty kind means any.
func (b Brief) States(kind, text string) bool {
	return slices.ContainsFunc(b.statements(), func(entry Statement) bool {
		return (kind == "" || entry.Kind == kind) && SameText(entry.Text, text)
	})
}

// statements returns the entries of the brief without numbers. Blank ones are left out, and so
// is the second of two equal ones.
func (b Brief) statements() []Statement {
	list := []Statement{}
	add := func(kind string, confirmed bool, texts ...string) {
		for _, text := range texts {
			known := func(entry Statement) bool { return entry.Kind == kind && SameText(entry.Text, text) }
			if strings.TrimSpace(text) != "" && !slices.ContainsFunc(list, known) {
				list = append(list, Statement{Kind: kind, Text: text, Confirmed: confirmed})
			}
		}
	}
	add(KindProblem, false, b.Problem)
	add(KindUsers, false, b.Users)
	add(KindOutcome, true, b.Outcome)
	add(KindInScope, true, b.InScope...)
	add(KindOutOfScope, true, b.OutOfScope...)
	add(KindConstraint, true, b.Constraints...)
	for _, d := range b.Decisions {
		add(KindDecision, true, d.What)
	}
	add(KindAssumption, false, b.Assumptions...)
	add(KindRisk, false, b.Risks...)
	for _, t := range b.Terms {
		add(KindTerm, false, t.Name+": "+t.Meaning)
	}
	return list
}

// SameText reports whether two statements have equal texts. Only spaces do not count.
func SameText(a, b string) bool { return slices.Equal(strings.Fields(a), strings.Fields(b)) }

// sortedIDs returns the ids by number: S2 comes before S10.
func sortedIDs(statements map[string]Statement) []string {
	return slices.SortedFunc(maps.Keys(statements), func(a, b string) int { return number(a) - number(b) })
}

// number returns the number in an id, or 0 if the text is no id.
func number(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, idPrefix))
	if err != nil {
		return 0
	}
	return n
}
