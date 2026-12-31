package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

const (
	fakeKey   = "fake-key" // not "fake": the message about a wrong --llm has that word
	openAIKey = "OPENAI_API_KEY"
)

// running is a server that Run started.
type running struct {
	url    string
	client *http.Client
	stop   func() // ends the server and waits for it
}

// start runs the server with cfg on a free port until stop or the end of the test.
func start(t *testing.T, cfg Config) running {
	t.Helper()
	cfg.Listen, cfg.Data = "127.0.0.1:0", filepath.Join(t.TempDir(), "data")
	ctx, end := context.WithCancel(context.Background())
	out, in := io.Pipe()
	done := make(chan struct{})
	var failed error // read it after done
	go func() {
		defer close(done)
		failed = Run(ctx, cfg, in)
		in.Close()
	}()
	// Not http.DefaultTransport: a test may have replaced it.
	transport := &http.Transport{}
	stop := func() {
		transport.CloseIdleConnections()
		end()
		<-done
	}
	t.Cleanup(func() {
		stop()
		if failed != nil {
			t.Errorf("Run: %v", failed)
		}
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the server gave no address: %v", err)
	}
	_, address, _ := strings.Cut(strings.TrimSpace(line), ": ")
	return running{address, &http.Client{Transport: transport, Timeout: 30 * time.Second}, stop}
}

// call sends one request over the network and keeps the whole answer.
func (r running) call(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, r.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	w := httptest.NewRecorder()
	for name, values := range res.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(res.StatusCode)
	if _, err := io.Copy(w, res.Body); err != nil {
		t.Fatal(err)
	}
	return w
}

// modelCall is one request that reached the stand-in of a model.
type modelCall struct {
	path   string
	header http.Header
	body   string
}

// modelStandIn is a server that gives every request this answer. The calls
// arrive in the channel.
func modelStandIn(t *testing.T, status int, answer string) (string, <-chan modelCall) {
	t.Helper()
	calls := make(chan modelCall, 16)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}
		calls <- modelCall{r.URL.Path, r.Header, string(body)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	t.Cleanup(s.Close)
	return s.URL, calls
}

// toStandIn sends what is meant for the Claude API to the stand-in, and
// refuses every other host, so that no test reaches the network.
type toStandIn struct {
	host string
	next http.RoundTripper
}

func (s toStandIn) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.anthropic.com" {
		return nil, errors.New("a test may not call " + r.URL.Host)
	}
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host, r.Host = "http", s.host, s.host
	return s.next.RoundTrip(r)
}

// replaceClaudeAPI puts the stand-in at the fixed address of the Claude API.
func replaceClaudeAPI(t *testing.T, standIn string) {
	t.Helper()
	u, err := url.Parse(standIn)
	if err != nil {
		t.Fatal(err)
	}
	before, next := http.DefaultTransport, &http.Transport{}
	http.DefaultTransport = toStandIn{u.Host, next}
	t.Cleanup(func() {
		http.DefaultTransport = before
		next.CloseIdleConnections()
	})
}

func anthropicAnswer(input string) string {
	return `{"stop_reason": "tool_use", "content": [{"type": "tool_use", "id": "t", "name": "answer", "input": ` + input + `}]}`
}

func openAIAnswer(t *testing.T, content string) string {
	t.Helper()
	b, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	return `{"choices": [{"finish_reason": "stop", "message": {"role": "assistant", "content": ` + string(b) + `}}]}`
}

// wantRound leads a new session through one round and returns the call of the model.
func wantRound(t *testing.T, r running, calls <-chan modelCall) modelCall {
	t.Helper()
	id := answer[session.Session](t, r.call(t, "POST", "/api/sessions", `{"title": "Plants"}`), http.StatusCreated).ID
	got := answer[session.Session](t, r.call(t, "POST", "/api/sessions/"+id+"/messages", `{"text": "Something with reminders"}`), http.StatusOK)
	if len(got.Messages) != 2 || got.Messages[0].Text != "Something with reminders" || got.Messages[1].Role != "ideamill" {
		t.Errorf("messages %+v", got.Messages)
	}
	if len(got.Questions) != 2 || got.Brief.Problem != "Plants die." {
		t.Errorf("after the round: %+v", got)
	}
	if len(calls) != 1 {
		t.Fatalf("the model got %d calls, want 1", len(calls))
	}
	c := <-calls
	var sent struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal([]byte(c.body), &sent); err != nil || sent.Model != "some-model" {
		t.Errorf("model %q and error %v, want some-model", sent.Model, err)
	}
	if !strings.Contains(c.body, "Something with reminders") {
		t.Error("the message did not reach the model")
	}
	return c
}

func TestAnthropicRound(t *testing.T) {
	t.Setenv(llm.AnthropicKeyVariable, fakeKey)
	address, calls := modelStandIn(t, http.StatusOK, anthropicAnswer(askRound))
	replaceClaudeAPI(t, address)
	c := wantRound(t, start(t, Config{LLM: "anthropic", Model: "some-model"}), calls)
	if c.path != "/v1/messages" || c.header.Get("X-Api-Key") != fakeKey {
		t.Errorf("path %q, key sent: %v", c.path, c.header.Get("X-Api-Key") == fakeKey)
	}
}

func TestOpenAIRound(t *testing.T) {
	for _, tt := range []struct{ name, key, want string }{
		{"with a key", fakeKey, "Bearer " + fakeKey},
		{"local server without a key", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(openAIKey, tt.key)
			address, calls := modelStandIn(t, http.StatusOK, openAIAnswer(t, askRound))
			c := wantRound(t, start(t, Config{LLM: "openai", LLMURL: address + "/v1", Model: "some-model"}), calls)
			if c.path != "/v1/chat/completions" || c.header.Get("Authorization") != tt.want {
				t.Errorf("path %q, right Authorization: %v", c.path, c.header.Get("Authorization") == tt.want)
			}
		})
	}
}

func TestProviderRefusedAtStart(t *testing.T) {
	for _, tt := range []struct {
		name, key string // the key is in the variables of both providers
		cfg       Config
		want      []string
	}{
		{"unknown name", fakeKey, Config{LLM: "nonsense", Model: "m"}, []string{"--llm", "claude", "anthropic", "openai", "fake"}},
		{"anthropic without key", "", Config{LLM: "anthropic", Model: "m"}, []string{llm.AnthropicKeyVariable}},
		{"anthropic without model", fakeKey, Config{LLM: "anthropic"}, []string{"--model"}},
		{"anthropic with a broken key", fakeKey + " x", Config{LLM: "anthropic", Model: "m"}, []string{llm.AnthropicKeyVariable}},
		{"openai without model", fakeKey, Config{LLM: "openai"}, []string{"--model"}},
		{"openai with a broken key", fakeKey + " x", Config{LLM: "openai", Model: "m"}, []string{openAIKey}},
		{"openai with a wrong address", fakeKey, Config{LLM: "openai", LLMURL: "localhost", Model: "m"}, []string{"--llm-url"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(llm.AnthropicKeyVariable, tt.key)
			t.Setenv(openAIKey, tt.key)
			if p, err := newProvider(tt.cfg); p != nil || err == nil {
				t.Errorf("provider %T and error %v, want only an error", p, err)
			}
			tt.cfg.Listen, tt.cfg.Data = "127.0.0.1:0", filepath.Join(t.TempDir(), "data")
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var out bytes.Buffer
			err := Run(ctx, tt.cfg, &out)
			if err == nil {
				t.Fatal("Run started")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q does not name %s", err, want)
				}
			}
			if strings.Contains(err.Error(), fakeKey) {
				t.Errorf("the error shows the key: %v", err)
			}
			if out.Len() != 0 {
				t.Errorf("the page was announced: %s", &out)
			}
			if _, err := os.Stat(tt.cfg.Data); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the data folder was made: %v", err)
			}
		})
	}
}

// The servers of the models repeat the key in what they say.
// A model answer with a key of real length in it is tested in internal/llm.
func TestProviderKeyStaysSecret(t *testing.T) {
	refusal := `{"error": {"message": "bad key ` + fakeKey + ` here"}}`
	for _, tt := range []struct {
		name, llm string
		status    int
		answer    string
	}{
		{"anthropic wrong key", "anthropic", http.StatusUnauthorized, refusal},
		{"anthropic refuses", "anthropic", http.StatusBadRequest, refusal},
		{"anthropic no JSON", "anthropic", http.StatusOK, fakeKey},
		{"openai wrong key", "openai", http.StatusUnauthorized, refusal},
		{"openai refuses", "openai", http.StatusBadRequest, refusal},
		{"openai no JSON", "openai", http.StatusOK, fakeKey},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logged := hushLog(t)
			t.Setenv(llm.AnthropicKeyVariable, fakeKey)
			t.Setenv(openAIKey, fakeKey)
			address, calls := modelStandIn(t, tt.status, tt.answer)
			cfg := Config{LLM: tt.llm, Model: "some-model"}
			if tt.llm == "openai" {
				cfg.LLMURL = address + "/v1"
			} else {
				replaceClaudeAPI(t, address)
			}
			r := start(t, cfg)

			created := r.call(t, "POST", "/api/sessions", `{"title": "Plants"}`)
			path := "/api/sessions/" + answer[session.Session](t, created, http.StatusCreated).ID
			failed := r.call(t, "POST", path+"/messages", `{"text": "Reminders"}`)
			wantError(t, failed, http.StatusBadGateway)
			for _, w := range []*httptest.ResponseRecorder{
				created, failed, r.call(t, "GET", path, ""), r.call(t, "GET", "/api/health", ""),
			} {
				if strings.Contains(w.Body.String(), fakeKey) {
					t.Errorf("an answer shows the key: %s", w.Body)
				}
			}
			if len(calls) == 0 {
				t.Error("the model was not asked")
			}
			r.stop() // nothing writes to the log any more
			if logged.Len() == 0 {
				t.Error("the failure is not in the log")
			}
			if strings.Contains(logged.String(), fakeKey) {
				t.Errorf("the log shows the key: %s", logged)
			}
		})
	}
}
