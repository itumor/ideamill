package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/speech"
)

const testWAV = "RIFF\x04\x00\x00\x00WAVEdata"

func speechServer(whisper string) *Server {
	return newServer(Config{Listen: testListen, LLM: "fake", Whisper: whisper}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
}

// standIn answers like whisper.cpp.
func standIn(t *testing.T, status int, answer string) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

// away is an address at which nothing answers.
func away() string {
	ts := httptest.NewServer(http.NotFoundHandler())
	ts.Close()
	return ts.URL
}

func upload(t *testing.T, field, content string) *http.Request {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	part, err := form.CreateFormFile(field, "a.wav")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(part, content)
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	r := newRequest("POST", "/api/transcribe", &b)
	r.Header.Set("Content-Type", form.FormDataContentType())
	return r
}

func TestTranscribe(t *testing.T) {
	hello := standIn(t, 200, `{"text":" Hello there.\n"}`)
	fill := func(size int) string { return testWAV + strings.Repeat("a", size-len(testWAV)) }
	for _, tt := range []struct {
		name, whisper, field, recording string
		status                          int
		text                            string
	}{
		{"text", hello, "file", testWAV, 200, "Hello there."},
		{"silence", standIn(t, 200, `{"text":" [BLANK_AUDIO]\n"}`), "file", testWAV, 200, ""},
		{"no_wav", hello, "file", "This is no recording.", 400, ""},
		{"refused_wav", standIn(t, 400, "Invalid request"), "file", testWAV, 400, ""},
		{"empty_file", hello, "file", "", 400, ""},
		{"other_field", hello, "sound", testWAV, 400, ""},
		{"server_away", away(), "file", testWAV, 503, ""},
		{"no_server_set", "", "file", testWAV, 503, ""},
		{"server_fails", standIn(t, 500, "no"), "file", testWAV, 502, ""},
		{"at_the_limit", hello, "file", fill(maxRecording), 200, "Hello there."},
		{"too_large", hello, "file", fill(maxRecording + 1), 413, ""},
		{"far_too_large", hello, "file", fill(maxRecording + maxEnvelope), 413, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := do(speechServer(tt.whisper), upload(t, tt.field, tt.recording))
			if tt.status != http.StatusOK {
				wantError(t, w, tt.status)
				return
			}
			var got map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
				t.Fatalf("status %d, body %s, error %v", w.Code, w.Body, err)
			}
			if text, ok := got["text"]; len(got) != 1 || !ok || text != tt.text {
				t.Errorf("answer %v, want the text %q", got, tt.text)
			}
		})
	}
	t.Run("too_large_without_a_length", func(t *testing.T) {
		r := upload(t, "other", fill(maxRecording+maxEnvelope))
		r.ContentLength = -1
		wantError(t, do(speechServer(hello), r), http.StatusRequestEntityTooLarge)
	})
	t.Run("no_form", func(t *testing.T) {
		wantError(t, do(speechServer(hello), newRequest("POST", "/api/transcribe", strings.NewReader(testWAV))), http.StatusBadRequest)
	})
}

func TestTranscribeAwayNamesCommand(t *testing.T) {
	for _, address := range []string{away(), ""} {
		w := do(speechServer(address), upload(t, "file", testWAV))
		wantError(t, w, http.StatusServiceUnavailable)
		if !strings.Contains(w.Body.String(), "whisper-server -m ggml-base.bin -l auto --port 8178") {
			t.Errorf("the command is missing: %s", w.Body)
		}
		if !strings.Contains(w.Body.String(), address) {
			t.Errorf("the address %s is missing: %s", address, w.Body)
		}
	}
}

// Not parallel: it changes the log and the folder for temporary files.
func TestTranscribeKeepsRecordingInMemory(t *testing.T) {
	const secret = "my-secret-idea"
	temp, work := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Chdir(work)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	noFiles := func(when string) {
		for _, dir := range []string{temp, work} {
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) > 0 {
				t.Errorf("%s: files %v, error %v", when, entries, err)
			}
		}
	}
	for _, status := range []int{200, 400, 500} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Contains(b, []byte(secret)) {
				t.Errorf("the recording did not arrive: %v", err)
			}
			noFiles("during the call")
			w.WriteHeader(status)
			io.WriteString(w, `{"text":"`+secret+`"}`)
		}))
		w := do(speechServer(ts.URL), upload(t, "file", testWAV+strings.Repeat(secret, maxRecording/2/len(secret))))
		ts.Close()
		if status == 200 && w.Code != 200 {
			t.Errorf("status %d: %s", w.Code, w.Body)
		}
	}
	do(speechServer(away()), upload(t, "file", testWAV+secret))
	do(speechServer(away()), upload(t, "file", secret))
	noFiles("after the calls")
	if strings.Contains(logged.String(), secret) {
		t.Error("the log contains the recording or its text")
	}
}

// deadlines records the deadlines that a handler sets.
type deadlines struct {
	*httptest.ResponseRecorder
	read, write time.Time
}

func (d *deadlines) SetReadDeadline(t time.Time) error  { d.read = t; return nil }
func (d *deadlines) SetWriteDeadline(t time.Time) error { d.write = t; return nil }

func TestTranscribeExtendsDeadlines(t *testing.T) {
	w := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now()
	speechServer(standIn(t, 200, `{"text":"a"}`)).handler().ServeHTTP(w, upload(t, "file", testWAV))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	for name, end := range map[string]time.Time{"read": w.read, "write": w.write} {
		if end.Sub(start) <= speech.Timeout {
			t.Errorf("the %s deadline ends after %v, before the speech server must answer", name, end.Sub(start))
		}
	}
}

func TestHealthSpeech(t *testing.T) {
	for _, tt := range []struct {
		name, whisper string
		want          bool
	}{
		{"answers", standIn(t, 200, ""), true},
		{"away", away(), false},
		{"not set", "", false},
	} {
		var got health
		w := do(speechServer(tt.whisper), newRequest("GET", "/api/health", nil))
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if !got.OK || got.Speech != tt.want {
			t.Errorf("%s: %+v, want speech %v", tt.name, got, tt.want)
		}
	}
}

func TestRunRefusesRemoteWhisper(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	var out bytes.Buffer
	err := Run(t.Context(), Config{Listen: "127.0.0.1:0", Data: data, Whisper: "http://192.0.2.1:8178"}, &out)
	if err == nil || !strings.Contains(err.Error(), "--whisper-remote") {
		t.Errorf("error %v, want one that names --whisper-remote", err)
	}
	if out.Len() > 0 {
		t.Errorf("the server started: %s", &out)
	}
	if _, err := newSpeech(Config{Whisper: "http://192.0.2.1:8178", WhisperRemote: true}); err != nil {
		t.Errorf("with --whisper-remote: %v", err)
	}
}
