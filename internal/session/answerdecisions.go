package session

import (
	"maps"
	"slices"
	"strings"
)

// AnswerDecision is the decision of the brief that an answer of the person became.
type AnswerDecision struct {
	Statement string `json:"statement"` // number of the decision: S7
	Used      string `json:"used"`      // the text of the decision with which the requirements were written last; empty before that
}

// minAnswerWords is how many words an answer needs to say enough without its question.
const minAnswerWords = 4

// DecideAnswer makes a decision of the brief of the answer that a person gave to the question with that ID, and numbers it.
// A question that was answered before keeps the number of its decision, which gets the new text. same has the IDs of other
// questions that this answer closes too, so their older answers do not stay beside it. An answer of Ideamill changes nothing.
func (s *Session) DecideAnswer(id string, same ...string) {
	settled := s.Settled[id]
	if settled.By != ByPerson || strings.TrimSpace(settled.Answer) == "" {
		return
	}
	if s.AnswerDecisions == nil {
		s.AnswerDecisions = map[string]AnswerDecision{}
	}
	if s.Quotes == nil {
		s.Quotes = map[string]Quote{}
	}

	before := []Statement{} // the decisions that this answer replaces; the first one keeps its number
	used := ""
	for _, one := range append([]string{id}, same...) {
		entry, ok := s.AnswerDecisions[one]
		st := s.Statements[entry.Statement]
		if !ok || st.Gone || st.Kind != KindDecision || slices.Contains(before, st) {
			continue // a decision that was taken back does not get its number again
		}
		if len(before) == 0 {
			used = entry.Used
		}
		before = append(before, st)
	}

	decisions, at := []Decision{}, -1
	for _, d := range s.Brief.Decisions {
		if slices.ContainsFunc(before, func(st Statement) bool { return SameText(st.Text, d.What) }) {
			if at < 0 {
				at = len(decisions)
			}
			delete(s.Quotes, d.What)
			continue
		}
		decisions = append(decisions, d)
	}
	if at < 0 {
		at = len(decisions)
	}
	known := func(text string) bool {
		return slices.ContainsFunc(decisions, func(d Decision) bool { return SameText(d.What, text) })
	}
	text := settled.Answer
	if saysTooLittle(text) || known(text) {
		text = withQuestion(settled)
	}
	if !known(text) { // otherwise the same question has the same answer already
		decisions = slices.Insert(decisions, at, Decision{What: text, Why: settled.Reason})
		s.Quotes[text] = Quote{Said: settled.Answer}
	}
	s.Brief.Decisions = decisions

	replaced := []Replacement{}
	if len(before) > 0 {
		replaced = append(replaced, Replacement{Old: before[0].Text, New: text, Quote: settled.Answer})
	}
	s.NumberStatements(NoMessage, replaced)
	for _, st := range s.LiveStatements() {
		if st.Kind != KindDecision || !SameText(st.Text, text) {
			continue
		}
		entry := AnswerDecision{Statement: st.ID, Used: used}
		s.AnswerDecisions[id] = entry
		for _, one := range same {
			if _, ok := s.Settled[one]; ok {
				s.AnswerDecisions[one] = entry
			}
		}
		return
	}
}

// decideOldAnswers makes the decisions of the answers that a file of an older version has, in the order of the IDs, so that
// each reading gives the same numbers. An answer with an entry has had its decision, also if the person took that back.
func (s *Session) decideOldAnswers() {
	for _, id := range slices.Sorted(maps.Keys(s.Settled)) {
		if _, ok := s.AnswerDecisions[id]; !ok {
			s.DecideAnswer(id)
		}
	}
}

// NewAnswers returns the decisions from answers of the person with a text that the requirements were not written with yet,
// by number.
func (s *Session) NewAnswers() []Statement {
	return slices.DeleteFunc(s.LiveStatements(), func(st Statement) bool {
		return st.Kind != KindDecision || !slices.ContainsFunc(slices.Collect(maps.Values(s.AnswerDecisions)), func(entry AnswerDecision) bool {
			return entry.Statement == st.ID && !SameText(entry.Used, st.Text)
		})
	})
}

// UseAnswers notes that the requirements were written with these texts, which NewAnswers returned before.
func (s *Session) UseAnswers(answers []Statement) {
	for id, entry := range s.AnswerDecisions {
		for _, st := range answers {
			if entry.Statement == st.ID {
				entry.Used = st.Text
				s.AnswerDecisions[id] = entry
			}
		}
	}
}

// saysTooLittle reports whether nobody can tell what was decided without the question, such as for "Yes." or "By name."
func saysTooLittle(answer string) bool {
	words := strings.Fields(questionWords(answer))
	return len(words) < minAnswerWords || slices.Contains([]string{"yes", "no", "ja", "nein"}, words[0])
}

// withQuestion returns the answer word for word behind its question.
func withQuestion(settled Settled) string {
	question := strings.TrimSpace(settled.Question)
	if question == "" {
		return settled.Answer
	}
	if !strings.ContainsAny(question[len(question)-1:], "?.!:") {
		question += ":"
	}
	return question + " " + settled.Answer
}
