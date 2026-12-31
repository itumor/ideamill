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
	"unicode"
	"unicode/utf8"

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

	// saidBy starts the reason of a decision when the notes tell who said it. The
	// session has no field for the name, so a later round reads it from here.
	saidBy = "Said by "

	maxName = 100 // bytes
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
	Facts     []session.Fact // replace the facts of the repo of the session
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

	Contradictions []contradiction `json:"contradictions"`
	Facts          []session.Fact  `json:"facts"`
}

type question struct {
	Title       string `json:"title"`
	Text        string `json:"text"`
	Recommended string `json:"recommended"`
}

// contradiction is two statements of which only one can be true.
type contradiction struct {
	First    string `json:"first"`    // quote of the person
	Second   string `json:"second"`   // quote of the person
	Question string `json:"question"` // title of the question that settles it
}

// brief is a session.Brief whose decisions carry a proof.
type brief struct {
	session.Brief
	Decisions []decision `json:"decisions"`
}

type decision struct {
	session.Decision
	Said string `json:"said"` // quote of the person
	Who  string `json:"who"`  // who said it, if the words of the person name somebody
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
		Facts:     newFacts(a.Facts),
	}, nil
}

// repoData is the repo as the model gets it.
type repoData struct {
	Name string `json:"name"`
	session.RepoContent
}

// repoOf returns what was read of the present repo of the session, or nil. What was
// read of another repo is never used.
func repoOf(sess *session.Session) *repoData {
	content, ok := sess.Repos[sess.Repo]
	if sess.Repo == "" || !ok {
		return nil
	}
	return &repoData{sess.Repo, content}
}

// buildPrompt puts everything that people, models and a repo said into one JSON object. JSON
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
		Repo          *repoData          `json:"repo,omitempty"`
		NewMessage    string             `json:"new_message"`
	}{
		Title:         sess.Title,
		Messages:      []message{},
		OpenQuestions: sess.Questions,
		Brief:         sess.Brief,
		Repo:          repoOf(sess),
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

	for i, c := range a.Contradictions {
		if !personSaid(sess, text, c.First) || !personSaid(sess, text, c.Second) || bare(c.First) == bare(c.Second) {
			refuse("contradiction %d needs two different word-for-word quotes of the person in first and second", i+1)
		}
		if !slices.ContainsFunc(a.Questions, func(q question) bool { return !blank(q.Title) && plain(q.Title) == plain(c.Question) }) {
			refuse("contradiction %d has no question with the title %q: ask the person which statement counts", i+1, c.Question)
		}
	}

	repo := repoOf(sess)
	for i, f := range a.Facts {
		if blank(f.What) {
			refuse("fact %d is empty", i+1)
		}
		if repo == nil || !slices.ContainsFunc(repo.Files, func(file session.RepoFile) bool { return file.Path == f.File }) {
			refuse("fact %d names the file %q, which was not read: take the path from repo.files, or leave the fact out", i+1, f.File)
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
		if !known && slices.ContainsFunc(a.Contradictions, func(c contradiction) bool { return overlap(d.Said, c.First) || overlap(d.Said, c.Second) }) {
			refuse("decision %d (%q) rests on a statement that another one contradicts: leave it out until the person has answered the question", i+1, d.What)
		}
		if who := cleanName(d.Who); who != "" && (len(who) > maxName || strings.Contains(who, ":") || !personNamed(sess, text, who)) {
			refuse("decision %d (%q) has a who that the person did not name: take the name from the notes, or leave who empty", i+1, d.What)
		}
	}
	return errors.Join(broken...)
}

// personSaid reports whether quote stands in something that the person said. Case,
// spaces and the style of quotation marks do not count.
func personSaid(sess *session.Session, text, quote string) bool {
	quote = bare(quote)
	return quote != "" && inWords(sess, text, func(words string) bool { return strings.Contains(words, quote) })
}

// personNamed is personSaid for a name, which must not be a part of another word.
func personNamed(sess *session.Session, text, name string) bool {
	return inWords(sess, text, func(words string) bool { return containsWords(words, bare(name)) })
}

// inWords reports whether found is true for a message of the person, in plain form.
func inWords(sess *session.Session, text string, found func(words string) bool) bool {
	return found(plain(text)) || slices.ContainsFunc(sess.Messages, func(m session.Message) bool {
		return m.Role == rolePerson && found(plain(m.Text))
	})
}

// overlap reports whether one quote is a part of the other.
func overlap(a, b string) bool {
	a, b = bare(a), bare(b)
	return containsWords(a, b) || containsWords(b, a)
}

// containsWords reports whether part stands in text and begins and ends with a word.
func containsWords(text, part string) bool {
	if part == "" {
		return false
	}
	inWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		at := strings.Index(text[from:], part)
		if at < 0 {
			return false
		}
		start := from + at
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[start+len(part):])
		if !inWord(before) && !inWord(after) {
			return true
		}
		_, size := utf8.DecodeRuneInString(part)
		from = start + size
	}
}

// bare is plain without the marks around a quote.
func bare(quote string) string { return strings.Trim(plain(quote), `"'.… `) }

var plainQuotes = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "„", `"`)

func plain(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(plainQuotes.Replace(s)), " "))
}

// message is what the person reads.
func (a answer) message() string {
	return strings.Join(filled([]string{a.Say, a.Against, a.Reason, a.Exists}), "\n\n")
}

// newFacts never returns nil, because the page expects a list.
func newFacts(facts []session.Fact) []session.Fact {
	out := make([]session.Fact, 0, len(facts))
	for _, f := range facts {
		out = append(out, session.Fact{What: strings.TrimSpace(f.What), File: f.File})
	}
	return out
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
		b.Decisions = append(b.Decisions, session.Decision{What: d.What, Why: reasonOf(sess, d)})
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

// reasonOf puts who said it before the reason. Only the checked name of this round or the
// stored one of an earlier round counts, not a name that the model writes into the reason.
func reasonOf(sess *session.Session, d decision) string {
	_, why := cutName(d.Why)
	who := cleanName(d.Who)
	for _, old := range sess.Brief.Decisions {
		if who == "" && old.What == d.What {
			who, _ = cutName(old.Why)
		}
	}
	switch {
	case who == "":
		return why
	case blank(why):
		return saidBy + who
	}
	return saidBy + who + ": " + why
}

// cutName splits what reasonOf has joined.
func cutName(why string) (who, rest string) {
	named, ok := strings.CutPrefix(strings.TrimSpace(why), saidBy)
	if !ok {
		return "", why
	}
	who, rest, _ = strings.Cut(named, ": ")
	return who, rest
}

// cleanName accepts "Anna:" as it stands in a transcript.
func cleanName(who string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.Join(strings.Fields(who), " "), ":"))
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
