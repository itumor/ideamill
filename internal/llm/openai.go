package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"
)

const (
	openAIBase        = "https://api.openai.com/v1"
	openAITimeLimit   = 5 * time.Minute
	openAIDialTimeout = 10 * time.Second
	openAIMaxAnswer   = 4 << 20
	// A key of this length is a real one. Local servers often get a word such as
	// "ollama" as the key, which an answer may contain for a good reason.
	realKeyLength = 20
)

// OpenAI is a Provider for every server with the API of OpenAI, such as Ollama.
// Make one with NewOpenAI.
type OpenAI struct {
	endpoint string
	model    string
	key      string // goes to endpoint only, and into no error
	realKey  bool   // whether key is long enough to be a real one
	http     *http.Client
	timeout  time.Duration // limit for one Complete
}

// NewOpenAI makes a provider for the server at baseURL, such as
// http://localhost:11434/v1; empty means OpenAI itself. The key comes from
// OPENAI_API_KEY and may be missing. It belongs to the address baseURL.
func NewOpenAI(baseURL, model string) (*OpenAI, error) {
	base, err := parseBase(baseURL)
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
	}
	if strings.TrimSpace(model) == "" {
		return nil, errors.New("openai: name a model with --model")
	}
	key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	if strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return nil, errors.New("openai: set OPENAI_API_KEY to one key: it has a space or a line break inside")
	}
	if key != "" && base.Scheme != "https" && !loopback(base) {
		return nil, errors.New("openai: use https in --llm-url or unset OPENAI_API_KEY: plain http would show the key to the network")
	}
	return &OpenAI{
		endpoint: base.JoinPath("chat/completions").String(),
		model:    model,
		key:      key,
		realKey:  len(key) >= realKeyLength,
		timeout:  openAITimeLimit,
		http: &http.Client{
			// No proxy: the page names the host that gets the words, and a proxy
			// would be another one.
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: openAIDialTimeout}).DialContext,
				TLSHandshakeTimeout: openAIDialTimeout,
				DisableKeepAlives:   true,
			},
			// A redirect could carry the key or the words elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// parseBase reads the setting --llm-url.
func parseBase(baseURL string) (*url.URL, error) {
	if baseURL == "" {
		baseURL = openAIBase
	}
	u, err := url.Parse(baseURL)
	// The address is not repeated in this error: it may hold a password.
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("the address in --llm-url must look like http://localhost:11434/v1")
	}
	return u, nil
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAISchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type openAIFormat struct {
	Type       string        `json:"type"`
	JSONSchema *openAISchema `json:"json_schema,omitempty"`
}

type openAIRequest struct {
	Model          string          `json:"model"`
	Messages       []openAIMessage `json:"messages"`
	ResponseFormat openAIFormat    `json:"response_format"`
}

// openAIAnswer holds the fields that matter; servers write many more.
type openAIAnswer struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
	} `json:"choices"`
}

// Complete asks for an answer in the form of the schema. A server that refuses
// json_schema is asked once more with json_object and the schema as text. If the
// answer holds no complete object, its text comes back as it is, for Ask to refuse.
func (o *OpenAI) Complete(ctx context.Context, r Request) (json.RawMessage, error) {
	if len(r.Schema) == 0 {
		return nil, errors.New("openai: the request has no schema")
	}
	limited, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()

	status, body, err := o.post(limited, r.System, r.Prompt, openAIFormat{
		Type:       "json_schema",
		JSONSchema: &openAISchema{Name: "answer", Strict: true, Schema: r.Schema},
	})
	if err == nil && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) {
		system := strings.TrimSpace(r.System + "\n\nAnswer with one JSON object and nothing else. It must fit this JSON Schema:\n" + string(r.Schema))
		status, body, err = o.post(limited, system, r.Prompt, openAIFormat{Type: "json_object"})
	}
	if err != nil {
		return nil, o.callError(ctx, limited, err, r.Prompt)
	}
	switch {
	case status >= 300 && status < 400:
		return nil, fmt.Errorf("openai: set --llm-url to the final address: the server answered with a redirect (status %d), which is not followed", status)
	case status != http.StatusOK:
		return nil, fmt.Errorf("openai: the server answered with status %d%s", status, o.detail(serverMessage(body), r.Prompt))
	}
	return o.read(body, r.Prompt)
}

// post sends one request and returns the status and the body of the answer.
func (o *OpenAI) post(ctx context.Context, system, prompt string, format openAIFormat) (int, []byte, error) {
	sent, err := json.Marshal(openAIRequest{
		Model:          o.model,
		Messages:       []openAIMessage{{Role: "system", Content: system}, {Role: "user", Content: prompt}},
		ResponseFormat: format,
	})
	if err != nil {
		return 0, nil, fmt.Errorf("pack the request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(sent))
	if err != nil {
		return 0, nil, fmt.Errorf("make the request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if o.key != "" {
		req.Header.Set("Authorization", "Bearer "+o.key)
	}
	res, err := o.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, openAIMaxAnswer+1))
	if err != nil {
		return 0, nil, err
	}
	if len(body) > openAIMaxAnswer {
		return 0, nil, fmt.Errorf("the answer has more than %d bytes", openAIMaxAnswer)
	}
	return res.StatusCode, body, nil
}

// read takes the JSON out of the body of a good answer.
func (o *OpenAI) read(body []byte, prompt string) (json.RawMessage, error) {
	var answer openAIAnswer
	if json.Unmarshal(body, &answer) != nil {
		// The error of the decoder can repeat a part of the body.
		return nil, errors.New("openai: the server did not answer in the form of chat/completions")
	}
	if len(answer.Choices) == 0 {
		return nil, fmt.Errorf("openai: the server sent no answer%s", o.detail(serverMessage(body), prompt))
	}
	choice := answer.Choices[0]
	content := choice.Message.Content
	switch {
	case choice.Message.Refusal != "":
		return nil, fmt.Errorf("openai: the model refused to answer%s", o.detail(choice.Message.Refusal, prompt))
	case choice.FinishReason == "length":
		return nil, errors.New("openai: the answer was cut off: use a model or a server setting that allows longer answers")
	case choice.FinishReason == "content_filter":
		return nil, errors.New("openai: a filter of the server stopped the answer")
	case strings.TrimSpace(content) == "":
		return nil, errors.New("openai: the answer is empty")
	case o.realKey && strings.Contains(content, o.key):
		// The answer reaches the page, the session file and errors of Ask.
		return nil, errors.New("openai: the answer was dropped because it contains the key")
	}
	return onlyObject(content), nil
}

// callError tells apart why a call failed: the caller gave up, the time was
// over, or something else.
func (o *OpenAI) callError(caller, limited context.Context, err error, prompt string) error {
	if err := caller.Err(); err != nil {
		return fmt.Errorf("openai: stopped: %w", err)
	}
	if err := limited.Err(); err != nil {
		return fmt.Errorf("openai: no answer within %s: %w", o.timeout, err)
	}
	var network *net.OpError
	if errors.As(err, &network) {
		return fmt.Errorf("openai: check that the server of --llm-url runs: %w", network)
	}
	// Other errors of net/http can repeat what the server sent.
	return fmt.Errorf("openai: the call failed%s", o.detail(err.Error(), prompt))
}

// detail is safeDetail for text from the server, which may repeat the key.
func (o *OpenAI) detail(text, prompt string) string {
	if o.key != "" {
		text = strings.ReplaceAll(text, o.key, "(key)")
	}
	return safeDetail(text, prompt)
}

// serverMessage returns what the body of an error says: {"error": {"message": "..."}},
// {"error": "..."} or plain text. JSON of another form gives "".
func serverMessage(body []byte) string {
	if !json.Valid(body) {
		return string(body)
	}
	var outer struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &outer) != nil {
		return ""
	}
	var text string
	if json.Unmarshal(outer.Error, &text) == nil {
		return text
	}
	var inner struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(outer.Error, &inner) != nil {
		return ""
	}
	return inner.Message
}

// onlyObject removes a leading <think> block and the text or code fence around
// the first complete JSON object. Without such an object it returns text as it is.
func onlyObject(text string) json.RawMessage {
	rest := strings.TrimSpace(text)
	if thought, ok := strings.CutPrefix(rest, "<think>"); ok {
		_, after, closed := strings.Cut(thought, "</think>")
		if !closed {
			return json.RawMessage(text)
		}
		rest = strings.TrimSpace(after)
	}
	if json.Valid([]byte(rest)) {
		return json.RawMessage(rest)
	}
	for {
		start := strings.IndexByte(rest, '{')
		if start < 0 {
			return json.RawMessage(text)
		}
		rest = rest[start:]
		// A brace in a sentence is no object: that starts with a name or ends at once.
		inside := strings.TrimLeft(rest[1:], " \t\r\n")
		if !strings.HasPrefix(inside, `"`) && !strings.HasPrefix(inside, "}") {
			rest = rest[1:]
			continue
		}
		end := objectEnd(rest)
		if end < 0 {
			// Not finished. An object inside of it is only a part of the answer.
			return json.RawMessage(text)
		}
		if json.Valid([]byte(rest[:end])) {
			return json.RawMessage(rest[:end])
		}
		rest = rest[end:]
	}
}

// objectEnd returns the index behind the brace that closes the one at the start
// of text, or -1. Braces inside strings do not count.
func objectEnd(text string) int {
	depth, inString := 0, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case inString && c == '\\':
			i++
		case c == '"':
			inString = !inString
		case inString:
		case c == '{':
			depth++
		case c == '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
