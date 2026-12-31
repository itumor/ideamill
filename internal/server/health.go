package server

import "net/http"

func init() {
	register(func(s *Server) {
		s.handle("GET /api/health", s.health)
	})
}

type health struct {
	OK     bool   `json:"ok"`
	Speech bool   `json:"speech"` // whether the whisper server answers now
	LLM    string `json:"llm"`
	GitHub bool   `json:"github"` // false until the part tracker exists
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, health{
		OK:     true,
		Speech: s.speech != nil && s.speech.Answers(r.Context()),
		LLM:    s.cfg.LLM,
	})
}
