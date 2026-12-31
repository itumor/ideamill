package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	canaryKey  = "sk-ant-canary+key/123"
	goodAnswer = `{"stop_reason":"tool_use","content":[{"type":"text","text":"Here"},{"type":"tool_use","id":"t","name":"answer","input":{"say":"good"}}]}`
)

// newAnthropic returns a provider for a stand-in server, and the waits it asked
// for. It does not really wait.
func newAnthropic(t *testing.T, h http.HandlerFunc) (*Anthropic, *[]time.Duration) {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	a, err := NewAnthropic(canaryKey, "some-model")
	if err != nil {
		t.Fatal(err)
	}
	a.url = server.URL + "/v1/messages"
	waits := &[]time.Duration{}
	a.sleep = func(ctx context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return ctx.Err()
	}
	return a, waits
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func wantError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q lacks %q", err, part)
		}
	}
	if strings.Contains(err.Error(), canaryKey) {
		t.Errorf("the error shows the key: %v", err)
	}
}

func TestNewAnthropic(t *testing.T) {
	for _, tc := range []struct {
		name, key, model string
		want             []string
	}{
		{"no key", " ", "m", []string{AnthropicKeyVariable}},
		{"no model", canaryKey, "", []string{"--model"}},
		{"nothing", "", "", []string{AnthropicKeyVariable, "--model"}},
		{"broken key", canaryKey + "\nx", "m", []string{AnthropicKeyVariable}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewAnthropic(tc.key, tc.model)
			wantError(t, err, tc.want...)
		})
	}
	a, err := NewAnthropic(canaryKey, "m")
	if err != nil {
		t.Fatal(err)
	}
	if a.url != "https://api.anthropic.com/v1/messages" || a.timeLimit() != 5*time.Minute {
		t.Errorf("address %s, limit %s", a.url, a.timeLimit())
	}
}

func TestAnthropicGoodAnswer(t *testing.T) {
	var got map[string]any
	var header http.Header
	var call string
	a, waits := newAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		header, call = r.Header, r.Method+" "+r.URL.String()
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		io.WriteString(w, goodAnswer)
	})
	raw, err := a.Complete(t.Context(), testRequest)
	if err != nil || string(raw) != `{"say":"good"}` {
		t.Fatalf("got %s, error %v", raw, err)
	}
	if call != "POST /v1/messages" || header.Get("x-api-key") != canaryKey || header.Get("anthropic-version") != "2023-06-01" {
		t.Errorf("wrong call %s", call)
	}
	sent, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"max_tokens":16000,"messages":[{"content":"a secret idea about lunch menus","role":"user"}],"model":"some-model",` +
		`"system":"the rules","tool_choice":{"name":"answer","type":"tool"},` +
		`"tools":[{"description":"Gives the complete answer in the required form.","input_schema":{"type":"object"},"name":"answer"}]}`
	if string(sent) != want {
		t.Errorf("sent\n%s, want\n%s", sent, want)
	}
	if len(*waits) != 0 {
		t.Errorf("waited %v", *waits)
	}
}

func TestAnthropicCutOffByMaxTokens(t *testing.T) {
	a, _ := newAnthropic(t, reply(200, strings.Replace(goodAnswer, `"stop_reason":"tool_use"`, `"stop_reason":"max_tokens"`, 1)))
	raw, err := a.Complete(t.Context(), testRequest)
	wantError(t, err, "cut off", "max_tokens")
	if raw != nil {
		t.Errorf("got %s beside the error", raw)
	}
}

func TestAnthropicWrongKey(t *testing.T) {
	var calls atomic.Int32
	a, _ := newAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		reply(401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)(w, r)
	})
	_, err := a.Complete(t.Context(), testRequest)
	wantError(t, err, "does not accept the key", AnthropicKeyVariable, "401")
	if calls.Load() != 1 {
		t.Errorf("%d requests, want 1", calls.Load())
	}
}

func TestAnthropicLimit(t *testing.T) {
	limit := reply(429, `{"type":"error","error":{"type":"rate_limit_error","message":"too many tokens per minute"}}`)
	t.Run("ends", func(t *testing.T) {
		var calls atomic.Int32
		a, waits := newAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "7")
				limit(w, r)
				return
			}
			// The second request must be complete too.
			if body, err := io.ReadAll(r.Body); err != nil || !json.Valid(body) {
				t.Errorf("body %q, error %v", body, err)
			}
			io.WriteString(w, goodAnswer)
		})
		raw, err := a.Complete(t.Context(), testRequest)
		if err != nil || string(raw) != `{"say":"good"}` {
			t.Fatalf("got %s, error %v", raw, err)
		}
		if !slices.Equal(*waits, []time.Duration{7 * time.Second}) {
			t.Errorf("waited %v, want 7s", *waits)
		}
	})
	t.Run("lasts", func(t *testing.T) {
		a, _ := newAnthropic(t, limit)
		_, err := a.Complete(t.Context(), testRequest)
		wantError(t, err, "limit of the key is reached", "too many tokens per minute", "4 tries")
	})
	for _, tc := range []struct {
		name, after string
		timeout     time.Duration
	}{
		{"asks for too long", "3600", 0},
		{"wait does not fit the time limit", "30", 20 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, waits := newAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", tc.after)
				limit(w, r)
			})
			a.Timeout = tc.timeout
			_, err := a.Complete(t.Context(), testRequest)
			wantError(t, err, "limit of the key is reached", "too long")
			if len(*waits) != 0 {
				t.Errorf("waited %v", *waits)
			}
		})
	}
	t.Run("stopped while waiting", func(t *testing.T) {
		a, _ := newAnthropic(t, limit)
		ctx, cancel := context.WithCancel(t.Context())
		a.sleep = func(ctx context.Context, d time.Duration) error {
			cancel()
			return sleep(ctx, d)
		}
		_, err := a.Complete(ctx, testRequest)
		wantError(t, err, "stopped")
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error %v, want context.Canceled", err)
		}
	})
}

func TestAnthropicRetries429And529AtMostThreeTimes(t *testing.T) {
	for _, tc := range []struct {
		status, calls int
	}{
		{429, 4}, {529, 4}, {400, 1}, {500, 1}, {503, 1},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			a, waits := newAnthropic(t, func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
			})
			_, err := a.Complete(t.Context(), testRequest)
			wantError(t, err, fmt.Sprint(tc.status))
			if int(calls.Load()) != tc.calls {
				t.Errorf("%d requests, want %d", calls.Load(), tc.calls)
			}
			want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}[:tc.calls-1]
			if !slices.Equal(*waits, want) {
				t.Errorf("waited %v, want %v", *waits, want)
			}
		})
	}
}

func TestAnthropicServerHangs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start string // what comes before the server hangs
	}{
		{"before the answer", ""},
		{"in the answer", `{"stop_reason":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := make(chan struct{})
			a, _ := newAnthropic(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.start != "" {
					io.WriteString(w, tc.start)
					w.(http.Flusher).Flush()
				}
				<-release
			})
			t.Cleanup(func() { close(release) }) // runs before the server closes
			a.Timeout = 100 * time.Millisecond
			_, err := a.Complete(t.Context(), testRequest)
			wantError(t, err, "no answer within 100ms")
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error %v, want context.DeadlineExceeded", err)
			}
		})
	}
}

func TestAnthropicUnusableAnswer(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"not JSON", `<html>`, "not the expected JSON"},
		{"no tool", `{"stop_reason":"end_turn","content":[{"type":"text","text":"hello"}]}`, "required form"},
		{"other tool", `{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"other","input":{}}]}`, "required form"},
		{"null input", `{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"answer","input":null}]}`, "required form"},
		{"refusal", `{"stop_reason":"refusal","content":[]}`, "refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newAnthropic(t, reply(200, tc.body))
			_, err := a.Complete(t.Context(), testRequest)
			wantError(t, err, tc.want)
		})
	}
	t.Run("no schema", func(t *testing.T) {
		a, _ := newAnthropic(t, reply(200, goodAnswer))
		_, err := a.Complete(t.Context(), Request{Prompt: "question"})
		wantError(t, err, "no schema")
	})
}

func TestAnthropicErrorHidesPrompt(t *testing.T) {
	a, _ := newAnthropic(t, reply(400, `{"error":{"message":"cannot handle a secret idea about lunch menus"}}`))
	_, err := a.Complete(t.Context(), testRequest)
	wantError(t, err, "400")
	if strings.Contains(err.Error(), "secret idea") {
		t.Errorf("the error shows the prompt: %v", err)
	}
}

func TestAnthropicKeyInNoErrorAndNoLog(t *testing.T) {
	// Everything that the package could print goes into one file.
	path := filepath.Join(t.TempDir(), "printed")
	printed, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer printed.Close()
	stdout, stderr, logTo := os.Stdout, os.Stderr, log.Writer()
	restore := func() {
		os.Stdout, os.Stderr = stdout, stderr
		log.SetOutput(logTo)
	}
	defer restore()
	os.Stdout, os.Stderr = printed, printed
	log.SetOutput(printed)

	// other must never see a request: a redirect would take the key there.
	var redirected atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Store(true) }))
	defer other.Close()

	echo := `{"error":{"type":"` + canaryKey + `","message":"bad key ` + canaryKey + `"}}`
	handlers := map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/"+canaryKey, http.StatusTemporaryRedirect)
		},
		"good status": reply(200, canaryKey),
		"stop reason": reply(200, `{"stop_reason":"`+canaryKey+`"}`),
		"broken HTTP": func(w http.ResponseWriter, r *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			io.WriteString(conn, r.Header.Get("X-Api-Key")+"\r\n\r\n")
		},
		"Retry-After": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", canaryKey)
			w.WriteHeader(429)
		},
	}
	for _, status := range []int{400, 401, 403, 404, 429, 500, 529} {
		handlers[fmt.Sprint(status)] = reply(status, echo)
	}
	for name, h := range handlers {
		t.Run(name, func(t *testing.T) {
			a, _ := newAnthropic(t, h)
			_, err := a.Complete(t.Context(), testRequest)
			wantError(t, err)
			for e := err; e != nil; e = errors.Unwrap(e) {
				if text := fmt.Sprintf("%v %+v %#v", e, e, e); strings.Contains(text, canaryKey) {
					t.Errorf("the key is inside the error: %s", text)
				}
			}
			if text := fmt.Sprintf("%v %+v %#v", a, *a, a); strings.Contains(text, canaryKey) {
				t.Errorf("printing the provider shows the key: %s", text)
			}
		})
	}
	if redirected.Load() {
		t.Error("the redirect was followed")
	}

	restore()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(content, []byte(canaryKey)) {
		t.Errorf("the key was printed: %s", content)
	}
}

func TestRetryWait(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		after string
		retry int
		want  time.Duration
	}{
		{"", 0, 2 * time.Second},
		{"", 2, 8 * time.Second},
		{"soon", 1, 4 * time.Second},
		{"-5", 0, 2 * time.Second},
		{"0", 0, time.Second},
		{"12", 2, 12 * time.Second},
		{"9223372036854775807", 0, (1 << 32) * time.Second},
		{now.Add(9 * time.Second).Format(http.TimeFormat), 0, 9 * time.Second},
		{now.Add(-time.Hour).Format(http.TimeFormat), 0, time.Second},
	} {
		if got := retryWait(tc.after, tc.retry, now); got != tc.want {
			t.Errorf("%q, retry %d: got %s, want %s", tc.after, tc.retry, got, tc.want)
		}
	}
}
