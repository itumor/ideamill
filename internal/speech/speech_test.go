package speech

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const wav = "RIFF\x04\x00\x00\x00WAVEdata"

func client(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	c, err := New(ts.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewRefusesRemoteAddress(t *testing.T) {
	for _, address := range []string{
		"http://127.0.0.1:8178", "http://127.9.9.9", "http://[::1]:8178", "http://localhost:8178", "https://LOCALHOST",
	} {
		if _, err := New(address, false); err != nil {
			t.Errorf("%s: %v", address, err)
		}
	}
	for _, address := range []string{
		"http://192.0.2.1:8178", "http://whisper.example", "http://localhost.evil.example",
		"http://127.0.0.1.evil.example", "http://[2001:db8::1]:8178",
	} {
		if _, err := New(address, false); !errors.Is(err, ErrRemote) {
			t.Errorf("%s: error %v, want ErrRemote", address, err)
		}
		if _, err := New(address, true); err != nil {
			t.Errorf("%s with remote: %v", address, err)
		}
	}
	for _, address := range []string{
		"", "127.0.0.1:8178", "localhost:8178", "ftp://localhost", "http://", "http://:8178",
		"http://me:secret@localhost", "http://localhost?a=b", "http://me:secret@local host",
	} {
		_, err := New(address, true)
		if err == nil {
			t.Errorf("%q was accepted", address)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: the error shows the password: %v", address, err)
		}
	}
}

func TestTranscribeRequest(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/inference" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if f, l := r.FormValue("response_format"), r.FormValue("language"); f != "json" || l != "auto" {
			t.Errorf("response_format %q, language %q", f, l)
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		if b, err := io.ReadAll(f); err != nil || string(b) != wav {
			t.Errorf("recording %q, error %v", b, err)
		}
		io.WriteString(w, `{"text":" I want a page.\n"}`)
	})
	got, err := c.Transcribe(t.Context(), []byte(wav))
	if err != nil || got != "I want a page." {
		t.Errorf("text %q, error %v", got, err)
	}
}

func TestClean(t *testing.T) {
	for text, want := range map[string]string{
		" Hello.\n":         "Hello.",
		" \n":               "",
		" [BLANK_AUDIO]\n":  "",
		"(silence)":         "",
		"[a] and [b]":       "[a] and [b]",
		"(a) or (b)":        "(a) or (b)",
		"Hello [laughter]":  "Hello [laughter]",
		"[music] Good day.": "[music] Good day.",
	} {
		if got := clean(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestTranscribeBadAnswer(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   error // nil: any error
	}{
		{"refused file", 400, "Invalid request", ErrNotWAV},
		{"failure", 500, "secret", nil},
		{"no JSON", 200, "secret", nil},
		{"no text", 200, `{"error":"secret"}`, nil},
		{"too long", 200, `{"text":"` + strings.Repeat("secret", maxAnswer/6) + `"}`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := client(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			})
			_, err := c.Transcribe(t.Context(), []byte(wav))
			if err == nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("error %v, want %v", err, tt.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Errorf("the error repeats the answer: %v", err)
			}
		})
	}
}

func TestNoRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the redirect was followed")
	}))
	defer other.Close()
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	if _, err := c.Transcribe(t.Context(), []byte(wav)); err == nil {
		t.Error("no error")
	}
}

func TestNoProxy(t *testing.T) {
	c := client(t, func(http.ResponseWriter, *http.Request) {})
	if c.http.Transport.(*http.Transport).Proxy != nil {
		t.Error("the client uses a proxy")
	}
}

func TestTranscribeEnds(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	c.timeout = 50 * time.Millisecond
	if _, err := c.Transcribe(t.Context(), []byte(wav)); !errors.Is(err, ErrTimeout) {
		t.Errorf("error %v, want ErrTimeout", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Transcribe(ctx, []byte(wav)); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want Canceled", err)
	}
}

func TestAway(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	c, err := New(ts.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Answers(t.Context()) {
		t.Error("the server answers, but Answers is false")
	}
	ts.Close()
	if c.Answers(t.Context()) {
		t.Error("the server is away, but Answers is true")
	}
	if _, err := c.Transcribe(t.Context(), []byte(wav)); !errors.Is(err, ErrAway) {
		t.Errorf("error %v, want ErrAway", err)
	}
}
