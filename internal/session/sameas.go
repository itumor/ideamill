package session

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

// QuestionID returns the same for texts that differ only in case, spaces and signs around words.
func QuestionID(text string) string {
	sum := sha256.Sum256([]byte(questionWords(text)))
	return hex.EncodeToString(sum[:8])
}

// SameQuestionsAs returns the texts of the group that has the question, the one that stands for it first, or nil if the
// question is in no group.
func (s *Session) SameQuestionsAs(text string) []string {
	if len(s.SameQuestions) == 0 {
		return nil
	}
	words := questionWords(text)
	for _, texts := range s.SameQuestions {
		if slices.ContainsFunc(texts, func(one string) bool { return questionWords(one) == words }) {
			return texts
		}
	}
	return nil
}

// JoinQuestions replaces what is known about the asked questions: each leaves the group that it was in, and those of one
// entry of groups are one group now. The first of an entry stands for it.
func (s *Session) JoinQuestions(asked []string, groups [][]string) {
	again := map[string]bool{}
	for _, text := range asked {
		again[QuestionID(text)] = true
	}
	s.keepInGroups(func(id string) bool { return !again[id] })
	for _, texts := range groups {
		s.SameQuestions[QuestionID(texts[0])] = slices.Clone(texts)
	}
}

// keepSameQuestions drops the questions that are not open any more. Each question of a group got a recommendation together
// with the group, and keepRecommendations drops that one as soon as the question is open nowhere.
func (s *Session) keepSameQuestions() {
	s.keepInGroups(func(id string) bool { _, open := s.Recommendations[id]; return open })
}

// keepInGroups drops the other questions from their groups. One question alone is no group.
func (s *Session) keepInGroups(keep func(id string) bool) {
	left := map[string][]string{}
	for _, texts := range s.SameQuestions {
		texts = slices.DeleteFunc(slices.Clone(texts), func(text string) bool { return !keep(QuestionID(text)) })
		if len(texts) > 1 {
			left[QuestionID(texts[0])] = texts
		}
	}
	s.SameQuestions = left
}
