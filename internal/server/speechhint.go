package server

import (
	"fmt"
	"net/http"

	"github.com/itumor/ideamill/internal/speech"
)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/speech", s.speechHint)
	})
}

// speechHint says how to start the speech server. It is no part of health, which
// only says whether one answers.
type speechHint struct {
	Command string `json:"command"` // empty if starting a server does not help
	Model   string `json:"model"`   // where to get the file of the model that Command names
	Hint    string `json:"hint"`
}

const demoSpeech = "The demo has no speech. To speak, start Ideamill with ideamill serve."

func (s *Server) speechHint(w http.ResponseWriter, _ *http.Request) {
	hint := speechHint{Command: speech.StartCommand, Model: speech.ModelURL}
	switch {
	case s.cfg.Demo:
		hint = speechHint{Hint: demoSpeech}
	case s.speech == nil:
		hint.Hint = "Speech is turned off. Start a speech server with the command below, in the folder with the file of the model, " +
			"and start Ideamill again with --whisper http://127.0.0.1:8178."
	default:
		hint.Command = speech.CommandFor(s.speech.Address())
		hint.Hint = fmt.Sprintf("Ideamill expects it at %s. Start it there with the command below, in the folder with the file of the model. "+
			"Then press the microphone button again.", s.speech.Address())
	}
	writeJSON(w, http.StatusOK, hint)
}

// noSpeech is the error for a recording when no speech server is set.
func (s *Server) noSpeech() string {
	if s.cfg.Demo {
		return demoSpeech
	}
	return "Set --whisper to the address of a speech server and start it: " + speech.StartCommand
}

// speechAway is the error for a recording when no server answers at address.
func speechAway(address string) string {
	command := speech.CommandFor(address)
	text := fmt.Sprintf("Start the speech server that Ideamill expects at %s and try again: %s", address, command)
	if command != speech.StartCommand {
		text += " (for the default address http://127.0.0.1:8178 it is: " + speech.StartCommand + ")"
	}
	return text
}
