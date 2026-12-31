// Package interview leads the interview that turns an idea into a brief, one round at a time.
package interview

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

// Verdicts of a round.
const (
	VerdictAsk     = "ask"     // something important is open
	VerdictReady   = "ready"   // the brief is good enough for a plan
	VerdictSmaller = "smaller" // go on, but with less
	VerdictDrop    = "drop"    // better not
)

const (
	maxQuestions = 4

	rolePerson   = "person"
	roleIdeamill = "ideamill"

	// advisedAgainst starts the risk that a drop leaves in the brief. The session
	// keeps no verdicts, so this is also how a later round knows of the drop.
	// prompt.md names it too.
	advisedAgainst = "Advised against: "
)

// The method of the prompt is that of third_party/mattpocock-skills/grilling.md.
//
//go:embed prompt.md
var systemPrompt string

//go:embed schema.json
var answerSchema []byte

// Result is what one round adds to a session.
type Result struct {
	Messages  []session.Message  // the new ones: what the person said, then the answer
	Questions []session.Question // replace the open questions of the session
	Brief     session.Brief      // replaces the brief of the session
	Verdict   string
}

// answer is what the model returns.
type answer struct {
	Say       string     `json:"say"`
	Against   string     `json:"against"`
	Verdict   string     `json:"verdict"`
	Reason    string     `json:"reason"`
	Exists    string     `json:"exists"`
	Questions []question `json:"questions"`
	Brief     brief      `json:"brief"`
}

type question struct {
	Title       string `json:"title"`
	Text        string `json:"text"`
	Recommended string `json:"recommended"`
}

// brief is a session.Brief whose decisions carry a proof.
type brief struct {
	session.Brief
	Decisions []decision `json:"decisions"`
}

type decision struct {
	session.Decision
	Said string `json:"said"` // quote of the person
}

// Round answers text, which the person just said, and returns what is new. It neither
// changes nor stores sess: the caller appends the messages and replaces the questions
// and the brief.
//
// A drop is advice and ends nothing. It leaves a risk in the brief, and when the person
// goes on after it, no later round says drop again or loses that risk.
func Round(ctx context.Context, provider llm.Provider, sess *session.Session, text string) (*Result, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("interview round: the person said nothing")
	}
	asked := now()
	prompt, err := buildPrompt(sess, text)
	if err != nil {
		return nil, fmt.Errorf("interview round: %w", err)
	}
	request := llm.Request{System: systemPrompt, Prompt: prompt, Schema: answerSchema}
	a, err := llm.Ask(ctx, provider, request, func(a answer) error { return check(sess, text, a) })
	if err != nil {
		return nil, fmt.Errorf("interview round: %w", err)
	}

	round := 1
	for _, m := range sess.Messages {
		if m.Role == roleIdeamill {
			round++
		}
	}
	questions := make([]session.Question, 0, len(a.Questions))
	for i, q := range a.Questions {
		questions = append(questions, session.Question{
			ID:          fmt.Sprintf("r%dq%d", round, i+1),
			Title:       q.Title,
			Text:        q.Text,
			Recommended: q.Recommended,
		})
	}
	return &Result{
		Messages: []session.Message{
			{Role: rolePerson, Text: text, At: asked},
			{Role: roleIdeamill, Text: a.message(), At: now()},
		},
		Questions: questions,
		Brief:     newBrief(sess, a),
		Verdict:   a.Verdict,
	}, nil
}

// buildPrompt puts everything that people and models said into one JSON object. JSON
// quotes it, so no text can pretend to stand outside of the data.
func buildPrompt(sess *session.Session, text string) (string, error) {
	type message struct {
		Role string `json:"role"`
		Text string `json:"text"`
	}
	data := struct {
		Title         string             `json:"title"`
		Messages      []message          `json:"messages"`
		OpenQuestions []session.Question `json:"open_questions"`
		Brief         session.Brief      `json:"brief"`
		NewMessage    string             `json:"new_message"`
	}{
		Title:         sess.Title,
		Messages:      []message{},
		OpenQuestions: sess.Questions,
		Brief:         sess.Brief,
		NewMessage:    text,
	}
	for _, m := range sess.Messages {
		data.Messages = append(data.Messages, message{m.Role, m.Text})
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return "", fmt.Errorf("encode the session for the model: %w", err)
	}
	return out.String(), nil
}

// check returns every broken rule at once, because the model gets only one more try.
func check(sess *session.Session, text string, a answer) error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	if blank(a.Say) {
		refuse("say is empty")
	}
	answeredBefore := slices.ContainsFunc(sess.Messages, func(m session.Message) bool { return m.Role == roleIdeamill })
	if !answeredBefore && blank(a.Against) {
		refuse("against is empty: the first answer must name the strongest argument against the idea")
	}

	if n := len(a.Questions); n > maxQuestions {
		refuse("there are %d questions, at most %d are allowed", n, maxQuestions)
	}
	for i, q := range a.Questions {
		if blank(q.Title) || blank(q.Text) {
			refuse("question %d has no title or no text", i+1)
		}
		if blank(q.Recommended) {
			refuse("question %d has no recommended answer", i+1)
		}
	}

	switch a.Verdict {
	case VerdictAsk, VerdictSmaller:
		if len(a.Questions) == 0 {
			refuse("the verdict %s needs at least one question", a.Verdict)
		}
	case VerdictReady, VerdictDrop:
		if len(a.Questions) > 0 {
			refuse("the verdict %s must not come with questions", a.Verdict)
		}
	default:
		refuse("the verdict %q is not one of ask, ready, smaller, drop", a.Verdict)
	}
	if a.Verdict == VerdictReady {
		if blank(a.Brief.Problem) {
			refuse("the verdict is ready but brief.problem is empty")
		}
		if blank(a.Brief.Outcome) {
			refuse("the verdict is ready but brief.outcome is empty")
		}
		if len(filled(a.Brief.InScope)) == 0 {
			refuse("the verdict is ready but brief.in_scope is empty")
		}
	}
	if (a.Verdict == VerdictSmaller || a.Verdict == VerdictDrop) && blank(a.Reason) {
		refuse("the verdict %s needs a reason", a.Verdict)
	}
	if a.Verdict == VerdictDrop {
		if blank(a.Exists) {
			refuse("the verdict drop needs exists: what does the job already, or that you know of nothing")
		}
		if slices.ContainsFunc(sess.Brief.Risks, isAdvice) {
			refuse("you advised to drop the idea before and the person went on: go on with ask, smaller or ready")
		}
	}

	for i, d := range a.Brief.Decisions {
		if blank(d.What) {
			refuse("decision %d is empty", i+1)
			continue
		}
		known := slices.ContainsFunc(sess.Brief.Decisions, func(old session.Decision) bool { return old.What == d.What })
		if !known && !personSaid(sess, text, d.Said) {
			refuse("decision %d (%q) has no word-for-word quote of the person in said: quote the person, or move it to assumptions", i+1, d.What)
		}
	}
	return errors.Join(broken...)
}

// personSaid reports whether quote stands in something that the person said. Case,
// spaces and the style of quotation marks do not count.
func personSaid(sess *session.Session, text, quote string) bool {
	quote = strings.Trim(plain(quote), `"'.… `)
	if quote == "" {
		return false
	}
	if strings.Contains(plain(text), quote) {
		return true
	}
	return slices.ContainsFunc(sess.Messages, func(m session.Message) bool {
		return m.Role == rolePerson && strings.Contains(plain(m.Text), quote)
	})
}

var plainQuotes = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "„", `"`)

func plain(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(plainQuotes.Replace(s)), " "))
}

// message is what the person reads.
func (a answer) message() string {
	return strings.Join(filled([]string{a.Say, a.Against, a.Reason, a.Exists}), "\n\n")
}

// newBrief takes the brief of the answer and looks after the risk that a drop leaves.
func newBrief(sess *session.Session, a answer) session.Brief {
	b := a.Brief.Brief
	b.InScope = filled(b.InScope)
	b.OutOfScope = filled(b.OutOfScope)
	b.Constraints = filled(b.Constraints)
	b.Assumptions = filled(b.Assumptions)
	b.Terms = append([]session.Term{}, b.Terms...)
	b.Decisions = make([]session.Decision, 0, len(a.Brief.Decisions))
	for _, d := range a.Brief.Decisions {
		b.Decisions = append(b.Decisions, d.Decision)
	}

	// Only this function writes the marker, so what the model says cannot forge a drop.
	b.Risks = []string{}
	for _, old := range sess.Brief.Risks {
		if isAdvice(old) {
			b.Risks = append(b.Risks, old)
		}
	}
	if a.Verdict == VerdictDrop {
		b.Risks = append(b.Risks, advisedAgainst+strings.TrimSpace(a.Reason))
	}
	for _, risk := range filled(a.Brief.Risks) {
		if slices.Contains(b.Risks, risk) {
			continue
		}
		if risk = strings.TrimSpace(strings.TrimPrefix(risk, strings.TrimSpace(advisedAgainst))); risk != "" {
			b.Risks = append(b.Risks, risk)
		}
	}
	return b
}

func isAdvice(risk string) bool { return strings.HasPrefix(risk, advisedAgainst) }

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// filled returns the entries that are not blank, trimmed. It never returns nil,
// because the page expects a list.
func filled(list []string) []string {
	out := []string{}
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// now has no monotonic part, like the times in the session file.
func now() time.Time { return time.Now().UTC().Round(0) }
