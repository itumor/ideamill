package speech

import (
	"io"
	"net/http"
	"testing"
)

func TestTranscribeJoinsLines(t *testing.T) {
	for _, tt := range []struct{ answer, want string }{
		{`{"text":"somebody else\nhas watered them"}`, "somebody else has watered them"},
		{`{"text":" One.\n Two \r\n\n three.\n"}`, "One. Two three."},
		{`{"text":" [BLANK\nAUDIO]\n"}`, ""},
	} {
		c := client(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, tt.answer) })
		got, err := c.Transcribe(t.Context(), []byte(wav))
		if err != nil || got != tt.want {
			t.Errorf("%s: text %q, error %v, want %q", tt.answer, got, err, tt.want)
		}
	}
}
