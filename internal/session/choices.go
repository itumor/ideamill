package session

import (
	"slices"
	"strings"
)

// SmallChoice reports whether the statement is an assumption of the brief that only says what Ideamill chose for a small
// question. Nobody has to confirm it. That holds while it has the words of the answer, while the answer in Settled is still
// the one of Ideamill, and while Checks has no entry for it, because an entry means that it is about the code that exists.
func (s *Session) SmallChoice(st Statement) bool {
	if st.Kind != KindAssumption || st.Gone {
		return false
	}
	if _, aboutCode := s.Checks[st.ID]; aboutCode {
		return false
	}
	for id, text := range s.SmallChoices {
		if settled := s.Settled[id]; settled.By == ByIdeamill && SameText(st.Text, text) && startsWith(text, settled.Answer) {
			return true
		}
	}
	return false
}

// startsWith compares as SameText does. An empty start counts for nothing.
func startsWith(text, start string) bool {
	start = strings.Join(strings.Fields(start), " ")
	return start != "" && strings.HasPrefix(strings.Join(strings.Fields(text), " "), start)
}

// minNamed is how many words an answer needs so that a message which has them names it. "12" stands in many.
const minNamed = 3

// DropCorrectedChoices forgets each small choice that the person corrected in a round of the interview. Its answer in
// Settled goes too if it is the one of Ideamill: what the person said counts in its place. before is the brief before the
// round, message is what the person said, and replaced is that of the round.
//
// That the text left the brief proves nothing, because the model can reword it, leave it out or make a decision of it. The
// tickets still have the answer then, so it stays in Settled, where the person can correct it.
func (s *Session) DropCorrectedChoices(before Brief, message string, replaced []Replacement) {
	for id, text := range s.SmallChoices {
		if !before.States("", text) || s.Brief.saysStill(text) {
			continue
		}
		answer := s.Settled[id].Answer
		if !takenBack(text, answer, message, replaced) && !(names(message, answer) && s.Brief.confirmsMore(before)) {
			continue
		}
		delete(s.SmallChoices, id)
		if s.Settled[id].By == ByIdeamill {
			delete(s.Settled, id)
		}
	}
}

// saysStill reports whether an entry of the brief has the text, or the same words without the reason.
func (b Brief) saysStill(text string) bool {
	return slices.ContainsFunc(b.statements(), func(entry Statement) bool {
		return SameText(entry.Text, text) || onlyRewords(entry.Text, text)
	})
}

// confirmsMore reports whether the brief has words of the person that before did not have.
func (b Brief) confirmsMore(before Brief) bool {
	return slices.ContainsFunc(b.statements(), func(entry Statement) bool {
		return entry.Confirmed && !before.States(entry.Kind, entry.Text)
	})
}

// takenBack reports whether an entry of replaced names the choice, with words of the message that ask for it.
func takenBack(text, answer, message string, replaced []Replacement) bool {
	return slices.ContainsFunc(replaced, func(r Replacement) bool {
		return (SameText(r.Old, text) || questionWords(r.Old) == questionWords(answer)) && hasWords(message, r.Quote)
	})
}

// names reports whether the message has the whole answer, as what "Correct" on the page writes.
func names(message, answer string) bool {
	return len(strings.Fields(questionWords(answer))) >= minNamed && hasWords(message, answer)
}

// hasWords reports whether the words of part stand in text, one after the other.
func hasWords(text, part string) bool {
	part = questionWords(part)
	return part != "" && strings.Contains(" "+questionWords(text)+" ", " "+part+" ")
}
