package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
)

// Fake is a Provider for tests and for the demo. It is safe for concurrent use.
type Fake struct {
	mu      sync.Mutex
	answers []json.RawMessage
}

// NewFake reads the answers from a file that holds one JSON array. Each element
// is one answer, and Complete returns them in order.
func NewFake(path string) (*Fake, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the answers of the fake model: %w", err)
	}
	var answers []json.RawMessage
	if err := json.Unmarshal(data, &answers); err != nil {
		return nil, fmt.Errorf("read the answers of the fake model in %s: %w", path, err)
	}
	return &Fake{answers: answers}, nil
}

// Complete returns the next answer and fails when none is left.
func (f *Fake) Complete(ctx context.Context, _ Request) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("fake model: %w", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.answers) == 0 {
		return nil, errors.New("fake model: no answer left")
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	return answer, nil
}
