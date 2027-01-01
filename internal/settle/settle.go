// Package settle brings the open questions of a plan to an end: it collects them, lets the model recommend an answer for
// each, and writes the answers into the tickets. It stores nothing and knows neither the store nor the server.
package settle

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

// MaxText is how many characters an answer, a question in plain words and a reason can have. An answer stands word for
// word in a ticket.
const MaxText = 500

// improvingID starts the ID of a question that improving put into the interview.
const improvingID = "improve-"

var (
	//go:embed settle.md
	settlePrompt string

	settleSchema = json.RawMessage(`{"type": "object", "additionalProperties": false, "required": ["answers"], "properties": {
"answers": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["number", "for", "question", "answer", "reason"], "properties": {
"number": {"type": "integer", "description": "Number of the question"},
"for": {"type": "string", "enum": ["small", "person"], "description": "person if you are not sure"},
"question": {"type": "string", "description": "The question in plain words"},
"answer": {"type": "string", "description": "The recommended answer, one whole sentence"},
"reason": {"type": "string", "description": "One sentence: why this answer"}}}}}}`)
)

// Open is a question that nobody has answered. The same one in several places is one Open.
type Open struct {
	ID      string   // the same for the same words
	Text    string   // as it stands there
	Tickets []string // keys of the tickets that have it in open

	// Person means that it is for the person whatever the model says, because the interview wrote it.
	Person bool

	near        []string // keys of the tickets that improving asked about; only without Tickets
	recommended string   // by improving, if it is known
	was         string   // the answer of Ideamill that the person corrects; empty for a question that is open
}

// Proposal is the answer that the model recommends for a question.
type Proposal struct {
	Open
	Small    bool // Ideamill may settle it by itself in the mode autonomous
	Question string
	Answer   string
	Reason   string
}

// Answer is an answer that counts.
type Answer struct {
	Open
	session.Settled
}

// Collect returns each open question of the session once: those of the tickets, and those that improving added to the
// interview and to the open points of the brief.
func Collect(sess *session.Session) []Open {
	list := []Open{}
	at := map[string]int{} // ID -> index in list
	add := func(text string) *Open {
		id := idOf(text)
		i, ok := at[id]
		if !ok {
			i = len(list)
			at[id] = i
			list = append(list, Open{ID: id, Text: oneLine(text), Tickets: []string{}})
		}
		return &list[i]
	}
	if sess.Plan != nil {
		for _, t := range sess.Plan.Tickets {
			for _, text := range t.Open {
				if strings.TrimSpace(text) == "" {
					continue
				}
				if one := add(text); !slices.Contains(one.Tickets, t.Key) {
					one.Tickets = append(one.Tickets, t.Key)
				}
			}
		}
	}

	asked := askedByImproving(sess)
	for _, q := range sess.Questions {
		_, known := at[idOf(q.Text)]
		_, was := asked[idOf(q.Text)]
		ours := was && strings.HasPrefix(q.ID, improvingID) // the interview may have asked the same before
		if ours || known {
			one := add(q.Text)
			one.Person = one.Person || !ours
			one.recommended = q.Recommended
		}
	}
	for _, point := range sess.Brief.OpenPoints() {
		_, known := at[idOf(point)]
		_, was := asked[idOf(point)]
		ours := was && !ofInterview(sess, point)
		if ours || known {
			one := add(point)
			one.Person = one.Person || !ours
		}
	}
	for i := range list {
		if len(list[i].Tickets) == 0 {
			list[i].near = ticketsAt(sess, asked[list[i].ID])
		}
	}
	return list
}

// Correctable returns the question with that ID if Ideamill settled it by itself, so that the person can give another
// answer. Its tickets are those that say the present one.
func Correctable(sess *session.Session, id string) (Open, bool) {
	settled, ok := sess.Settled[id]
	if !ok || settled.By != session.ByIdeamill {
		return Open{}, false
	}
	one := Open{ID: id, Text: settled.Question, Tickets: []string{}, was: settled.Answer}
	if sess.Plan != nil {
		for _, t := range sess.Plan.Tickets {
			if saysOld(t, settled.Answer) {
				one.Tickets = append(one.Tickets, t.Key)
			}
		}
	}
	return one, true
}

// askedByImproving returns the places that improving ever asked about, by the ID of the question.
func askedByImproving(sess *session.Session) map[string][]string {
	places := map[string][]string{}
	for _, revision := range sess.Revisions {
		for _, one := range revision.Asked {
			if id := idOf(one.Text); !slices.Contains(places[id], one.Place) {
				places[id] = append(places[id], one.Place)
			}
		}
	}
	for _, list := range places {
		slices.Sort(list) // the revisions have no order
	}
	return places
}

// ofInterview reports whether a round of the interview wrote the open point. Improving also notes a question as asked
// that the interview had left open before, so what it asked does not tell this alone.
func ofInterview(sess *session.Session, point string) bool {
	for _, st := range sess.Statements {
		text, marked := strings.CutPrefix(st.Text, session.OpenPointMark)
		if marked && !st.Gone && st.Kind == session.KindRisk && st.Message != session.NoMessage && idOf(text) == idOf(point) {
			return true
		}
	}
	return false
}

// ticketsAt returns the tickets to which the places lead: their keys, or requirements and scenarios.
func ticketsAt(sess *session.Session, places []string) []string {
	keys := []string{}
	if sess.Plan == nil {
		return keys
	}
	found := map[string]bool{}
	for _, place := range places {
		found[place] = true
		for _, r := range sess.Specs[plan.Hash(*sess.Plan)].Requirements {
			for _, s := range r.Scenarios {
				if r.ID != place && s.ID != place {
					continue
				}
				for _, c := range s.Of {
					found[c.Ticket] = true
				}
			}
		}
	}
	for _, t := range sess.Plan.Tickets {
		if found[t.Key] {
			keys = append(keys, t.Key)
		}
	}
	return keys
}

// asking is what the model gets of a question.
type asking struct {
	Number      int      `json:"number"`
	Question    string   `json:"question"`
	Tickets     []string `json:"tickets"` // titles
	Recommended string   `json:"recommended,omitempty"`
}

type answered struct {
	Answers []struct {
		Number   int    `json:"number"`
		For      string `json:"for"`
		Question string `json:"question"`
		Answer   string `json:"answer"`
		Reason   string `json:"reason"`
	} `json:"answers"`
}

// Recommend asks the model once for an answer to each question. A question is small only if the model says so, if the
// interview did not write it, and if no word shows that it is for the person.
func Recommend(ctx context.Context, provider llm.Provider, sess *session.Session, open []Open) ([]Proposal, error) {
	proposals := []Proposal{}
	if len(open) == 0 {
		return proposals, nil
	}
	data := struct {
		Brief     session.Brief     `json:"brief"`
		Plan      *plan.Plan        `json:"plan"`
		Said      []string          `json:"said"`
		Settled   []session.Settled `json:"settled"`
		Questions []asking          `json:"questions"`
	}{sess.Brief, sess.Plan, []string{}, []session.Settled{}, []asking{}}
	for _, m := range sess.Messages {
		if m.Role == "person" {
			data.Said = append(data.Said, m.Text)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(sess.Settled)) {
		data.Settled = append(data.Settled, sess.Settled[id])
	}
	for i, one := range open {
		data.Questions = append(data.Questions, asking{i + 1, one.Text, titles(sess.Plan, slices.Concat(one.Tickets, one.near)), one.recommended})
	}
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return nil, fmt.Errorf("recommend answers: %w", err)
	}

	request := llm.Request{System: settlePrompt, Prompt: prompt.String(), Schema: settleSchema}
	got, err := llm.Ask(ctx, provider, request, func(a answered) error { return checkAnswers(a, len(open), data.Said) })
	if err != nil {
		return nil, fmt.Errorf("recommend answers: %w", err)
	}
	for i, one := range open {
		for _, a := range got.Answers {
			if a.Number != i+1 {
				continue
			}
			p := Proposal{Open: one, Question: oneLine(a.Question), Answer: oneLine(a.Answer), Reason: oneLine(a.Reason)}
			p.Small = a.For == "small" && !one.Person &&
				!slices.ContainsFunc([]string{one.Text, p.Question, p.Answer}, interview.ForPerson)
			proposals = append(proposals, p)
		}
	}
	return proposals, nil
}

// inside matches what means something only inside of Ideamill: numbers such as R14 and names of fields such as in_scope.
var inside = regexp.MustCompile(`\b([RSE][0-9]+(\.[0-9]+)?|[a-z]+(_[a-z]+)+)\b`)

// checkAnswers returns every broken rule at once, because the model gets only one more try.
func checkAnswers(a answered, questions int, said []string) error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }
	count := map[int]int{}
	for _, one := range a.Answers {
		count[one.Number]++
		if one.Number < 1 || one.Number > questions {
			refuse("there is no question number %d", one.Number)
		}
		for _, part := range []struct{ name, text string }{{"question", one.Question}, {"answer", one.Answer}, {"reason", one.Reason}} {
			if quality.Words(part.text) == "" {
				refuse("number %d has no %s", one.Number, part.name)
			}
			if utf8.RuneCountInString(part.text) > MaxText {
				refuse("the %s of number %d is too long: use at most %d characters", part.name, one.Number, MaxText)
			}
			for _, word := range inside.FindAllString(part.text, -1) {
				if !slices.ContainsFunc(said, func(text string) bool { return strings.Contains(text, word) }) {
					refuse("the %s of number %d has %q, which the person does not know: say it in plain words", part.name, one.Number, word)
				}
			}
		}
	}
	for n := 1; n <= questions; n++ {
		if count[n] != 1 {
			refuse("question number %d has %d answers: give exactly one", n, count[n])
		}
	}
	return errors.Join(broken...)
}

// idOf returns the same for texts that differ only in case, spaces and signs around words.
func idOf(text string) string {
	words := quality.Words(text)
	if words == "" {
		words = oneLine(text)
	}
	sum := sha256.Sum256([]byte(words))
	return hex.EncodeToString(sum[:8])
}

// titles returns the titles of the tickets with these keys.
func titles(p *plan.Plan, keys []string) []string {
	out := []string{}
	if p != nil {
		for _, t := range p.Tickets {
			if slices.Contains(keys, t.Key) {
				out = append(out, t.Title)
			}
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
