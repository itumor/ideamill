package server

import (
	"net/http"

	"github.com/itumor/ideamill/internal/llm"
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/health", s.health)
	})
}

type health struct {
	OK     bool   `json:"ok"`
	Speech bool   `json:"speech"` // whether the whisper server answers now
	LLM    string `json:"llm"`
	GitHub bool   `json:"github"` // whether a token is set or a stand-in is used; GitHub is not asked
	// Who gets the words for the model; missing when they stay on this machine.
	LLMSendsTo string `json:"llm_sends_to,omitempty"`
	Demo       bool   `json:"demo,omitempty"`
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	_, err := s.openPublisher() // sends nothing; the error only means that there is no usable token
	writeJSON(w, http.StatusOK, health{
		OK:         true,
		Speech:     s.speech != nil && s.speech.Answers(r.Context()),
		LLM:        s.cfg.LLM,
		GitHub:     err == nil,
		LLMSendsTo: llm.SendsTo(s.cfg.LLM, s.cfg.LLMURL, s.cfg.Model),
		Demo:       s.cfg.Demo,
	})
}
