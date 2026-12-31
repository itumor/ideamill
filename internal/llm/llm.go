// Package llm asks a model and returns JSON that fits a schema.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

// Request is one question to a model.
type Request struct {
	System string          // rules, written by us
	Prompt string          // data: what the person said, the brief, the plan
	Schema json.RawMessage // JSON Schema of the answer
}

// Provider is a model that answers in a fixed form.
type Provider interface {
	// Complete returns JSON that fits the schema, or an error.
	Complete(ctx context.Context, r Request) (json.RawMessage, error)
}

// Ask decodes the answer of p into a T and runs check on it; check may be nil.
// An answer that does not decode or that check refuses goes back once with the
// reason. A second bad answer is an error. An error of the provider itself is
// returned at once, because no answer exists that could be corrected.
//
// The error of check becomes part of the next prompt and of the returned error.
func Ask[T any](ctx context.Context, p Provider, r Request, check func(T) error) (T, error) {
	var zero T
	answer, err := p.Complete(ctx, r)
	if err != nil {
		return zero, fmt.Errorf("ask the model: %w", err)
	}
	value, reason := decode(answer, check)
	if reason == nil {
		return value, nil
	}

	// The refused answer and the reason are data, so they go into the prompt.
	again := r
	again.Prompt = fmt.Sprintf("%s\n\nYour last answer was refused.\nThe answer: %s\nThe reason: %v\nAnswer again and correct this mistake.",
		r.Prompt, answer, reason)
	answer, err = p.Complete(ctx, again)
	if err != nil {
		return zero, fmt.Errorf("ask the model again after a bad answer (%v): %w", reason, err)
	}
	value, reason = decode(answer, check)
	if reason != nil {
		return zero, fmt.Errorf("the model gave a second bad answer: %w", reason)
	}
	return value, nil
}

func decode[T any](answer json.RawMessage, check func(T) error) (T, error) {
	var value T
	if err := json.Unmarshal(answer, &value); err != nil {
		return value, fmt.Errorf("the answer does not have the right form: %w", err)
	}
	if check != nil {
		if err := check(value); err != nil {
			return value, err
		}
	}
	return value, nil
}
