package feedback

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// recorder notes what the fake model is asked.
type recorder struct {
	*llm.Fake
	asked []llm.Request
}

func (r *recorder) Complete(ctx context.Context, q llm.Request) (json.RawMessage, error) {
	r.asked = append(r.asked, q)
	return r.Fake.Complete(ctx, q)
}

func fake(t *testing.T, answers ...string) *recorder {
	t.Helper()
	file := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(file, []byte("["+strings.Join(answers, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := llm.NewFake(file)
	if err != nil {
		t.Fatal(err)
	}
	return &recorder{Fake: f}
}

func plants() *session.Session {
	return &session.Session{Plan: &plan.Plan{Summary: "Plants get water.", Tickets: []plan.Ticket{{Key: "send", Title: "Send the mail"}}}}
}

const (
	clearWords   = `{"understood": "The mail comes an hour late.", "question": ""}`
	unclearWords = `{"understood": "Something about the mail is wrong.", "question": "What is wrong with the mail?"}`
)

func TestClearFeedback(t *testing.T) {
	model := fake(t, clearWords)
	said := "  The mail comes <1 hour> late & that's bad.\n"
	got, err := Round(t.Context(), model, plants(), session.Feedback{Ticket: "send", Said: said})
	if err != nil {
		t.Fatal(err)
	}
	if got.Said != said || got.Ticket != "send" {
		t.Errorf("the words or the ticket changed: %+v", got)
	}
	if got.Understood != "The mail comes an hour late." || got.Question != "" {
		t.Errorf("got %+v", got)
	}
	if len(model.asked) != 1 {
		t.Fatalf("asked %d times", len(model.asked))
	}
	q := model.asked[0]
	var sent struct{ Ticket, Said string }
	if err := json.Unmarshal([]byte(q.Prompt), &sent); err != nil || sent.Said != said || sent.Ticket != "send" {
		t.Errorf("the model got %+v, %v", sent, err)
	}
	if !strings.Contains(q.Prompt, "Send the mail") {
		t.Error("the model did not get the plan")
	}
	if strings.Contains(q.System, "<1 hour>") {
		t.Error("the words of the person stand in the rules")
	}
}

func TestUnclearFeedbackAsksBackOnce(t *testing.T) {
	// The model wants to ask a second time. That is refused, and it corrects itself.
	model := fake(t, unclearWords, unclearWords, clearWords)
	asked, err := Round(t.Context(), model, plants(), session.Feedback{Said: "The mail is bad"})
	if err != nil {
		t.Fatal(err)
	}
	if asked.Question != "What is wrong with the mail?" || asked.Understood == "" || asked.Answer != "" {
		t.Errorf("first round: %+v", asked)
	}

	asked.Answer = "It is late"
	done, err := Round(t.Context(), model, plants(), asked)
	if err != nil {
		t.Fatal(err)
	}
	if done.Said != "The mail is bad" || done.Question != asked.Question || done.Answer != "It is late" {
		t.Errorf("the words or the question changed: %+v", done)
	}
	if done.Understood != "The mail comes an hour late." {
		t.Errorf("understood %q", done.Understood)
	}
	if len(model.asked) != 3 || !strings.Contains(model.asked[1].Prompt, "It is late") {
		t.Errorf("asked %d times", len(model.asked))
	}
}

func TestBadAnswers(t *testing.T) {
	long := strings.Repeat("a", maxUnderstood+1)
	for name, tc := range map[string]struct {
		bad    string
		answer string
	}{
		"nothing understood":    {bad: `{"understood": " ", "question": ""}`},
		"only a question":       {bad: `{"understood": "", "question": "What?"}`},
		"too long":              {bad: `{"understood": "` + long + `", "question": ""}`},
		"question too long":     {bad: `{"understood": "A", "question": "` + long + `"}`},
		"asks after the answer": {bad: unclearWords, answer: "It is late"},
	} {
		t.Run(name, func(t *testing.T) {
			f := session.Feedback{Said: "Bad", Answer: tc.answer}
			if got, err := Round(t.Context(), fake(t, tc.bad, clearWords), plants(), f); err != nil || got.Understood == "" {
				t.Errorf("one bad answer: %+v, %v", got, err)
			}
			if _, err := Round(t.Context(), fake(t, tc.bad, tc.bad), plants(), f); err == nil {
				t.Error("two bad answers are no error")
			}
		})
	}
}
