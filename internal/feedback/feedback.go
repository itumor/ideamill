// Package feedback understands what a person says about a published product, and asks back once if it is unclear.
package feedback

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const (
	maxUnderstood = 2000 // characters
	maxQuestion   = 500  // characters
)

//go:embed prompt.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["understood", "question"], "properties": {
"understood": {"type": "string", "description": "What the person means, in one to three sentences"},
"question": {"type": "string", "description": "The one question that asks back; empty if the words are clear or if there is an answer already"}}}`

// data is what the model gets.
type data struct {
	Brief    session.Brief `json:"brief"`
	Plan     *plan.Plan    `json:"plan"`
	Ticket   string        `json:"ticket"`
	Said     string        `json:"said"`
	Question string        `json:"question"`
	Answer   string        `json:"answer"`
}

type reply struct {
	Understood string `json:"understood"`
	Question   string `json:"question"`
}

// Round runs one round about f and returns it with what the model understood. Without an answer in f the model may ask
// back, and the question is in the result. With an answer it may not ask again. The words of the person never change,
// and neither does the session.
func Round(ctx context.Context, provider llm.Provider, sess *session.Session, f session.Feedback) (session.Feedback, error) {
	answered := !blank(f.Answer)
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false) // the model gets the words as they are
	if err := enc.Encode(data{sess.Brief, sess.Plan, f.Ticket, f.Said, f.Question, f.Answer}); err != nil {
		return session.Feedback{}, fmt.Errorf("understand the feedback: encode the data for the model: %w", err)
	}
	request := llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	got, err := llm.Ask(ctx, provider, request, func(r reply) error { return check(r, answered) })
	if err != nil {
		return session.Feedback{}, fmt.Errorf("understand the feedback: %w", err)
	}
	f.Understood = strings.TrimSpace(got.Understood)
	if !answered {
		f.Question = strings.TrimSpace(got.Question)
	}
	return f, nil
}

// check returns every broken rule at once, because the model gets only one more try.
func check(r reply, answered bool) error {
	var broken []error
	if blank(r.Understood) {
		broken = append(broken, errors.New("understood is empty: say what is clear so far"))
	}
	if utf8.RuneCountInString(r.Understood) > maxUnderstood {
		broken = append(broken, fmt.Errorf("understood has more than %d characters", maxUnderstood))
	}
	if utf8.RuneCountInString(r.Question) > maxQuestion {
		broken = append(broken, fmt.Errorf("question has more than %d characters", maxQuestion))
	}
	if answered && !blank(r.Question) {
		broken = append(broken, errors.New("the person has answered already: leave question empty and say in understood what is still open"))
	}
	return errors.Join(broken...)
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }
