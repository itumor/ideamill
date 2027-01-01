package session

import (
	"maps"
	"strings"
)

// Who gave an answer, see Settled.By.
const (
	ByPerson   = "person"
	ByIdeamill = "ideamill"
)

// Settled is the answer to a question that the plan or improving had left open.
type Settled struct {
	Question string `json:"question"` // in plain words, as the person sees it
	Answer   string `json:"answer"`
	By       string `json:"by"`     // ByPerson or ByIdeamill
	Reason   string `json:"reason"` // why this answer; empty if a person gave none
}

// Recommendation is the answer that the model recommends for an open question.
type Recommendation struct {
	Text     string `json:"text"`     // the question as it stands in the plan or in the brief
	Question string `json:"question"` // in plain words
	Answer   string `json:"answer"`
	Reason   string `json:"reason"`
	For      string `json:"for"` // small or person
}

// PointNote belongs to an open point of the brief that was a question of improving. The brief has only the text.
type PointNote struct {
	Text        string `json:"text"`        // the point as it stands in the brief, without the mark
	Title       string `json:"title"`       // what it is about
	Recommended string `json:"recommended"` // the answer that came with the question
}

// keepPointNotes drops the entries whose text is no open point of the brief.
func (s *Session) keepPointNotes() {
	if len(s.PointNotes) == 0 {
		return
	}
	open := map[string]bool{}
	for _, point := range s.Brief.OpenPoints() {
		open[QuestionID(point)] = true
	}
	maps.DeleteFunc(s.PointNotes, func(id string, _ PointNote) bool { return !open[id] })
}

// keepRecommendations drops the entries whose question is open nowhere: in no ticket, not in the questions and not in the
// open points of the brief.
func (s *Session) keepRecommendations() {
	if len(s.Recommendations) == 0 {
		return
	}
	open := map[string]bool{}
	if s.Plan != nil {
		for _, t := range s.Plan.Tickets {
			for _, text := range t.Open {
				open[questionWords(text)] = true
			}
		}
	}
	for _, q := range s.Questions {
		open[questionWords(q.Text)] = true
	}
	for _, point := range s.Brief.OpenPoints() {
		open[questionWords(point)] = true
	}
	maps.DeleteFunc(s.Recommendations, func(_ string, r Recommendation) bool { return !open[questionWords(r.Text)] })
}

// questionWords makes questions equal that package settle takes for the same one. It follows quality.Words, which this
// package cannot import.
func questionWords(text string) string {
	words := []string{}
	for _, word := range strings.Fields(strings.ToLower(text)) {
		if word = strings.Trim(word, "\"'`.,;:!?()„“”‘’*"); word != "" {
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		return strings.Join(strings.Fields(text), " ") // only signs
	}
	return strings.Join(words, " ")
}
