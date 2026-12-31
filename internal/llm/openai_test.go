package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testKey    = "fake"
	testSchema = `{"type":"object","properties":{"say":{"type":"string"}},"required":["say"],"additionalProperties":false}`
)

var question = Request{System: "the rules", Prompt: "the question of the person", Schema: json.RawMessage(testSchema)}

// call is one request that reached the stand-in.
type call struct {
	method, path string
	header       http.Header
	body         openAIRequest
}

// openAIStandIn is a server that answers with reply and keeps the calls.
type openAIStandIn struct {
	*httptest.Server
	mu   sync.Mutex
	seen []call
}

func (s *openAIStandIn) calls() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]call(nil), s.seen...)
}

func newOpenAIStandIn(t *testing.T, reply func(w http.ResponseWriter, r *http.Request, c call)) *openAIStandIn {
	t.Helper()
	s := &openAIStandIn{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := call{method: r.Method, path: r.URL.Path, header: r.Header}
		b, err := io.ReadAll(r.Body)
		if err == nil {
			err = json.Unmarshal(b, &c.body)
		}
		if err != nil {
			t.Errorf("the request cannot be read: %v", err)
		}
		s.mu.Lock()
		s.seen = append(s.seen, c)
		s.mu.Unlock()
		reply(w, r, c)
	}))
	t.Cleanup(s.Close)
	return s
}

// say answers as a model that writes content.
func say(w io.Writer, content string) {
	b, _ := json.Marshal(content)
	io.WriteString(w, `{"id":"1","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":`+string(b)+`}}]}`)
}

func newTestOpenAI(t *testing.T, base, key string) *OpenAI {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", key)
	o, err := NewOpenAI(base, "small")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestOpenAIJSONSchema(t *testing.T) {
	s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, `{"say":"good"}`) })
	for _, base := range []string{s.URL + "/v1", s.URL + "/v1/"} {
		got, err := newTestOpenAI(t, base, testKey).Complete(t.Context(), question)
		if err != nil || string(got) != `{"say":"good"}` {
			t.Fatalf("got %s, error %v", got, err)
		}
	}
	calls := s.calls()
	if len(calls) != 2 {
		t.Fatalf("%d requests, want 2", len(calls))
	}
	want := openAIRequest{
		Model:    "small",
		Messages: []openAIMessage{{"system", question.System}, {"user", question.Prompt}},
		ResponseFormat: openAIFormat{
			Type:       "json_schema",
			JSONSchema: &openAISchema{Name: "answer", Strict: true, Schema: question.Schema},
		},
	}
	for _, c := range calls {
		if c.method != "POST" || c.path != "/v1/chat/completions" || c.header.Get("Content-Type") != "application/json" {
			t.Errorf("got %s %s with %v", c.method, c.path, c.header)
		}
		if !reflect.DeepEqual(c.body, want) {
			t.Errorf("sent %+v, want %+v", c.body, want)
		}
	}

	t.Run("bad settings", func(t *testing.T) {
		t.Setenv("OPENAI_API_KEY", "")
		for _, base := range []string{
			"localhost:11434", "ftp://localhost/v1", "http://", "http:///v1", "http://%zz",
			"http://me:fake@localhost/v1", "http://localhost/v1?a=b", "http://localhost/v1?", "http://localhost/v1#a",
		} {
			if _, err := NewOpenAI(base, "small"); err == nil {
				t.Errorf("%s was accepted", base)
			} else if strings.Contains(err.Error(), "fake") {
				t.Errorf("the error repeats a password: %v", err)
			}
		}
		if _, err := NewOpenAI("http://localhost/v1", " "); err == nil {
			t.Error("an empty model was accepted")
		}
		if o, err := NewOpenAI("", "small"); err != nil || o.endpoint != "https://api.openai.com/v1/chat/completions" {
			t.Errorf("without an address: %+v, error %v", o, err)
		}
	})

	t.Run("no schema", func(t *testing.T) {
		before := len(s.calls())
		if _, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), Request{Prompt: "a"}); err == nil {
			t.Error("a request without schema was accepted")
		}
		if len(s.calls()) != before {
			t.Error("a request without schema was sent")
		}
	})

	for _, tt := range []struct{ name, body, want string }{
		{"refusal", `{"choices":[{"finish_reason":"stop","message":{"content":null,"refusal":"I cannot help"}}]}`, "refused to answer: I cannot help"},
		{"empty", `{"choices":[{"finish_reason":"stop","message":{"content":" "}}]}`, "empty"},
		{"null", `{"choices":[{"finish_reason":"stop","message":{"content":null}}]}`, "empty"},
		{"cut off", `{"choices":[{"finish_reason":"length","message":{"content":"{\"say\":\"go"}}]}`, "cut off"},
		{"filter", `{"choices":[{"finish_reason":"content_filter","message":{"content":"{}"}}]}`, "filter"},
		{"no choice", `{"choices":[]}`, "no answer"},
		{"error with status 200", `{"error":{"message":"overloaded"}}`, "overloaded"},
		{"not JSON", `<html>`, "form of chat/completions"},
		{"too large", strings.Repeat(" ", openAIMaxAnswer+1), "more than"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { io.WriteString(w, tt.body) })
			got, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), question)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %s, error %v, want one with %q", got, err, tt.want)
			}
		})
	}

	t.Run("time limit", func(t *testing.T) {
		s := newOpenAIStandIn(t, func(_ http.ResponseWriter, r *http.Request, _ call) { <-r.Context().Done() })
		o := newTestOpenAI(t, s.URL, "")
		if o.timeout != 5*time.Minute {
			t.Errorf("the limit is %s, want 5 minutes", o.timeout)
		}
		o.timeout = 50 * time.Millisecond
		if _, err := o.Complete(t.Context(), question); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "no answer within") {
			t.Errorf("error %v", err)
		}
		stopped, stop := context.WithCancel(t.Context())
		stop()
		if _, err := o.Complete(stopped, question); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
	})

	t.Run("server away", func(t *testing.T) {
		s := newOpenAIStandIn(t, nil)
		s.Close()
		if _, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), question); err == nil || !strings.Contains(err.Error(), "--llm-url") {
			t.Errorf("error %v", err)
		}
	})
}

func TestOpenAIFallsBackToJSONObject(t *testing.T) {
	for _, status := range []int{400, 422} {
		s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, c call) {
			if c.body.ResponseFormat.Type == "json_schema" {
				w.WriteHeader(status)
				io.WriteString(w, `{"error":{"message":"response_format json_schema is not supported"}}`)
				return
			}
			say(w, `{"say":"good"}`)
		})
		got, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), question)
		if err != nil || string(got) != `{"say":"good"}` {
			t.Fatalf("status %d: got %s, error %v", status, got, err)
		}
		calls := s.calls()
		if len(calls) != 2 {
			t.Fatalf("status %d: %d requests, want 2", status, len(calls))
		}
		second := calls[1].body
		if !reflect.DeepEqual(second.ResponseFormat, openAIFormat{Type: "json_object"}) {
			t.Errorf("second format %+v", second.ResponseFormat)
		}
		system := second.Messages[0]
		for _, part := range []string{question.System, testSchema, "JSON object"} {
			if system.Role != "system" || !strings.Contains(system.Content, part) {
				t.Errorf("the system message lacks %q: %+v", part, system)
			}
		}
		if second.Messages[1] != (openAIMessage{"user", question.Prompt}) {
			t.Errorf("the question changed: %+v", second.Messages[1])
		}
	}

	for status, requests := range map[int]int{400: 2, 422: 2, 401: 1, 403: 1, 404: 1, 429: 1, 500: 1, 503: 1} {
		s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":"no such model"}`)
		})
		_, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), question)
		if err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) || !strings.Contains(err.Error(), "no such model") {
			t.Errorf("status %d: error %v", status, err)
		}
		if n := len(s.calls()); n != requests {
			t.Errorf("status %d: %d requests, want %d", status, n, requests)
		}
	}
}

func TestOpenAIMissingKey(t *testing.T) {
	s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, `{"say":"good"}`) })
	if _, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), question); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.calls()[0].header["Authorization"]; ok {
		t.Errorf("Authorization %q was sent without a key", got)
	}
}

func TestOpenAITextAroundJSON(t *testing.T) {
	const object = `{"say":"a } and { and \" }","more":{"a":[{}]}}`
	for _, tt := range []struct{ name, content, want string }{
		{"alone", object, object},
		{"space", "\n " + object + "\n", object},
		{"text", "Here it is: " + object + " I hope {this} helps.", object},
		{"brace in the text", "I fill {say} and {\n more } :-{ now: " + object, object},
		{"code fence", "```json\n" + object + "\n```", object},
		{"thinking", "<think>Maybe {\"say\":\"no\"}?</think>\n" + object, object},
		{"thinking and code fence", "\n<think>\nhm\n</think>\n```\n" + object + "\n```", object},
		{"think inside a string", `{"say":"<think>a</think>"}`, `{"say":"<think>a</think>"}`},

		{"no object", "I do not know.", "I do not know."},
		{"unfinished", `Here: {"more":{"say":"part"},"say":`, `Here: {"more":{"say":"part"},"say":`},
		{"broken", `{"more":{"say":"part"},oops}`, `{"more":{"say":"part"},oops}`},
		{"unfinished thinking", `<think>Maybe {"say":"no"}`, `<think>Maybe {"say":"no"}`},
		{"other JSON", `[{"say":"a"}]`, `[{"say":"a"}]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, tt.content) })
			got, err := newTestOpenAI(t, s.URL, "").Complete(t.Context(), question)
			if err != nil || string(got) != tt.want {
				t.Errorf("got %s, error %v, want %s", got, err, tt.want)
			}
		})
	}
}

func TestOpenAIAskChecksAnswer(t *testing.T) {
	for _, way := range []string{"json_schema", "json_object"} {
		for _, first := range []string{`{"say":"bad"}`, "I do not know."} {
			for _, second := range []string{"good", "bad"} {
				t.Run(way+" "+first+" "+second, func(t *testing.T) {
					var prompts []string
					s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, c call) {
						if c.body.ResponseFormat.Type != way {
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						prompts = append(prompts, c.body.Messages[1].Content)
						if len(prompts) == 1 {
							say(w, first)
							return
						}
						say(w, "Sorry! {\"say\":\""+second+"\"}")
					})
					got, err := Ask(t.Context(), newTestOpenAI(t, s.URL, ""), question, wantGood)
					if second == "good" && (err != nil || got.Say != "good") {
						t.Errorf("got %+v, error %v", got, err)
					}
					if second == "bad" && err == nil {
						t.Errorf("a second bad answer was accepted: %+v", got)
					}
					if len(prompts) != 2 || !strings.Contains(prompts[1], first) {
						t.Errorf("the prompts are %q, want two with the bad answer in the second", prompts)
					}
				})
			}
		}
	}
}

func TestOpenAIKeyOnlyToItsAddress(t *testing.T) {
	other := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, `{"say":"good"}`) })

	own := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, `{"say":"good"}`) })
	if _, err := newTestOpenAI(t, own.URL, testKey).Complete(t.Context(), question); err != nil {
		t.Fatal(err)
	}
	if got := own.calls()[0].header.Get("Authorization"); got != "Bearer "+testKey {
		t.Errorf("Authorization %q", got)
	}

	for _, status := range []int{301, 302, 303, 307, 308} {
		for _, target := range []string{other.URL + "/v1/chat/completions", "/elsewhere"} {
			s := newOpenAIStandIn(t, func(w http.ResponseWriter, r *http.Request, _ call) {
				w.Header().Set("Location", target)
				w.WriteHeader(status)
			})
			_, err := newTestOpenAI(t, s.URL, testKey).Complete(t.Context(), question)
			if err == nil || !strings.Contains(err.Error(), "redirect") {
				t.Errorf("status %d to %s: error %v", status, target, err)
			}
			if n := len(s.calls()); n != 1 {
				t.Errorf("status %d to %s: %d requests, want 1", status, target, n)
			}
		}
	}

	// A proxy would be another address, too.
	t.Setenv("HTTP_PROXY", other.URL)
	t.Setenv("HTTPS_PROXY", other.URL)
	if newTestOpenAI(t, "https://llm.example/v1", testKey).http.Transport.(*http.Transport).Proxy != nil {
		t.Error("a proxy is used")
	}

	t.Setenv("OPENAI_API_KEY", testKey)
	for _, base := range []string{"http://llm.example/v1", "http://192.168.1.5:11434/v1", "http://localhost.evil.example/v1"} {
		_, err := NewOpenAI(base, "small")
		if err == nil || !strings.Contains(err.Error(), "https") || !strings.Contains(err.Error(), "unset OPENAI_API_KEY") {
			t.Errorf("%s with a key: error %v", base, err)
		}
	}
	for _, base := range []string{"", "https://llm.example/v1", "http://localhost:11434/v1", "http://[::1]:11434/v1"} {
		if _, err := NewOpenAI(base, "small"); err != nil {
			t.Errorf("%s with a key: %v", base, err)
		}
	}
	t.Setenv("OPENAI_API_KEY", "")
	if _, err := NewOpenAI("http://192.168.1.5:11434/v1", "small"); err != nil {
		t.Errorf("plain http without a key: %v", err)
	}

	if n := len(other.calls()); n != 0 {
		t.Errorf("the other server got %d requests", n)
	}
}

func TestOpenAIKeyNotInErrors(t *testing.T) {
	status := func(code int, body string) func(http.ResponseWriter, *http.Request, call) {
		return func(w http.ResponseWriter, _ *http.Request, _ call) {
			w.WriteHeader(code)
			io.WriteString(w, body)
		}
	}
	for _, tt := range []struct {
		name, want string
		reply      func(http.ResponseWriter, *http.Request, call)
	}{
		{"message", "wrong key: (key)", status(401, `{"error":{"message":"wrong key: `+testKey+`"}}`)},
		{"escaped", "wrong key: (key)", status(401, `{"error":"wrong key: \u0066`+testKey[1:]+`"}`)},
		{"plain text", "wrong key: (key)", status(401, "wrong key: "+testKey)},
		{"at the cut", "401", status(401, strings.Repeat("a", 298)+testKey)},
		{"after the fallback", "(key)", status(400, `{"error":"`+testKey+`"}`)},
		{"other JSON", "500", status(500, `{"detail":"`+testKey+`"}`)},
		{"the prompt", "left out", status(500, `{"error":"you said: `+question.Prompt+`"}`)},
		{"refusal", "(key)", status(200, `{"choices":[{"message":{"refusal":"`+testKey+`"}}]}`)},
		{"answer", "contains the key", func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, `{"say":"`+testKey+`"}`) }},
		{"not HTTP", "call failed", func(w http.ResponseWriter, _ *http.Request, _ call) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			io.WriteString(conn, testKey+"\r\n\r\n")
		}},
		{"bad redirect", "call failed", func(w http.ResponseWriter, _ *http.Request, _ call) {
			w.Header().Set("Location", "http://%zz/"+testKey)
			w.WriteHeader(http.StatusFound)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newOpenAIStandIn(t, tt.reply)
			o := newTestOpenAI(t, s.URL, testKey)
			o.realKey = true // the word in testKey is too short to count as one
			_, err := Ask(t.Context(), o, question, wantGood)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %v, want one with %q", err, tt.want)
			}
			// "aa" and the first letter: a part of the key that the cut left over.
			if strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "aa"+testKey[:1]) || strings.Contains(err.Error(), question.Prompt) {
				t.Errorf("the error tells too much: %v", err)
			}
		})
	}

	t.Run("a short word is no real key", func(t *testing.T) {
		s := newOpenAIStandIn(t, func(w http.ResponseWriter, _ *http.Request, _ call) { say(w, `{"say":"`+testKey+`"}`) })
		got, err := newTestOpenAI(t, s.URL, testKey).Complete(t.Context(), question)
		if err != nil || string(got) != `{"say":"`+testKey+`"}` {
			t.Errorf("got %s, error %v", got, err)
		}
	})

	t.Setenv("OPENAI_API_KEY", testKey+"\n"+testKey)
	if _, err := NewOpenAI("", "small"); err == nil || strings.Contains(err.Error(), testKey) {
		t.Errorf("two keys: error %v", err)
	}
}
