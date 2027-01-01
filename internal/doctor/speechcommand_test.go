package doctor

import (
	"strings"
	"testing"
)

func TestSpeechCommandNamesPort(t *testing.T) {
	// Nothing listens on port 1.
	r := checkSpeech(t.Context(), Settings{Whisper: "http://127.0.0.1:1"})
	if r.OK || !strings.Contains(r.Do, "-l auto --port 1.") {
		t.Errorf("result %+v, want a command with the port 1", r)
	}
}
