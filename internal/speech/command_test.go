package speech

import (
	"os"
	"strings"
	"testing"
)

func TestCommandFor(t *testing.T) {
	const start = "whisper-server -m ggml-base.bin -l auto"
	for address, want := range map[string]string{
		"":                          StartCommand,
		"http://127.0.0.1:8178":     StartCommand,
		"http://localhost:8178/":    StartCommand,
		"http://LOCALHOST:9000":     start + " --port 9000",
		"http://127.0.0.1:9000":     start + " --port 9000",
		"http://127.0.0.1":          start + " --port 80",
		"https://127.0.0.1":         start + " --port 443",
		"http://[::1]:8178":         start + " --host ::1 --port 8178",
		"http://127.0.0.2:8178":     start + " --host 127.0.0.2 --port 8178",
		"http://whisper.example:81": start + " --host whisper.example --port 81",
		// What a shell would read as more than a host never gets into the command.
		"http://a;b:9000":  StartCommand,
		"http://$(a):9000": StartCommand,
		"http://-m:9000":   StartCommand,
		"rubbish":          StartCommand,
	} {
		if got := CommandFor(address); got != want {
			t.Errorf("%q: %q, want %q", address, got, want)
		}
	}
}

func TestModelAddressIsInGuide(t *testing.T) {
	guide, err := os.ReadFile("../../docs/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(guide), " "+ModelURL+"\n") {
		t.Errorf("docs/guide.md does not name %s", ModelURL)
	}
}
