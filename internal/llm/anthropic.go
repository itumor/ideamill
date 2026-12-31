package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// AnthropicKeyVariable is the environment variable that holds the key.
const AnthropicKeyVariable = "ANTHROPIC_API_KEY"

const (
	anthropicURL       = "https://api.anthropic.com/v1/messages"
	anthropicVersion   = "2023-06-01"
	anthropicTool      = "answer"
	anthropicTimeLimit = 5 * time.Minute
	// anthropicMaxTokens is room for a long plan, and no more than what current
	// models accept without streaming.
	anthropicMaxTokens = 16000
	anthropicMaxAnswer = 8 << 20

	// statusOverloaded is what the API sends when it has too much to do.
	statusOverloaded = 529

	maxRetries   = 3 // after the first request
	firstWait    = 2 * time.Second
	minRetryWait = time.Second // so that "Retry-After: 0" does not become a tight loop
	maxRetryWait = time.Minute
)

// Anthropic is a Provider that asks the Messages API with a key. Make it with
// NewAnthropic. It logs nothing, and the key is in none of its errors.
type Anthropic struct {
	Timeout time.Duration // limit for one Complete with all its tries; 0 means 5 minutes

	model  string
	url    string
	client *http.Client
	sleep  func(context.Context, time.Duration) error

	// The key is kept only inside these functions, so that printing an
	// Anthropic does not show it.
	authorize func(*http.Request)
	redact    func(string) string
}

// NewAnthropic returns a provider that uses the key and the model. Both are
// required, and the error names what is missing.
func NewAnthropic(key, model string) (*Anthropic, error) {
	key, model = strings.TrimSpace(key), strings.TrimSpace(model)
	var missing []string
	if key == "" {
		missing = append(missing, "a key in the environment variable "+AnthropicKeyVariable)
	}
	if model == "" {
		missing = append(missing, "the name of a model in --model")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("anthropic: the provider needs %s", strings.Join(missing, " and "))
	}
	if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, fmt.Errorf("anthropic: the key in %s has characters that no key has", AnthropicKeyVariable)
	}
	return &Anthropic{
		model: model,
		url:   anthropicURL,
		// net/http would send the key along to the target of a redirect, even
		// on another host. So the redirect itself is the answer.
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		sleep:     sleep,
		authorize: func(r *http.Request) { r.Header.Set("X-Api-Key", key) },
		redact:    strings.NewReplacer(key, "[key]", url.QueryEscape(key), "[key]").Replace,
	}, nil
}

func (a *Anthropic) timeLimit() time.Duration {
	if a.Timeout > 0 {
		return a.Timeout
	}
	return anthropicTimeLimit
}

type anthropicRequest struct {
	Model      string             `json:"model"`
	MaxTokens  int                `json:"max_tokens"`
	System     string             `json:"system,omitempty"`
	Messages   []anthropicMessage `json:"messages"`
	Tools      []anthropicToolDef `json:"tools"`
	ToolChoice anthropicChoice    `json:"tool_choice"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicChoice struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// anthropicAnswer holds the fields that matter; the API sends more.
type anthropicAnswer struct {
	StopReason string `json:"stop_reason"`
	Content    []struct {
		Type  string          `json:"type"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
}

// Complete makes the model call one tool whose input is the answer. Only when
// the API is at a limit or overloaded does it wait and send the request again.
func (a *Anthropic) Complete(ctx context.Context, r Request) (json.RawMessage, error) {
	if len(r.Schema) == 0 {
		return nil, errors.New("anthropic: the request has no schema")
	}
	payload, err := json.Marshal(anthropicRequest{
		Model:     a.model,
		MaxTokens: anthropicMaxTokens,
		System:    r.System,
		Messages:  []anthropicMessage{{Role: "user", Content: r.Prompt}},
		Tools: []anthropicToolDef{{
			Name:        anthropicTool,
			Description: "Gives the complete answer in the required form.",
			InputSchema: r.Schema,
		}},
		ToolChoice: anthropicChoice{Type: "tool", Name: anthropicTool},
	})
	if err != nil {
		return nil, fmt.Errorf("anthropic: encode the request: %w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, a.timeLimit())
	defer cancel()
	for retry := 0; ; retry++ {
		status, header, body, err := a.send(runCtx, payload)
		if err != nil {
			return nil, a.connectionError(ctx, runCtx, err, r.Prompt)
		}
		if status == http.StatusOK {
			return a.answer(body)
		}
		refused := a.statusError(status, body, r.Prompt)
		if status != http.StatusTooManyRequests && status != statusOverloaded {
			return nil, refused
		}
		if retry == maxRetries {
			return nil, fmt.Errorf("%w; gave up after %d tries, try again later", refused, retry+1)
		}
		wait := retryWait(header.Get("Retry-After"), retry, time.Now())
		deadline, _ := runCtx.Deadline()
		if wait > maxRetryWait || wait >= time.Until(deadline) {
			return nil, fmt.Errorf("%w; the wait of %s before the next try is too long, try again later",
				refused, wait.Round(time.Second))
		}
		if err := a.sleep(runCtx, wait); err != nil {
			return nil, fmt.Errorf("%w; stopped while waiting for the next try: %w", refused, err)
		}
	}
}

// send makes one request and reads the whole answer.
func (a *Anthropic) send(ctx context.Context, payload []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, nil, err
	}
	a.authorize(req)
	req.Header.Set("Anthropic-Version", anthropicVersion)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ideamill")
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, anthropicMaxAnswer+1))
	if resp.StatusCode != http.StatusOK {
		// The status says enough, even without the whole text.
		return resp.StatusCode, resp.Header, body, nil
	}
	if err == nil && len(body) > anthropicMaxAnswer {
		err = fmt.Errorf("the answer is larger than %d MB", anthropicMaxAnswer>>20)
	}
	return resp.StatusCode, resp.Header, body, err
}

// connectionError says why no answer came. Errors of net/http are passed on as
// text only: they can repeat what the other side sent, and so the key.
func (a *Anthropic) connectionError(ctx, runCtx context.Context, err error, prompt string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("anthropic: stopped: %w", err)
	}
	if err := runCtx.Err(); err != nil {
		return fmt.Errorf("anthropic: no answer within %s: %w", a.timeLimit(), err)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("anthropic: the connection failed%s", safeDetail(a.redact(err.Error()), prompt))
}

// statusError turns an answer with another status than 200 into an error.
func (a *Anthropic) statusError(status int, body []byte, prompt string) error {
	var said struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &said) // an answer that is not JSON is only its status
	detail := safeDetail(a.redact(said.Error.Message), prompt)

	var why string
	switch {
	case status == http.StatusUnauthorized:
		why, detail = "the API does not accept the key: check "+AnthropicKeyVariable, ""
	case status == http.StatusForbidden:
		why = "the key may not do this"
	case status == http.StatusNotFound:
		why = "not found: check the name in --model"
	case status == http.StatusTooManyRequests:
		why = "the limit of the key is reached"
	case status == statusOverloaded:
		why = "the API is overloaded"
	case status >= 300 && status < 400:
		why = "the API sent the call to another address, which is not followed"
	case status >= 500:
		why = "the API has a problem"
	default:
		why = "the API refused the call"
	}
	return fmt.Errorf("anthropic: %s (status %d)%s", why, status, detail)
}

// answer takes the input of the tool out of a good answer.
func (a *Anthropic) answer(body []byte) (json.RawMessage, error) {
	var got anthropicAnswer
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, errors.New("anthropic: the answer of the API is not the expected JSON")
	}
	switch got.StopReason {
	case "max_tokens", "model_context_window_exceeded":
		// The input of the tool can be valid JSON and still lack its end.
		return nil, fmt.Errorf("anthropic: the answer was cut off (%s): ask for less at once", got.StopReason)
	case "refusal":
		return nil, errors.New("anthropic: the model refused to answer")
	}
	for _, block := range got.Content {
		if block.Type == "tool_use" && block.Name == anthropicTool && len(block.Input) > 0 && string(block.Input) != "null" {
			return block.Input, nil
		}
	}
	return nil, errors.New("anthropic: the model did not answer in the required form")
}

// retryWait is the time that the API asks for, or one that doubles with each try.
func retryWait(after string, retry int, now time.Time) time.Duration {
	after = strings.TrimSpace(after)
	if seconds, err := strconv.ParseInt(after, 10, 64); err == nil && seconds >= 0 {
		return max(time.Duration(min(seconds, 1<<32))*time.Second, minRetryWait)
	}
	if at, err := http.ParseTime(after); err == nil {
		return max(at.Sub(now), minRetryWait)
	}
	return firstWait << retry
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
