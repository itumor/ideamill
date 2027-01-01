// Package review lets a model that does not know how a specification was made look for gaps and contradictions in it.
// Go keeps only findings that are proved by words which the model got.
package review

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

// maxFindings is how many findings one review has at most.
const maxFindings = 20

//go:embed review.md
var rules string

const schema = `{"type": "object", "additionalProperties": false, "required": ["findings"], "properties": {
"findings": {"type": "array", "description": "At most 20, the worst first", "items": {
"type": "object", "additionalProperties": false,
"required": ["category", "severity", "place", "quote", "against", "wrong", "write", "asks"], "properties": {
"category": {"type": "string", "enum": ["intent", "scope", "repository", "design", "specification", "acceptance", "tasks", "trace"]},
"severity": {"type": "string", "enum": ["blocker", "major", "minor"]},
"place": {"type": "string", "description": "One of places"},
"quote": {"type": "string", "description": "Word for word"},
"against": {"type": "string", "description": "The second quote of a contradiction, a double or a wish that was understood in another way, word for word; otherwise empty"},
"wrong": {"type": "string"},
"write": {"type": "string"},
"asks": {"type": "string", "description": "Only if the person has to decide; otherwise empty"},
"plain_title": {"type": "string", "description": "Only for a question to the person: what it is about, short and in plain words"},
"plain_answer": {"type": "string", "description": "Only for a question to the person: the recommended answer in plain words, as they could say it"}}}}}}`

var (
	// ErrNoModel means that there is no model that could review the specification.
	ErrNoModel = errors.New("there is no model")
	// ErrNoSpec means that the session has no plan, or no specification for it.
	ErrNoSpec = errors.New("the plan has no specification")
)

// question is what the model gets. It has nothing of how the specification was made: no rules of another step, no
// message of Ideamill, no score and no finding.
type question struct {
	Messages   []string    `json:"messages"` // only those of the person
	Statements []statement `json:"statements"`
	Evidence   []proof     `json:"evidence"`
	Files      []file      `json:"files"`
	Places     []string    `json:"places"`
	LeftOut    []string    `json:"left_out,omitempty"`

	NoRequirement []unneeded `json:"no_requirement,omitempty"`
	Details       []detail   `json:"details,omitempty"`
}

// unneeded is a decision that is no gap although no requirement carries it.
type unneeded struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// detail is a requirement that is no gap although it names no statement as its source.
type detail struct {
	ID        string `json:"id"`
	Statement string `json:"statement"` // what it protects
	Reason    string `json:"reason"`
}

type statement struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Confirmed bool   `json:"confirmed"`
}

// proof has no number, because the design and the present reading of the code can number the same thing differently.
type proof struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Quote string `json:"quote"`
	Says  string `json:"says"`
}

type file struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// given is a finding as the model returns it. The plain words stay out of session.ReviewFinding.
type given struct {
	session.ReviewFinding
	PlainTitle  string `json:"plain_title"`
	PlainAnswer string `json:"plain_answer"`
}

// Review is WithPlainQuestions without the plain words.
func Review(ctx context.Context, provider llm.Provider, sess *session.Session, known []quality.Finding) ([]session.ReviewFinding, error) {
	findings, _, err := WithPlainQuestions(ctx, provider, sess, known)
	return findings, err
}

// WithPlainQuestions asks the model once about the specification of the present plan of the session. known has what Go finds without a
// model; a finding that repeats one of those is dropped, and so is one without proof. It returns at most 20 findings, the
// worst first, and does not change the session. A specification that cannot become files is an *openspec.SpecError or
// openspec.ErrNoRequirement. The map has the words for the person, for Session.PlainQuestions: only of findings that have
// both a title and an answer.
func WithPlainQuestions(ctx context.Context, provider llm.Provider, sess *session.Session, known []quality.Finding) ([]session.ReviewFinding, map[string]session.PlainQuestion, error) {
	fail := func(err error) ([]session.ReviewFinding, map[string]session.PlainQuestion, error) {
		return nil, nil, fmt.Errorf("review the specification: %w", err)
	}
	if sess.Plan == nil {
		return fail(ErrNoSpec)
	}
	spec, ok := sess.Specs[plan.Hash(*sess.Plan)]
	if !ok {
		return fail(ErrNoSpec)
	}
	if provider == nil {
		return fail(ErrNoModel)
	}
	spec = sess.FollowSpec(spec)
	q, err := questionAbout(sess, spec)
	if err != nil {
		return fail(err)
	}
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(q); err != nil {
		return fail(fmt.Errorf("encode the data for the model: %w", err))
	}

	// Whatever else the model writes, such as a score, has no field here.
	type reply struct {
		Findings []given `json:"findings"`
	}
	request := llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}
	answer, err := llm.Ask(ctx, provider, request, func(r reply) error {
		if r.Findings == nil { // not the same as an empty list, which says that all is well
			return errors.New("the list findings is missing")
		}
		return nil
	})
	if err != nil {
		return fail(err)
	}
	findings, questions := []session.ReviewFinding{}, map[string]session.PlainQuestion{}
	for _, f := range filter(answer.Findings, q, spec, known) {
		findings = append(findings, f.ReviewFinding)
		if f.PlainTitle != "" && f.PlainAnswer != "" {
			questions[f.Key()] = session.PlainQuestion{Title: f.PlainTitle, Recommended: f.PlainAnswer}
		}
	}
	return findings, questions, nil
}

// questionAbout collects what the reviewer gets. What rests on the code of a private repo is left out while nobody allows
// the model to have it, as in the package design.
func questionAbout(sess *session.Session, spec plan.Spec) (question, error) {
	hash := plan.Hash(*sess.Plan)
	q := question{Messages: []string{}, Statements: []statement{}, Evidence: []proof{}, Files: []file{}}
	for _, m := range sess.Messages {
		if m.Role == "person" {
			q.Messages = append(q.Messages, m.Text)
		}
	}
	reasons := sess.WithoutRequirement(spec)
	for _, st := range sess.LiveStatements() {
		q.Statements = append(q.Statements, statement{st.ID, st.Kind, st.Text, st.Confirmed})
		if reason, ok := reasons[st.ID]; ok {
			q.NoRequirement = append(q.NoRequirement, unneeded{st.ID, reason})
		}
	}

	code, designCode := sess.Code[sess.Repo], sess.DesignCode[hash]
	spec = plan.Complete(*sess.Plan, spec)
	presentClosed := code.Private && !code.Allowed
	if closed(sess, designCode.Repo) || presentClosed && code.Commit != "" {
		// Evidence of a design can be there without the design, for example after the requirements were written again.
		if spec.Design != nil {
			q.LeftOut = append(q.LeftOut, "The technical design: it rests on code that you may not have.")
		}
		spec.Design, designCode = nil, session.DesignCode{}
	}
	checks, hidden := openProofs(sess)
	if hidden {
		q.LeftOut = append(q.LeftOut, "Places in the code that confirm or refute an assumption: you may not have that code.")
	}
	if presentClosed {
		if len(code.Evidence) > 0 {
			q.LeftOut = append(q.LeftOut, "The evidence: you may not have the code.")
		}
		// The files repeat what the repo has beside each change of it.
		all := len(spec.Requirements)
		spec.Requirements = slices.DeleteFunc(slices.Clone(spec.Requirements), func(r plan.Requirement) bool { return !r.IsNew() })
		if len(spec.Requirements) < all {
			q.LeftOut = append(q.LeftOut, "The requirements that change what the repo has: they repeat texts that you may not have.")
		}
		code = session.Code{}
	}

	careful := sess.CarefulDetails(spec) // without the requirements that were left out
	for _, r := range spec.Requirements {
		if one, ok := careful[r.ID]; ok {
			q.Details = append(q.Details, detail{r.ID, one.Statement, one.Reason})
		}
	}

	files, err := openspec.SpecFilesWithDesignAndExisting(sess.ID, sess.Brief, *sess.Plan, spec, sess.Statements, sess.Proposal, checks, designCode, code.Specs)
	if err != nil {
		return question{}, err
	}
	for _, f := range files {
		q.Files = append(q.Files, file{f.Name, f.Text})
	}

	prove := func(one proof) {
		if !slices.Contains(q.Evidence, one) {
			q.Evidence = append(q.Evidence, one)
		}
	}
	for _, e := range slices.Concat(code.Evidence, designCode.Evidence) {
		prove(proof{e.File, e.Line, e.Quote, e.Says})
	}
	for _, st := range sess.Assumptions() {
		for _, p := range checks[st.ID].Evidence {
			prove(proof{p.File, p.Line, p.Quote, p.Says})
		}
	}
	q.Places = placesOf(q, *sess.Plan, spec)
	return q, nil
}

// closed reports whether the model may not have the code of a repo on which something rests. Nobody can tell whether a repo
// without an entry in Code is private, so it counts as closed.
func closed(sess *session.Session, repo string) bool {
	if repo == "" {
		return false
	}
	code, known := sess.Code[repo]
	return !known || code.Private && !code.Allowed
}

// openProofs returns the checks of the session with only those proofs whose code the model may have, and whether one is
// missing. Each proof has a repo of its own, which need not be the present one. One that names none counts as closed.
func openProofs(sess *session.Session) (checks map[string]session.Check, hidden bool) {
	checks = map[string]session.Check{}
	for id, check := range sess.Checks {
		all := len(check.Evidence)
		check.Evidence = slices.DeleteFunc(slices.Clone(check.Evidence), func(p session.Proof) bool { return p.Repo == "" || closed(sess, p.Repo) })
		hidden = hidden || len(check.Evidence) < all
		checks[id] = check
	}
	return checks, hidden
}

// placesOf returns every place that a finding can have. The parts have the names that the findings of Go use.
func placesOf(q question, p plan.Plan, spec plan.Spec) []string {
	places := []string{"Brief", "Plan", "Specification"}
	if spec.Design != nil {
		places = append(places, plan.DesignKey)
	}
	for _, st := range q.Statements {
		places = append(places, st.ID)
	}
	for _, r := range spec.Requirements {
		places = append(places, r.ID)
		for _, s := range r.Scenarios {
			places = append(places, s.ID)
		}
	}
	for _, t := range p.Tickets {
		places = append(places, t.Key)
	}
	for _, f := range q.Files {
		places = append(places, f.Name)
	}
	for _, e := range q.Evidence {
		if !slices.Contains(places, e.File) {
			places = append(places, e.File)
		}
	}
	return places
}

// filter keeps the findings that are proved, at a place that exists, and new. The worst come first, so that the limit
// takes the small ones.
func filter(all []given, q question, spec plan.Spec, known []quality.Finding) []given {
	texts := slices.Clone(q.Messages)
	for _, st := range q.Statements {
		texts = append(texts, st.Text)
	}
	for _, one := range q.NoRequirement {
		texts = append(texts, one.Reason)
	}
	for _, one := range q.Details {
		texts = append(texts, one.Reason)
	}
	for _, e := range q.Evidence {
		texts = append(texts, e.Quote, e.Says)
	}
	for _, f := range q.Files {
		texts = append(texts, f.Text)
	}
	weighty := slices.Clone(q.Messages)
	for _, r := range spec.Requirements {
		if r.Critical {
			weighty = append(weighty, wordsOf(r)...)
			weighty = append(weighty, sectionsOf(r.ID, q.Files)...)
		}
	}

	severities := []string{quality.Blocker, quality.Major, quality.Minor}
	found := []given{}
	for _, f := range all {
		for _, text := range []*string{&f.Category, &f.Severity, &f.Place, &f.Quote, &f.Against, &f.Wrong, &f.Write, &f.Asks, &f.PlainTitle, &f.PlainAnswer} {
			*text = strings.TrimSpace(*text)
		}
		if !slices.Contains(quality.Categories(), f.Category) || !slices.Contains(severities, f.Severity) ||
			!slices.Contains(q.Places, f.Place) || f.Wrong == "" || f.Write == "" {
			continue
		}
		if !stands(f.Quote, texts) || f.Against != "" && !stands(f.Against, texts) {
			continue
		}
		if repeats(f.ReviewFinding, known, spec) || slices.ContainsFunc(found, func(other given) bool { return same(f.ReviewFinding, other.ReviewFinding) }) {
			continue
		}
		if f.Severity == quality.Blocker && !stands(f.Quote, weighty) && !stands(f.Against, weighty) {
			f.Severity = quality.Major
		}
		found = append(found, f)
	}
	slices.SortStableFunc(found, func(a, b given) int {
		return slices.Index(severities, a.Severity) - slices.Index(severities, b.Severity)
	})
	return found[:min(len(found), maxFindings)]
}

// wordsOf returns the texts of a requirement.
func wordsOf(r plan.Requirement) []string {
	texts := []string{r.Name, r.Text}
	for _, s := range r.Scenarios {
		texts = append(texts, s.Name)
		texts = slices.Concat(texts, s.Given, s.When, s.Then)
	}
	return texts
}

// sectionsOf returns what the files say below the heading of a requirement, with the heading and all signs of Markdown,
// because a quote can be copied with them.
func sectionsOf(id string, files []file) []string {
	const heading = "### Requirement: "
	sections := []string{}
	for _, f := range files {
		open, section := false, ""
		end := func() {
			if open && strings.Contains(section, "<!-- "+id+" -->") {
				sections = append(sections, section)
			}
			open, section = false, ""
		}
		for line := range strings.Lines(f.Text) {
			if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") {
				end()
				open = strings.HasPrefix(line, heading)
			}
			section += line
		}
		end()
	}
	return sections
}

// stands reports whether the quote is a part of one of the texts, word for word.
func stands(quote string, texts []string) bool {
	quote = plain(quote)
	return quote != "" && slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(plain(text), quote) })
}

// unescape takes away what the files put before signs of Markdown and HTML, so that the words of a requirement are
// the same there and in the session.
var unescape = strings.NewReplacer(`\`, "", "&lt;", "<")

// plain makes different breaks of lines equal, and escaped signs. Every other sign counts.
func plain(s string) string { return strings.Join(strings.Fields(unescape.Replace(s)), " ") }

// repeats reports whether Go has the same finding already: in the same category, at the same place and about the same
// words. If no requirement comes from a statement, Go says so about the whole of it, in whatever words the person said it.
// Go sees no contradictions, so a finding with two quotes is always new.
func repeats(f session.ReviewFinding, known []quality.Finding, spec plan.Spec) bool {
	if f.Against != "" {
		return false
	}
	missing := f.Category == quality.Specification && isStatement(f.Place) && !slices.ContainsFunc(spec.Requirements, func(r plan.Requirement) bool {
		return slices.ContainsFunc(r.From, func(n int) bool { return fmt.Sprintf("S%d", n) == f.Place })
	})
	return slices.ContainsFunc(known, func(k quality.Finding) bool {
		if k.Category != f.Category || !slices.Contains(strings.Split(k.Place, ", "), f.Place) {
			return false
		}
		return missing || stands(f.Quote, []string{k.Evidence}) || stands(k.Evidence, []string{f.Quote})
	})
}

func isStatement(place string) bool {
	digits, ok := strings.CutPrefix(place, "S")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}

// same reports whether two findings of one answer are about the same words at the same place.
func same(a, b session.ReviewFinding) bool {
	return a.Category == b.Category && a.Place == b.Place && plain(a.Quote) == plain(b.Quote) && plain(a.Against) == plain(b.Against)
}

// ForQuality returns the findings of a review in the form in which quality.Check counts them.
func ForQuality(review session.Review) []quality.Finding {
	out := []quality.Finding{}
	for _, f := range review.Findings {
		one := quality.Finding{Category: f.Category, Severity: f.Severity, Place: f.Place, Evidence: `"` + f.Quote + `"`, Wrong: f.Wrong, Write: f.Write}
		if f.Against != "" {
			one.Evidence += ` against "` + f.Against + `"`
		}
		if f.Asks != "" {
			one.Write += " Only you can decide: " + f.Asks
		}
		out = append(out, one)
	}
	return out
}
