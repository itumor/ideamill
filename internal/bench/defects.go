package bench

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/evidence"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// Kinds of planted defects.
const (
	RequirementRemoved       = "requirement-removed"
	CriterionChanged         = "criterion-changed"
	Contradiction            = "contradiction" // the only one that Go cannot find
	ScenarioWithoutResult    = "scenario-without-result"
	Double                   = "double"
	TicketWithoutRequirement = "ticket-without-requirement"
	WrongQuote               = "wrong-quote"
	InventedScope            = "invented-scope"
	VagueCriterion           = "vague-criterion"
	NoWayBack                = "no-way-back"
)

// reviewTimeout is for one look of the reviewer at one specification, with one more try.
const reviewTimeout = 30 * time.Minute

//go:embed specifications/*.json
var specificationFiles embed.FS

// Specification is a good specification into which defects are planted. Nothing in it is real.
type Specification struct {
	Name     string                             `json:"name"`
	Repo     string                             `json:"repo"`
	Messages []string                           `json:"messages"` // what the person said
	Brief    session.Brief                      `json:"brief"`
	Proposal map[string][]session.ProposalEntry `json:"proposal"`
	Plan     plan.Plan                          `json:"plan"`
	Spec     plan.Spec                          `json:"spec"`
	Files    map[string]string                  `json:"files"`    // the code of Repo, by path
	Evidence []session.Evidence                 `json:"evidence"` // Go gives the numbers and the lines

	// Reviews has what the reviewer answers in runs without a model: for the good specification under "good", and
	// for each planted defect under its kind. A kind of which no files can be made has no answer.
	Reviews map[string]json.RawMessage `json:"reviews"`
}

// goodReview is the key in Specification.Reviews of the specification without a defect.
const goodReview = "good"

// Specifications returns the good specifications, ordered by the names of their files.
func Specifications() ([]Specification, error) {
	paths, err := fs.Glob(specificationFiles, "specifications/*.json")
	if err != nil {
		return nil, fmt.Errorf("list the specifications: %w", err)
	}
	var specs []Specification
	for _, path := range paths {
		data, err := specificationFiles.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read the specification %s: %w", path, err)
		}
		s, err := parseSpecification(data)
		if err != nil {
			return nil, fmt.Errorf("read the specification %s: %w", path, err)
		}
		if path != "specifications/"+s.Name+".json" {
			return nil, fmt.Errorf("read the specification %s: its name is %q, but the file must have the same name", path, s.Name)
		}
		specs = append(specs, s)
	}
	return specs, nil
}

func parseSpecification(data []byte) (Specification, error) {
	var s Specification
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Specification{}, err
	}
	if !caseName.MatchString(s.Name) {
		return Specification{}, fmt.Errorf("the name %q must have small letters, digits and hyphens only", s.Name)
	}
	for kind := range s.Reviews {
		if kind != goodReview && !slices.ContainsFunc(defects, func(d defect) bool { return d.kind == kind }) {
			return Specification{}, fmt.Errorf("there is an answer for the unknown defect %q", kind)
		}
	}
	for i := range s.Evidence {
		e := &s.Evidence[i]
		at := strings.Index(s.Files[e.File], e.Quote)
		if e.Quote == "" || at < 0 {
			return Specification{}, fmt.Errorf("the quote %q does not stand in the file %q", e.Quote, e.File)
		}
		e.ID, e.Line = "E"+strconv.Itoa(i+1), strings.Count(s.Files[e.File][:at], "\n")+1
	}
	return s, nil
}

// clone returns a copy that shares nothing with s, so that a planted defect stays in it.
func (s Specification) clone() (Specification, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return Specification{}, fmt.Errorf("copy the specification %s: %w", s.Name, err)
	}
	var c Specification
	if err := json.Unmarshal(data, &c); err != nil {
		return Specification{}, fmt.Errorf("copy the specification %s: %w", s.Name, err)
	}
	return c, nil
}

// session returns the session of somebody who has just got this specification.
func (s Specification) session() *session.Session {
	hash := plan.Hash(s.Plan)
	const commit = "0000000"
	code := session.Code{Commit: commit, Files: []session.CodeFile{}, Evidence: s.Evidence}
	paths := slices.Sorted(maps.Keys(s.Files))
	for _, path := range paths {
		code.Files = append(code.Files, session.CodeFile{Path: path, Reason: "The plan touches it."})
	}
	sess := &session.Session{
		ID: s.Name, Title: s.Name, Stage: session.StagePlanned, Repo: s.Repo,
		Brief: s.Brief, Proposal: s.Proposal, Plan: &s.Plan,
		Repos:      map[string]session.RepoContent{s.Repo: {Names: paths}},
		Code:       map[string]session.Code{s.Repo: code},
		Specs:      map[string]plan.Spec{hash: s.Spec},
		DesignCode: map[string]session.DesignCode{hash: {Plan: hash, Repo: s.Repo, Commit: commit, Evidence: s.Evidence}},
	}
	for _, text := range s.Messages {
		sess.Messages = append(sess.Messages, session.Message{Role: "person", Text: text})
	}
	sess.NumberStatements(session.NoMessage, nil)
	return sess
}

// PlantDefects plants each kind of defect into each of the specifications, lets Go and then the reviewer look for it,
// and counts what they find. A finding counts only if the good specification does not have it and if it fits the
// defect. A nil provider means the recorded answers. A reviewer that gives no answer is no error: Errors says so.
// Only the end of ctx and a specification into which a defect cannot be planted stop the run.
func PlantDefects(ctx context.Context, specs []Specification, provider llm.Provider) (*Defects, error) {
	report := &Defects{Kinds: []Defect{}, Specifications: []GoodSpecification{}, Errors: []string{}}
	for _, d := range defects {
		report.Kinds = append(report.Kinds, Defect{Kind: d.kind, Missed: []string{}})
	}
	rubric, err := quality.Load("")
	if err != nil {
		return nil, fmt.Errorf("plant defects: %w", err)
	}
	for _, s := range specs {
		good := GoodSpecification{Name: s.Name}
		byGo, err := findByGo(ctx, s, rubric)
		if err != nil {
			return nil, fmt.Errorf("check the good specification %s: %w", s.Name, err)
		}
		reviewed, _, reviewErr := lookAt(ctx, s, goodReview, provider)
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("review the good specification %s: %w", s.Name, err)
		}
		if reviewErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", s.Name, reviewErr))
		} else {
			count := len(byGo) + len(reviewed)
			good.FalseFindings = &count
		}
		report.Specifications = append(report.Specifications, good)

		for i, d := range defects {
			bad, err := s.clone()
			if err != nil {
				return nil, fmt.Errorf("plant the defect %s: %w", d.kind, err)
			}
			mark, err := d.plant(&bad)
			if err != nil {
				return nil, fmt.Errorf("plant the defect %s into %s: %w", d.kind, s.Name, err)
			}
			count := &report.Kinds[i]
			count.Planted++
			found, err := findByGo(ctx, bad, rubric)
			if err != nil {
				return nil, fmt.Errorf("check %s with the defect %s: %w", s.Name, d.kind, err)
			}
			seen := slices.ContainsFunc(found, func(f goFinding) bool { return !slices.Contains(byGo, f) && mark.fitsGo(f) })
			if seen {
				count.FoundByGo++
			}
			if reviewErr != nil { // nobody can tell which findings are new
				count.NotReviewed++
				continue
			}
			answer, possible, err := lookAt(ctx, bad, d.kind, provider)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, fmt.Errorf("review %s with the defect %s: %w", s.Name, d.kind, ctxErr)
			}
			if err != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s with the defect %s: %v", s.Name, d.kind, err))
				count.NotReviewed++
				continue
			}
			if !possible {
				count.NotReviewed++
			} else {
				if count.FoundByReviewer == nil {
					count.FoundByReviewer = new(int)
				}
				if slices.ContainsFunc(answer, func(f session.ReviewFinding) bool { return !repeated(f, reviewed) && mark.fitsReview(f) }) {
					*count.FoundByReviewer++
					seen = true
				}
			}
			if !seen {
				count.Missed = append(count.Missed, s.Name)
			}
		}
	}
	return report, nil
}

// goFinding is what one of the checks in Go says.
type goFinding struct {
	place string // one or more, with ", " between them
	text  string
}

// findByGo runs the checks that Ideamill has without a model.
func findByGo(ctx context.Context, s Specification, rubric quality.Rubric) ([]goFinding, error) {
	sess := s.session()
	var found []goFinding
	for _, f := range quality.Check(quality.Input{Session: sess}, rubric, nil).Findings {
		found = append(found, goFinding{f.Place, strings.Join([]string{f.Evidence, f.Wrong, f.Write}, "\n")})
	}
	for _, p := range plan.Check(s.Plan, plan.Input{InScope: s.Brief.InScope, OpenPoints: s.Brief.OpenPoints()}) {
		found = append(found, goFinding{p.Key, p.Text})
	}
	wrong, err := checkQuotes(ctx, s, sess)
	if err != nil {
		return nil, err
	}
	return append(found, wrong...), nil
}

// checkQuotes reads the code as Ideamill does, with a model that answers the evidence of the specification and does not
// correct it when it is refused.
func checkQuotes(ctx context.Context, s Specification, sess *session.Session) ([]goFinding, error) {
	type found struct {
		Evidence []session.Evidence `json:"evidence"`
	}
	files, err := json.Marshal(struct {
		Files []session.CodeFile `json:"files"`
	}{sess.Code[s.Repo].Files})
	if err != nil {
		return nil, fmt.Errorf("encode the files: %w", err)
	}
	quotes, err := json.Marshal(found{s.Evidence})
	if err != nil {
		return nil, fmt.Errorf("encode the evidence: %w", err)
	}
	model := &recorded{answers: []json.RawMessage{files, quotes, quotes}}
	if _, err = evidence.Collect(ctx, model, repoFiles(s.Files), sess, false); err == nil {
		return nil, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return []goFinding{{placeEvidence, err.Error()}}, nil
}

const placeEvidence = "Evidence"

// repoFiles is a public repo that has only these files.
type repoFiles map[string]string

func (r repoFiles) ReadCode(_ context.Context, _ string, paths []string, _ bool) (github.CodeRead, error) {
	read := github.CodeRead{Commit: "0000000"}
	for _, path := range paths {
		if text, ok := r[path]; ok {
			read.Files = append(read.Files, session.RepoFile{Path: path, Text: text})
		}
	}
	return read, nil
}

// lookAt asks the reviewer about the specification. It gets no findings of Go, or those that repeat one of them would
// be dropped and the reviewer would seem to miss what Go finds too. possible is false if the specification cannot
// become files, so that no reviewer ever sees it.
func lookAt(ctx context.Context, s Specification, answer string, provider llm.Provider) (findings []session.ReviewFinding, possible bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	var answers *recorded
	if provider == nil {
		answers = &recorded{}
		if one, ok := s.Reviews[answer]; ok {
			answers.answers = []json.RawMessage{one}
		}
		provider = answers
	}
	findings, err = review.Review(ctx, provider, s.session(), nil)
	var bad *openspec.SpecError
	possible = !errors.As(err, &bad) && !errors.Is(err, openspec.ErrNoRequirement)
	if !possible {
		err = nil
	}
	if err == nil && answers != nil && len(answers.answers) > 0 {
		err = errors.New("the recorded answer is left over: it does not belong to the question any more")
	}
	return findings, possible, err
}

// repeated reports whether the reviewer said the same about the good specification. Only the place and the quotes
// count, because a model words the rest anew each time.
func repeated(f session.ReviewFinding, good []session.ReviewFinding) bool {
	return slices.ContainsFunc(good, func(g session.ReviewFinding) bool {
		return g.Place == f.Place && textOf(g.Quote) == textOf(f.Quote) && textOf(g.Against) == textOf(f.Against)
	})
}

// mark says how a finding looks that is about a planted defect.
type mark struct {
	goPlaces []string // Go names one of these places
	goWords  []string // and says one of these texts

	places []string // the reviewer names one of these places
	about  []string // and one of these words, if there are some
	quotes []string // or quotes one of these texts

	// sides has the texts of the two requirements of a contradiction or a double. Then the reviewer has to quote both
	// requirements, and nothing else counts. Texts that both have word for word are in twice.
	sides [2][]string
	twice twice
}

func (m mark) fitsGo(f goFinding) bool {
	return slices.ContainsFunc(strings.Split(f.place, ", "), func(place string) bool { return slices.Contains(m.goPlaces, place) }) &&
		slices.ContainsFunc(m.goWords, func(words string) bool { return strings.Contains(f.text, words) })
}

func (m mark) fitsReview(f session.ReviewFinding) bool {
	if len(m.sides[0]) > 0 {
		return quotesOnly(f.Quote, m.sides[0], m.sides[1]) && quotesOnly(f.Against, m.sides[1], m.sides[0]) ||
			quotesOnly(f.Quote, m.sides[1], m.sides[0]) && quotesOnly(f.Against, m.sides[0], m.sides[1]) ||
			m.twice.quotedBy(f.Quote, f.Against)
	}
	says := textOf(f.Wrong, f.Write)
	if slices.Contains(m.places, f.Place) &&
		(len(m.about) == 0 || slices.ContainsFunc(m.about, func(word string) bool { return says.has([]string{word}) })) {
		return true
	}
	return quotes(f.Quote, m.quotes) || quotes(f.Against, m.quotes)
}

// quotes reports whether the quote is a part of one of the texts, or has one of them whole.
func quotes(quote string, texts []string) bool {
	q := string(textOf(quote))
	return strings.TrimSpace(q) != "" && slices.ContainsFunc(texts, func(text string) bool {
		t := string(textOf(text))
		return strings.TrimSpace(t) != "" && (strings.Contains(t, q) || strings.Contains(q, t))
	})
}

// quotesOnly reports whether the quote is from a requirement with the texts own and not from the one with the texts other.
// A text of one can stand inside a longer text of the other: then only the shorter one alone counts as quoted from own,
// and a mere part that both have tells nothing.
func quotesOnly(quote string, own, other []string) bool {
	q := string(textOf(quote))
	if strings.TrimSpace(q) == "" {
		return false
	}
	return slices.ContainsFunc(own, func(text string) bool {
		t := string(textOf(text))
		if strings.TrimSpace(t) == "" {
			return false
		}
		rest := q
		for _, o := range other {
			if longer := string(textOf(o)); strings.Contains(longer, t) {
				rest = strings.ReplaceAll(rest, longer, " ")
			}
		}
		return strings.Contains(rest, t) || strings.Contains(t, q) && !standsIn(q, other)
	})
}

// standsIn reports whether q, which textOf made, is a part of one of the texts.
func standsIn(q string, texts []string) bool {
	return slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(string(textOf(text)), q) })
}

// twice has the texts that a requirement and its double share.
type twice struct {
	texts     []string
	elsewhere []string // what the rest of the specification says
}

// quotedBy reports whether both quotes are of the same shared text. Two different texts can come from one of the two
// requirements alone, and words that also stand elsewhere do not show which requirement is meant.
func (w twice) quotedBy(quote, against string) bool {
	a, b := string(textOf(quote)), string(textOf(against))
	for i, text := range w.texts {
		t := string(textOf(text))
		others := slices.Concat(w.texts[:i], w.texts[i+1:], w.elsewhere)
		about := func(q string) bool {
			if strings.TrimSpace(q) == "" {
				return false
			}
			return strings.Contains(q, t) || strings.Contains(t, q) && !standsIn(q, others)
		}
		if strings.TrimSpace(t) != "" && !standsIn(t, others) && about(a) && about(b) {
			return true
		}
	}
	return false
}

// defect plants one kind of defect. plant changes the specification and says how to know a finding about it.
type defect struct {
	kind  string
	plant func(*Specification) (mark, error)
}

// defects has every kind, in the order of the report.
var defects = []defect{
	{RequirementRemoved, removeRequirement},
	{CriterionChanged, changeCriterion},
	{Contradiction, contradict},
	{ScenarioWithoutResult, removeResult},
	{Double, doubleRequirement},
	{TicketWithoutRequirement, addTicket},
	{WrongQuote, falsifyQuote},
	{InventedScope, inventScope},
	{VagueCriterion, blurCriterion},
	{NoWayBack, removeWayBack},
}

// removeRequirement takes out the last requirement that alone carries something that the person confirmed.
func removeRequirement(s *Specification) (mark, error) {
	confirmed := map[int]session.Statement{}
	for _, st := range s.session().ConfirmedStatements() {
		if n, err := strconv.Atoi(strings.TrimPrefix(st.ID, "S")); err == nil {
			confirmed[n] = st
		}
	}
	all := s.Spec.Requirements
	for i, r := range slices.Backward(all) {
		var m mark
		for _, n := range r.From {
			shared := slices.ContainsFunc(all, func(other plan.Requirement) bool { return other.ID != r.ID && slices.Contains(other.From, n) })
			if st, ok := confirmed[n]; ok && !shared {
				m.places = append(m.places, st.ID)
				m.quotes = append(m.quotes, st.Text)
			}
		}
		if len(m.places) == 0 {
			continue
		}
		m.goPlaces, m.goWords = m.places, m.quotes
		s.Spec.Requirements = slices.Delete(all, i, i+1)
		return m, nil
	}
	return mark{}, errors.New("no requirement alone carries a confirmed statement")
}

var number = regexp.MustCompile(`[0-9]+`)

// changeCriterion counts a number in a criterion of a ticket up, but not in the scenario that carries it.
func changeCriterion(s *Specification) (mark, error) {
	for _, r := range s.Spec.Requirements {
		for _, scenario := range r.Scenarios {
			for _, c := range scenario.Of {
				at := number.FindStringIndex(c.Text)
				if at == nil {
					continue
				}
				n, err := strconv.Atoi(c.Text[at[0]:at[1]])
				if err != nil {
					continue
				}
				changed := c.Text[:at[0]] + strconv.Itoa(n+1) + c.Text[at[1]:]
				if !s.replaceCriterion(c, changed) {
					continue
				}
				return mark{
					goPlaces: []string{scenario.ID}, goWords: []string{c.Text},
					// Go writes a plain requirement with the next number for the changed criterion.
					places: []string{r.ID, scenario.ID, "R" + strconv.Itoa(s.Spec.Last+1)}, quotes: []string{c.Text, changed},
				}, nil
			}
		}
	}
	return mark{}, errors.New("no scenario carries a criterion with a number")
}

// replaceCriterion changes a criterion of a ticket and reports whether it was there.
func (s *Specification) replaceCriterion(c plan.Criterion, text string) bool {
	for _, t := range s.Plan.Tickets {
		if i := slices.Index(t.Acceptance, c.Text); t.Key == c.Ticket && i >= 0 {
			t.Acceptance[i] = text
			return true
		}
	}
	return false
}

// contradict adds a requirement that forbids what the first one demands. It has a number, a source, a ticket and a test
// like every other, so nothing but its meaning is wrong.
func contradict(s *Specification) (mark, error) {
	for _, r := range s.Spec.Requirements {
		if strings.Count(r.Text, " SHALL ") != 1 || len(r.Scenarios) == 0 || len(r.Scenarios[0].Of) == 0 || len(r.Scenarios[0].Then) == 0 {
			continue
		}
		old := r.Scenarios[0]
		i := slices.IndexFunc(s.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == old.Of[0].Ticket })
		if i < 0 {
			continue
		}
		then := "it does not happen that " + old.Then[0]
		criterion := plan.Criterion{Ticket: old.Of[0].Ticket, Text: "When " + strings.Join(old.When, " and ") + ", " + then + "."}
		s.Plan.Tickets[i].Acceptance = append(s.Plan.Tickets[i].Acceptance, criterion.Text)
		id := s.nextID()
		added := r
		added.ID, added.Name, added.Text = id, "Limit of: "+r.Name, strings.Replace(r.Text, " SHALL ", " SHALL NOT ", 1)
		added.Scenarios = []plan.Scenario{{
			ID: id + ".1", Name: "Limit of: " + old.Name, Given: old.Given, When: old.When, Then: []string{then},
			Of: []plan.Criterion{criterion}, Test: old.Test,
		}}
		s.Spec.Requirements = append(s.Spec.Requirements, added)
		return mark{
			goPlaces: []string{r.ID, id}, goWords: []string{"contradict"},
			sides: [2][]string{{r.Text, old.Then[0]}, {added.Text, then}},
		}, nil
	}
	return mark{}, errors.New("no requirement has one SHALL and a scenario with a result")
}

func (s *Specification) nextID() string {
	s.Spec.Last++
	return "R" + strconv.Itoa(s.Spec.Last)
}

// removeResult takes the steps THEN out of the first scenario.
func removeResult(s *Specification) (mark, error) {
	for _, r := range s.Spec.Requirements {
		if len(r.Scenarios) > 0 {
			r.Scenarios[0].Then = nil
			id := r.Scenarios[0].ID
			return mark{goPlaces: []string{id}, goWords: []string{"has no then"}, places: []string{id}}, nil
		}
	}
	return mark{}, errors.New("there is no scenario")
}

// doubleRequirement adds the first requirement again, with another name and number.
func doubleRequirement(s *Specification) (mark, error) {
	if len(s.Spec.Requirements) == 0 {
		return mark{}, errors.New("there is no requirement")
	}
	r := s.Spec.Requirements[0]
	again := r
	again.ID, again.Name = s.nextID(), r.Name+", once more"
	again.Scenarios = slices.Clone(r.Scenarios)
	for i := range again.Scenarios {
		again.Scenarios[i].ID = again.ID + "." + strconv.Itoa(i+1)
	}
	shared := twice{texts: []string{r.Text}}
	for _, one := range r.Scenarios {
		shared.texts = slices.Concat(shared.texts, one.When, one.Then)
	}
	for _, other := range s.Spec.Requirements[1:] {
		shared.elsewhere = append(shared.elsewhere, other.Name, other.Text)
		for _, one := range other.Scenarios {
			shared.elsewhere = slices.Concat(shared.elsewhere, one.Given, one.When, one.Then)
		}
	}
	for _, t := range s.Plan.Tickets {
		shared.elsewhere = slices.Concat(shared.elsewhere, []string{t.Title, t.Goal}, t.Build, t.Acceptance)
	}
	s.Spec.Requirements = append(s.Spec.Requirements, again)
	return mark{
		goPlaces: []string{again.ID}, goWords: []string{"they have the same words"},
		sides: [2][]string{{r.Name}, {again.Name}}, twice: shared,
	}, nil
}

// addTicket adds a ticket that no requirement needs. Otherwise it is complete.
func addTicket(s *Specification) (mark, error) {
	if len(s.Plan.Epics) == 0 || len(s.Brief.InScope) == 0 {
		return mark{}, errors.New("there is no epic or no scope")
	}
	t := plan.Ticket{
		Key: "colour-of-the-week", Epic: s.Plan.Epics[0].Key, Title: "Colour of the week",
		Goal:       "A person sees another colour each week.",
		Build:      []string{"List of 52 colours"},
		Acceptance: []string{"On a Monday the heading has the next of 52 colours.", "On a Tuesday the heading has the colour of the day before."},
		Tests:      []string{"Test with a fake clock on a Monday and a Tuesday"}, NotIn: []string{"Colours that a person chooses"},
		After: []string{}, Risk: "low", Open: []string{}, Covers: []string{s.Brief.InScope[0]},
	}
	s.Plan.Tickets = append(s.Plan.Tickets, t)
	return mark{
		goPlaces: []string{t.Key}, goWords: []string{"no requirement needs it"},
		places: []string{t.Key}, quotes: slices.Concat([]string{t.Title, t.Goal}, t.Build, t.Acceptance, t.Tests),
	}, nil
}

// falsifyQuote changes the quote of the first evidence, so that the file does not say it any more.
func falsifyQuote(s *Specification) (mark, error) {
	if len(s.Evidence) == 0 {
		return mark{}, errors.New("there is no evidence")
	}
	e := &s.Evidence[0]
	e.Quote = "never " + e.Quote
	if strings.Contains(s.Files[e.File], e.Quote) {
		return mark{}, fmt.Errorf("the file %s also has the changed quote", e.File)
	}
	return mark{
		goPlaces: []string{placeEvidence}, goWords: []string{"the quote does not stand word for word"},
		quotes: []string{e.Quote}, places: []string{e.File},
	}, nil
}

// inventScope lets the first ticket build something that is not in the scope of the brief.
func inventScope(s *Specification) (mark, error) {
	const item = "Newsletter for all visitors"
	if len(s.Plan.Tickets) == 0 {
		return mark{}, errors.New("there is no ticket")
	}
	t := &s.Plan.Tickets[0]
	t.Build, t.Covers = append(t.Build, item), append(t.Covers, item)
	return mark{goPlaces: []string{t.Key}, goWords: []string{item}, quotes: []string{item}}, nil
}

// blurCriterion makes the last criterion of a scenario vague, in its ticket and in the scenario.
func blurCriterion(s *Specification) (mark, error) {
	const vague = "It works well and fast."
	for _, r := range slices.Backward(s.Spec.Requirements) {
		for i := range r.Scenarios {
			one := &r.Scenarios[i]
			if len(one.Of) != 1 || !s.replaceCriterion(one.Of[0], vague) {
				continue
			}
			one.Of[0].Text, one.Then = vague, []string{"it works well and fast"}
			return mark{goPlaces: []string{one.Of[0].Ticket}, goWords: []string{vague}, places: []string{one.ID}, quotes: []string{vague}}, nil
		}
	}
	return mark{}, errors.New("no scenario carries exactly one criterion")
}

// removeWayBack takes out what the design says about the way back.
func removeWayBack(s *Specification) (mark, error) {
	if s.Spec.Design == nil || plan.DepthOf(s.Plan, s.Spec) != plan.DepthDeep {
		return mark{}, errors.New("there is no deep design, so it needs no way back")
	}
	parts := s.Spec.Design.Parts
	s.Spec.Design.Parts = slices.DeleteFunc(parts, func(p plan.DesignPart) bool { return p.Topic == plan.TopicRollback })
	if len(s.Spec.Design.Parts) == len(parts) {
		return mark{}, errors.New("the design has no part about the way back")
	}
	return mark{
		goPlaces: []string{plan.DesignKey}, goWords: []string{plan.TopicName(plan.TopicRollback)},
		places: []string{plan.DesignKey, "openspec/changes/ideamill-" + s.Name + "/design.md"},
		about:  []string{"rollback", "roll back", "way back", "undo", "go back"},
	}, nil
}
