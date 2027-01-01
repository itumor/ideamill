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

// Modes of a session: how much Ideamill decides itself. An empty mode is guided.
const (
	modeGuided     = "guided"     // asks everything that matters
	modeAssisted   = "assisted"   // decides small things
	modeAutonomous = "autonomous" // asks nothing
)

// questionLimits is how many questions one round may ask in each mode.
var questionLimits = map[string]int{modeGuided: 4, modeAssisted: 2, modeAutonomous: 0}

// topicNone is the topic of an assumption that Ideamill may make itself.
const topicNone = "none"

// personTopics are the topics that only a person can decide. schema.json and prompt.md name them too.
var personTopics = []string{"money", "law", "personal data", "access"}

// personWords is the second net below the topic that the model names: whole words that show
// that an assumption is about one of personTopics. It is short on purpose. A word too many
// costs one question or one open point, and a missing one is left to the topic.
var personWords = []string{
	// money
	"money", "budget", "budgets", "price", "prices", "pricing", "pay", "pays", "paid", "payment", "payments",
	"cost", "costs", "fee", "fees", "invoice", "invoices", "salary", "salaries", "subscription", "subscriptions",
	"euro", "euros", "eur", "dollar", "dollars", "usd",
	"geld", "preis", "preise", "kosten", "kostet", "zahlt", "bezahlt",
	// law
	"law", "laws", "legal", "legally", "liable", "liability", "license", "licenses", "licence", "licences",
	"contract", "contracts", "copyright", "compliance", "gdpr", "tax", "taxes",
	"gesetz", "gesetze", "rechtlich", "vertrag", "lizenz", "haftung", "dsgvo",
	// personal data
	"personal data", "personal information", "privacy", "consent", "health data", "date of birth",
	"email address", "email addresses", "phone number", "phone numbers",
	"personenbezogene daten", "datenschutz", "einwilligung",
	// access
	"access", "permission", "permissions", "visible to", "may see", "who can see",
	"everyone can see", "everybody can see", "anyone can see", "anybody can see",
	"zugriff", "darf sehen", "dürfen sehen",
}

const (
	rolePerson   = "person"
	roleIdeamill = "ideamill"

	// advisedAgainst starts the risk that a drop leaves in the brief. The session
	// keeps no verdicts, so this is also how a later round knows of the drop.
	// prompt.md names it too.
	advisedAgainst = "Advised against: "

	// saidBy starts the reason of a decision when the notes tell who said it. A later
	// round reads the name from here, also in sessions without quotes.
	saidBy = "Said by "

	// whyMark stands between an assumption and its reason, which the session keeps in one text.
	whyMark = " Why: "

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
	Facts     []session.Fact        // replace the facts of the repo of the session
	Replaced  []session.Replacement // for Session.NumberStatements

	Quotes map[string]session.Quote // replace the quotes of the session

	Proposal map[string][]session.ProposalEntry // replaces the proposal of the session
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

	Reasons    []reason  `json:"reasons"`
	OpenPoints []string  `json:"open_points"` // what only a person can decide; for autonomous
	Settled    []settled `json:"settled"`

	Replaced []session.Replacement `json:"replaced"`

	Proposal map[string][]entry `json:"proposal"` // by the part; nil if the answer has none
}

// reason says why Ideamill made an assumption.
type reason struct {
	Assumption string `json:"assumption"` // as in brief.assumptions
	Why        string `json:"why"`
	Topic      string `json:"topic"` // topicNone or one of personTopics
}

// settled takes an open point of an earlier round away.
type settled struct {
	Point string `json:"point"`
	Said  string `json:"said"` // quote of the new message
}

type question struct {
	Title       string `json:"title"`
	Text        string `json:"text"`
	Recommended string `json:"recommended"`

	AsksFor []string `json:"asks_for"` // parts of the proposal
}

// contradiction is two statements of which only one can be true.
type contradiction struct {
	First    string `json:"first"`    // quote of the person
	Second   string `json:"second"`   // quote of the person
	Question string `json:"question"` // title of the question that settles it; in autonomous an open point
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
// changes nor stores sess: the caller appends the messages and replaces the questions,
// the brief and the quotes.
//
// A drop is advice and ends nothing. It leaves a risk in the brief, and when the person
// goes on after it, no later round says drop again or loses that risk.
//
// The mode of sess counts for this round only. In autonomous nothing is asked, and what only a
// person can decide is in the OpenPoints of the brief. They stay there, in every mode, until the
// person settles them.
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
		Replaced:  a.Replaced,
		Quotes:    newQuotes(sess, text, a),
		Proposal:  newProposal(sess, text, a),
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
		Mode          string             `json:"mode"`
		Title         string             `json:"title"`
		Start         *session.Start     `json:"start,omitempty"`
		Messages      []message          `json:"messages"`
		OpenQuestions []session.Question `json:"open_questions"`
		Brief         session.Brief      `json:"brief"`
		Repo          *repoData          `json:"repo,omitempty"`
		NewMessage    string             `json:"new_message"`

		Proposal map[string][]session.ProposalEntry `json:"proposal"`
		Missing  []string                           `json:"missing"`
	}{
		Mode:          modeOf(sess),
		Title:         sess.Title,
		Messages:      []message{},
		OpenQuestions: sess.Questions,
		Brief:         sess.Brief,
		Repo:          repoOf(sess),
		NewMessage:    text,
		Proposal:      newProposal(sess, text, answer{}),
		Missing:       sess.MissingProposal(),
	}
	if _, start, ok := sess.StartedFrom(); ok {
		data.Start = &start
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

// modeOf returns the mode that counts now.
func modeOf(sess *session.Session) string {
	if _, ok := questionLimits[sess.Mode]; ok {
		return sess.Mode
	}
	return modeGuided
}

// QuestionLimit returns how many questions may be open at once in the mode of the session. With 0 nothing is asked, and
// what only a person can decide becomes an open point.
func QuestionLimit(sess *session.Session) int { return questionLimits[modeOf(sess)] }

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

	mode := modeOf(sess)
	if n, limit := len(a.Questions), questionLimits[mode]; mode == modeAutonomous && n > 0 {
		refuse("there are %d questions, but the mode autonomous asks nothing: make an assumption with its reason, or write into open_points what only a person can decide", n)
	} else if n > limit {
		refuse("there are %d questions, at most %d are allowed in the mode %s", n, limit, mode)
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
		if mode == modeAutonomous {
			refuse("the verdict %s is not allowed in the mode autonomous: finish the brief and answer ready or drop", a.Verdict)
		} else if len(a.Questions) == 0 {
			refuse("the verdict %s needs at least one question", a.Verdict)
		}
	case VerdictReady, VerdictDrop:
		if len(a.Questions) > 0 {
			refuse("the verdict %s must not come with questions", a.Verdict)
		}
	default:
		refuse("the verdict %q is not one of ask, ready, smaller, drop", a.Verdict)
	}
	if a.Verdict == VerdictReady || a.Verdict == VerdictDrop && mode == modeAutonomous {
		if blank(a.Brief.Problem) {
			refuse("the verdict is %s but brief.problem is empty", a.Verdict)
		}
		if blank(a.Brief.Outcome) {
			refuse("the verdict is %s but brief.outcome is empty", a.Verdict)
		}
		if len(filled(a.Brief.InScope)) == 0 {
			refuse("the verdict is %s but brief.in_scope is empty", a.Verdict)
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
			next := "ask, smaller or ready"
			if mode == modeAutonomous {
				next = "ready"
			}
			refuse("you advised to drop the idea before and the person went on: go on with %s", next)
		}
	}

	points := openPoints(sess, a)
	for i, c := range a.Contradictions {
		if !personSaid(sess, text, c.First) || !personSaid(sess, text, c.Second) || bare(c.First) == bare(c.Second) {
			refuse("contradiction %d needs two different word-for-word quotes of the person in first and second", i+1)
		}
		if mode == modeAutonomous {
			if !hasPoint(points, c.Question) {
				refuse("contradiction %d names %q in question, which is not in open_points: write there which statement the person has to choose", i+1, c.Question)
			}
		} else if !slices.ContainsFunc(a.Questions, func(q question) bool { return !blank(q.Title) && plain(q.Title) == plain(c.Question) }) {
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
	broken = append(broken, checkConfirmed(sess, text, a)...)
	broken = append(broken, checkAssumptions(sess, a)...)
	broken = append(broken, checkOpenPoints(sess, text, a, points)...)
	broken = append(broken, checkProposal(sess, text, a)...)
	return errors.Join(broken...)
}

// checkConfirmed returns the confirmed statements that the answer drops or changes without words
// of the person that ask for it.
func checkConfirmed(sess *session.Session, text string, a answer) []error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	b := newBrief(sess, a)
	for _, st := range sess.ConfirmedStatements() {
		if b.States(st.Kind, st.Text) {
			continue
		}
		named, quoted, done := false, false, false
		for _, r := range a.Replaced {
			if !session.SameText(r.Old, st.Text) {
				continue
			}
			named = true
			if containsWords(plain(text), bare(r.Quote)) {
				quoted = true
				done = done || blank(r.New) || b.States("", r.New)
			}
		}
		switch {
		case done:
		case !named:
			refuse("the %s %q is confirmed, but it is missing or changed in the brief: write it there word for word, or name it in replaced if new_message changes it", st.Kind, st.Text)
		case !quoted:
			refuse("replaced has no word-for-word quote of new_message for the %s %q: only the person can change it, so write it into the brief word for word", st.Kind, st.Text)
		default:
			refuse("replaced has a new text for the %s %q that is not in the brief: write the same text into both, or leave new empty if the statement goes away", st.Kind, st.Text)
		}
	}
	return broken
}

// checkAssumptions returns what is wrong with the decisions that Ideamill made itself.
func checkAssumptions(sess *session.Session, a answer) []error {
	mode := modeOf(sess)
	if mode == modeGuided {
		return nil
	}
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	for i, r := range a.Reasons {
		if r.Topic != topicNone && !slices.Contains(personTopics, r.Topic) {
			refuse("reason %d has the topic %q, which is not one of %s, %s", i+1, r.Topic, topicNone, strings.Join(personTopics, ", "))
		}
	}
	for i, text := range filled(a.Brief.Assumptions) {
		_, known := knownAssumption(sess, text)
		if !known && reasonFor(a, text) == "" {
			refuse("assumption %d (%q) has no reason: add an entry to reasons with the same text in assumption and with why", i+1, text)
		}
		// An assumption of an earlier round may be from guided, which has no such rule. Only
		// autonomous can always correct it, because the number of its open points has no limit.
		if known && mode != modeAutonomous {
			continue
		}
		if !forPerson(a, text) {
			continue
		}
		if mode == modeAutonomous {
			refuse("assumption %d (%q) is about money, law, personal data or access, which only a person can decide: move it to open_points", i+1, text)
		} else {
			refuse("assumption %d (%q) is about money, law, personal data or access, which only a person can decide: leave it out and ask a question", i+1, text)
		}
	}
	return broken
}

// checkOpenPoints returns what is wrong with points, which are the open ones after this round.
func checkOpenPoints(sess *session.Session, text string, a answer, points []string) []error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }

	old := sess.Brief.OpenPoints()
	if modeOf(sess) != modeAutonomous {
		for _, p := range points {
			if !hasPoint(old, p) {
				refuse("the open point %q is new, but only the mode autonomous leaves points open: ask a question", p)
			}
		}
	} else {
		for _, risk := range filled(a.Brief.Risks) {
			if p, marked := cutMark(risk, session.OpenPointMark); marked && !hasPoint(old, p) && !hasPoint(points, p) {
				refuse("the risk %q is an open point: write it into open_points", risk)
			}
		}
	}

	for i, s := range a.Settled {
		if !hasPoint(old, s.Point) {
			refuse("settled %d names %q, which is not an open point of the brief: copy the point word for word", i+1, s.Point)
		}
		if !containsWords(plain(text), bare(s.Said)) {
			refuse("settled %d (%q) has no word-for-word quote of new_message in said: only the person can settle an open point", i+1, s.Point)
		}
		if hasPoint(a.OpenPoints, s.Point) {
			refuse("the open point %q is in settled and in open_points: it can be in one of them only", s.Point)
		}
		if slices.ContainsFunc(a.Contradictions, func(c contradiction) bool { return overlap(s.Said, c.First) || overlap(s.Said, c.Second) }) {
			refuse("settled %d (%q) rests on a statement that another one contradicts: leave the point open", i+1, s.Point)
		}
	}

	for _, p := range points {
		stands := func(text string) bool { return containsWords(plain(text), barePoint(p)) }
		if slices.ContainsFunc(a.Brief.Decisions, func(d decision) bool { return stands(d.What) }) {
			refuse("the open point %q is also a decision: leave the decision out, or name the point in settled if new_message answers it", p)
		}
		if slices.ContainsFunc(a.Brief.Assumptions, stands) {
			refuse("the open point %q is also an assumption: leave the assumption out", p)
		}
	}
	return broken
}

// openPoints returns the points that are open after this round: the old ones that nobody settled, then the new ones.
func openPoints(sess *session.Session, a answer) []string {
	points := []string{}
	for _, old := range sess.Brief.OpenPoints() {
		if !slices.ContainsFunc(a.Settled, func(s settled) bool { return samePoint(s.Point, old) }) {
			points = append(points, old)
		}
	}
	for _, p := range a.OpenPoints {
		p, _ = cutMark(strings.Join(strings.Fields(p), " "), session.OpenPointMark)
		if barePoint(p) != "" && !hasPoint(points, p) {
			points = append(points, p)
		}
	}
	return points
}

func hasPoint(points []string, point string) bool {
	return slices.ContainsFunc(points, func(p string) bool { return samePoint(p, point) })
}

func samePoint(a, b string) bool { return barePoint(a) == barePoint(b) }

// barePoint is an open point without the mark and the signs around it.
func barePoint(point string) string {
	point, _ = cutMark(point, session.OpenPointMark)
	return strings.Trim(plain(point), `"'.…?! `)
}

// cutMark takes mark away from the start of risk, however often, in any case and also without
// the space at its end. It reports whether the mark was there.
func cutMark(risk, mark string) (rest string, found bool) {
	mark = strings.TrimSpace(mark)
	rest = strings.TrimSpace(risk)
	for len(rest) >= len(mark) && strings.EqualFold(rest[:len(mark)], mark) {
		rest, found = strings.TrimSpace(rest[len(mark):]), true
	}
	return rest, found
}

// forPerson reports whether an assumption is about something that only a person can decide:
// because the model says so, or because of its words.
func forPerson(a answer, assumption string) bool {
	if slices.ContainsFunc(a.Reasons, func(r reason) bool {
		return sameAssumption(r.Assumption, assumption) && slices.Contains(personTopics, r.Topic)
	}) {
		return true
	}
	return ForPerson(withoutWhy(assumption))
}

// ForPerson reports whether the words of a text show that it is about money, law, personal data or access, which only a
// person can decide. It is a net only and cannot find everything.
func ForPerson(text string) bool {
	what := plain(text)
	return strings.ContainsAny(what, "€$£") ||
		slices.ContainsFunc(personWords, func(word string) bool { return containsWords(what, word) })
}

// reasonFor returns the reason that the answer gives for an assumption, in one line, or "".
func reasonFor(a answer, assumption string) string {
	for _, r := range a.Reasons {
		if sameAssumption(r.Assumption, assumption) && !blank(r.Why) {
			return strings.Join(strings.Fields(r.Why), " ")
		}
	}
	return ""
}

// knownAssumption returns the text that the session has for an assumption.
func knownAssumption(sess *session.Session, assumption string) (string, bool) {
	for _, old := range sess.Brief.Assumptions {
		if sameAssumption(old, assumption) {
			return old, true
		}
	}
	return "", false
}

// sameAssumption compares without the reasons.
func sameAssumption(a, b string) bool { return bare(withoutWhy(a)) == bare(withoutWhy(b)) }

func withoutWhy(assumption string) string {
	what, _, _ := strings.Cut(assumption, whyMark)
	return what
}

// newAssumption returns the text for the session, with the reason. An assumption of an earlier
// round keeps the reason that it had.
func newAssumption(sess *session.Session, a answer, text string) string {
	old, known := knownAssumption(sess, text)
	if known && strings.Contains(old, whyMark) {
		return old
	}
	why := reasonFor(a, text)
	if modeOf(sess) == modeGuided || why == "" {
		return text
	}
	what := strings.TrimSpace(withoutWhy(text))
	if !strings.HasSuffix(what, ".") && !strings.HasSuffix(what, "!") && !strings.HasSuffix(what, "?") {
		what += "."
	}
	return what + whyMark + why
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

// newQuotes returns the words of the person for each decision of the answer. A decision of an
// earlier round keeps its quote, because check does not look at the one that the model gives again.
// If it has none yet, the new one counts only if the person said it. It never returns nil.
func newQuotes(sess *session.Session, text string, a answer) map[string]session.Quote {
	quotes := map[string]session.Quote{}
	for _, d := range a.Brief.Decisions {
		said := sess.Quotes[d.What].Said
		if said == "" && personSaid(sess, text, d.Said) {
			said = strings.TrimSpace(d.Said)
		}
		if said == "" {
			continue
		}
		who, _ := cutName(reasonOf(sess, d)) // the same name as in the reason
		quotes[d.What] = session.Quote{Said: said, Who: who}
	}
	return quotes
}

// newBrief takes the brief of the answer and looks after what only Go writes: the reasons of
// the assumptions, the risk that a drop leaves, and the open points.
func newBrief(sess *session.Session, a answer) session.Brief {
	b := a.Brief.Brief
	b.InScope = filled(b.InScope)
	b.OutOfScope = filled(b.OutOfScope)
	b.Constraints = filled(b.Constraints)
	b.Assumptions = filled(b.Assumptions)
	for i, text := range b.Assumptions {
		b.Assumptions[i] = newAssumption(sess, a, text)
	}
	b.Terms = append([]session.Term{}, b.Terms...)
	b.Decisions = make([]session.Decision, 0, len(a.Brief.Decisions))
	for _, d := range a.Brief.Decisions {
		b.Decisions = append(b.Decisions, session.Decision{What: d.What, Why: reasonOf(sess, d)})
	}

	// Only this function writes the two marks, so what the model says cannot forge a drop or
	// an open point.
	b.Risks = []string{}
	for _, old := range sess.Brief.Risks {
		if isAdvice(old) {
			b.Risks = append(b.Risks, old)
		}
	}
	if a.Verdict == VerdictDrop {
		b.Risks = append(b.Risks, advisedAgainst+strings.TrimSpace(a.Reason))
	}
	old, points := sess.Brief.OpenPoints(), openPoints(sess, a)
	for _, p := range points {
		b.Risks = append(b.Risks, session.OpenPointMark+p)
	}
	for _, risk := range filled(a.Brief.Risks) {
		if slices.Contains(b.Risks, risk) {
			continue
		}
		text, wasPoint := cutMarks(risk)
		if text == "" || hasPoint(points, text) || wasPoint && hasPoint(old, text) {
			continue // it is there already, or it was settled in this round
		}
		b.Risks = append(b.Risks, text)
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

// cutMarks takes both marks away from the start of a risk, in any order. It reports whether
// that of an open point was there.
func cutMarks(risk string) (rest string, wasPoint bool) {
	rest = risk
	for {
		var advice, point bool
		rest, advice = cutMark(rest, advisedAgainst)
		rest, point = cutMark(rest, session.OpenPointMark)
		wasPoint = wasPoint || point
		if !advice && !point {
			return rest, wasPoint
		}
	}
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
