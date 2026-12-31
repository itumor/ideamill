package llm

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type answer struct {
	Say string `json:"say"`
}

func newFake(t *testing.T, content string) *Fake {
	t.Helper()
	path := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := NewFake(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// recorder keeps the requests that reach the provider behind it.
type recorder struct {
	Provider
	requests []Request
}

func (r *recorder) Complete(ctx context.Context, q Request) (json.RawMessage, error) {
	r.requests = append(r.requests, q)
	return r.Provider.Complete(ctx, q)
}

func wantGood(a answer) error {
	if a.Say != "good" {
		return errors.New("say must be good, not " + a.Say)
	}
	return nil
}

func TestAskFirstAnswer(t *testing.T) {
	p := &recorder{Provider: newFake(t, `[{"say":"good"}]`)}
	got, err := Ask(t.Context(), p, Request{Prompt: "question"}, wantGood)
	if err != nil || got.Say != "good" || len(p.requests) != 1 {
		t.Fatalf("got %+v, error %v, %d requests", got, err, len(p.requests))
	}
}

func TestAskRetriesWithReason(t *testing.T) {
	for _, tc := range []struct{ name, answers, reason string }{
		{"check refuses", `[{"say":"bad"},{"say":"good"}]`, "say must be good, not bad"},
		{"wrong form", `[{"say":7},{"say":"good"}]`, "does not have the right form"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &recorder{Provider: newFake(t, tc.answers)}
			first := Request{System: "rules", Prompt: "question", Schema: json.RawMessage(`{}`)}
			got, err := Ask(t.Context(), p, first, wantGood)
			if err != nil || got.Say != "good" {
				t.Fatalf("got %+v, error %v", got, err)
			}
			if len(p.requests) != 2 {
				t.Fatalf("%d requests, want 2", len(p.requests))
			}
			second := p.requests[1]
			if !strings.HasPrefix(second.Prompt, "question") || !strings.Contains(second.Prompt, tc.reason) {
				t.Errorf("second prompt lacks the question or the reason: %q", second.Prompt)
			}
			if second.System != "rules" || string(second.Schema) != `{}` {
				t.Errorf("rules or schema changed: %+v", second)
			}
		})
	}
}

func TestAskGivesUpAfterSecondBadAnswer(t *testing.T) {
	p := &recorder{Provider: newFake(t, `[{"say":"one"},{"say":"two"},{"say":"good"}]`)}
	got, err := Ask(t.Context(), p, Request{Prompt: "question"}, wantGood)
	if err == nil || !strings.Contains(err.Error(), "second bad answer") || !strings.Contains(err.Error(), "say must be good, not two") {
		t.Fatalf("error does not say why: %v", err)
	}
	if got != (answer{}) {
		t.Errorf("got %+v beside the error", got)
	}
	if len(p.requests) != 2 {
		t.Errorf("%d requests, want 2", len(p.requests))
	}
}

func TestAskReturnsProviderError(t *testing.T) {
	p := &recorder{Provider: newFake(t, `[]`)}
	if _, err := Ask(t.Context(), p, Request{}, wantGood); err == nil || len(p.requests) != 1 {
		t.Fatalf("error %v after %d requests, want an error after 1", err, len(p.requests))
	}
}

func TestFakeAnswersInOrderThenFails(t *testing.T) {
	f := newFake(t, `[{"say":"one"},{"say":"two"}]`)
	for _, want := range []string{`{"say":"one"}`, `{"say":"two"}`} {
		got, err := f.Complete(t.Context(), Request{})
		if err != nil || string(got) != want {
			t.Fatalf("got %s, error %v, want %s", got, err, want)
		}
	}
	if got, err := f.Complete(t.Context(), Request{}); err == nil {
		t.Fatalf("got %s, want an error", got)
	}
}
