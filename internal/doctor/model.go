package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
)

const (
	anthropicVersion = "2023-06-01"
	openAIKey        = "OPENAI_API_KEY"
	maxModels        = 4 << 20 // bytes of a list of models
)

const (
	useAnthropic = "set " + llm.AnthropicKeyVariable + " and use --llm anthropic with --model"
	useLocal     = "use --llm openai with --llm-url and --model for a local model such as Ollama"
)

func checkModel(ctx context.Context, s Settings, o outside) Result {
	r := Result{Part: "model"}
	if s.ModelErr != nil {
		r.Found = s.ModelErr.Error()
		switch s.LLM {
		case "anthropic":
			r.Do = "Set " + llm.AnthropicKeyVariable + " to a key and --model (IDEAMILL_MODEL) to the name of a model, or " + useLocal + "."
		case "openai":
			r.Do = "Set --llm-url (IDEAMILL_LLM_URL), --model (IDEAMILL_MODEL) and, if the server wants a key, " + openAIKey + "."
		case "fake":
			r.Do = "Set --model (IDEAMILL_MODEL) to a file with a JSON array of answers."
		default:
			r.Do = "Set --llm (IDEAMILL_LLM) to claude, anthropic, openai or fake."
		}
		return r
	}
	switch s.LLM {
	case "", "claude":
		return checkClaude(r, o)
	case "anthropic":
		return checkAnthropic(ctx, r, s, o)
	case "openai":
		return checkOpenAI(ctx, r, s, o)
	case "fake":
		r.OK = true
		r.Found = "prepared answers from " + s.Model + ", no real model"
		return r
	}
	r.Found = fmt.Sprintf("there is no provider %q", s.LLM)
	r.Do = "Set --llm (IDEAMILL_LLM) to claude, anthropic, openai or fake."
	return r
}

func checkClaude(r Result, o outside) Result {
	path, err := o.lookPath("claude")
	if err != nil {
		r.Found = "the program claude (Claude Code) is not in PATH"
		r.Do = "Install Claude Code and log in. A container has no Claude Code and needs a key or a local model: " +
			useAnthropic + ", or " + useLocal + "."
		return r
	}
	r.OK = true
	r.Found = "Claude Code is at " + path
	r.Do = "Whether it is logged in was not checked: run claude once to see it."
	return r
}

// checkAnthropic reads the description of the model, which costs nothing and
// needs a valid key.
func checkAnthropic(ctx context.Context, r Result, s Settings, o outside) Result {
	model := strings.TrimSpace(s.Model)
	header := http.Header{}
	header.Set("X-Api-Key", strings.TrimSpace(s.Getenv(llm.AnthropicKeyVariable)))
	header.Set("Anthropic-Version", anthropicVersion)
	client := &http.Client{CheckRedirect: noRedirect}
	status, _, err := get(ctx, client, o, o.anthropic+"/v1/models/"+url.PathEscape(model), header)
	switch {
	case err != nil:
		r.Found = "Anthropic cannot be reached: " + err.Error()
		r.Do = "Check that this machine reaches " + o.anthropic + " and try again."
	case status == http.StatusOK:
		r.OK = true
		r.Found = "Anthropic accepts the key and knows the model " + model
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		r.Found = fmt.Sprintf("Anthropic refuses the key (status %d)", status)
		r.Do = "Set " + llm.AnthropicKeyVariable + " to a valid key."
	case status == http.StatusNotFound:
		r.Found = "Anthropic does not know the model " + model
		r.Do = "Set --model (IDEAMILL_MODEL) to the name of a model of Anthropic."
	default:
		r.Found = fmt.Sprintf("Anthropic answered with status %d", status)
		r.Do = "Try again later."
	}
	return r
}

// checkOpenAI reads the list of models. ModelErr being nil means that the
// provider accepts the address and lets the key go there.
func checkOpenAI(ctx context.Context, r Result, s Settings, o outside) Result {
	address := s.LLMURL
	if address == "" {
		address = o.openAI
	}
	base, err := url.Parse(address)
	if err != nil || base.User != nil {
		r.Found = "the address in --llm-url cannot be used" // not repeated: it may hold a password
		r.Do = "Set --llm-url (IDEAMILL_LLM_URL) to an address such as http://localhost:11434/v1."
		return r
	}
	header := http.Header{}
	if key := strings.TrimSpace(s.Getenv(openAIKey)); key != "" {
		header.Set("Authorization", "Bearer "+key)
	}
	// No proxy, like the provider: the key belongs to this address only.
	client := &http.Client{CheckRedirect: noRedirect, Transport: &http.Transport{DisableKeepAlives: true}}
	status, body, err := get(ctx, client, o, base.JoinPath("models").String(), header)
	switch {
	case err != nil:
		r.Found = fmt.Sprintf("no server answers at %s: %v", base, err)
		r.Do = "Start the server of --llm-url. Inside a container, localhost is the container itself: use host.docker.internal for a model on your machine."
	case status == http.StatusOK:
		r.OK = true
		r.Found = fmt.Sprintf("the server at %s answers", base)
		if !lists(body, strings.TrimSpace(s.Model)) {
			r.Do = "It does not list the model " + s.Model + ": load it there, or check --model (IDEAMILL_MODEL)."
		}
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		r.Found = fmt.Sprintf("the server at %s refuses the key (status %d)", base, status)
		r.Do = "Set " + openAIKey + " to a valid key for this server."
	default:
		r.Found = fmt.Sprintf("the server at %s answered with status %d", base, status)
		r.Do = "Check --llm-url (IDEAMILL_LLM_URL): it often ends in /v1."
	}
	return r
}

// lists reports whether a list of models has the name. It is only good for a
// hint, because some servers take any name. Ollama adds ":latest".
func lists(body []byte, model string) bool {
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &list) != nil {
		return false
	}
	names := []string{model, model + ":latest"}
	for _, m := range list.Data {
		if slices.Contains(names, m.ID) {
			return true
		}
	}
	return false
}

// get returns the status and the body. Its errors hold neither header nor address.
func get(ctx context.Context, client *http.Client, o outside, address string, header http.Header) (int, []byte, error) {
	limited, cancel := context.WithTimeout(ctx, o.limit)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, errors.New("the address cannot be used")
	}
	req.Header = header
	res, err := client.Do(req)
	if err == nil {
		defer res.Body.Close()
		var body []byte
		if body, err = io.ReadAll(io.LimitReader(res.Body, maxModels)); err == nil {
			return res.StatusCode, body, nil
		}
	}
	if ctx.Err() == nil && limited.Err() != nil {
		return 0, nil, fmt.Errorf("no answer within %s: %w", o.limit, limited.Err())
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return 0, nil, err
}
