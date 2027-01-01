package quality

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
)

// minTicket is the score from which on a ticket is good enough. Making the plan has the same limit.
const minTicket = 85

// Places that are no number, key or file.
const (
	placeBrief = "Brief"
	placePlan  = "Plan"
	placeSpec  = "Specification"
)

// What the server writes when the code refutes an assumption: the ID of a question, and the start of an open point. The
// number of the assumption follows. The refuted assumption is a finding already.
const (
	refutedQuestion = "check-"
	refutedPoint    = "The code refutes the assumption "
)

// finder collects the findings about one session.
type finder struct {
	sess  *session.Session
	plan  plan.Plan
	hash  string
	spec  plan.Spec
	found []Finding
	known map[string]bool // wordsOf the questions of the interview and of the open points
}

// find returns what Go can tell without a model, always in the same order. What is missing altogether is a finding too, so
// that an empty part gets no points.
func find(sess *session.Session) []Finding {
	f := &finder{sess: sess, known: map[string]bool{}}
	if sess.Plan != nil {
		f.plan, f.hash = *sess.Plan, plan.Hash(*sess.Plan)
		f.spec = sess.Specs[f.hash]
	}
	f.checkBrief()
	f.checkOpen()
	f.checkAssumptions()
	f.checkRepo()
	f.checkDesign()
	f.checkSpec()
	f.checkCriteria()
	f.checkTickets()
	f.checkTrace()
	return f.found
}

func (f *finder) add(category, severity, place, evidence, wrong, write string) {
	if strings.TrimSpace(place) == "" {
		place = placePlan
	}
	if strings.TrimSpace(evidence) == "" {
		evidence = "Nothing is written there."
	}
	f.found = append(f.found, Finding{Category: category, Severity: severity, Place: place, Evidence: evidence, Wrong: wrong, Write: write})
}

func (f *finder) checkBrief() {
	b := f.sess.Brief
	missing := func(empty bool, category, severity, field, write string) {
		if empty {
			f.add(category, severity, placeBrief, fmt.Sprintf("The part %q is empty.", field), fmt.Sprintf("The brief says nothing about %q.", field), write)
		}
	}
	blank := func(texts ...string) bool {
		return !slices.ContainsFunc(texts, func(s string) bool { return strings.TrimSpace(s) != "" })
	}
	missing(blank(b.Outcome), Intent, Blocker, "outcome", "Write how somebody sees that it worked.")
	missing(blank(b.Problem), Intent, Major, "problem", "Write what is wrong today, and for whom.")
	missing(blank(b.Users), Intent, Major, "users", "Write who uses it.")
	missing(blank(b.InScope...), Scope, Blocker, "in scope", "Write each thing that belongs to it as one item.")
	missing(blank(b.OutOfScope...), Scope, Major, "out of scope", "Write what does not belong to it.")

	parts := f.sess.MissingProposal()
	for _, part := range []struct{ name, severity, write string }{
		{session.PartNeeds, Major, "Write who needs it and what for."},
		{session.PartSuccess, Major, "Write how success is measured, with a number or a date."},
		{session.PartDepends, Minor, `Write what it depends on, or "There is none".`},
		{session.PartImpact, Minor, `Write what changes for what exists, or "There is none".`},
		{session.PartAlternatives, Minor, `Write what was decided against and why, or "There is none".`},
	} {
		missing(slices.Contains(parts, part.name), categoryOfPart(part.name), part.severity, part.name, part.write)
	}
	for _, entry := range f.sess.Proposal[session.PartSuccess] {
		if blank(entry.Text) || session.IsNone(entry.Text) {
			continue
		}
		if why := readiness.NotMeasurable(entry.Text); why != "" {
			f.add(Intent, Major, placeBrief, entry.Text, "Nobody can tell whether this success criterion is met: "+why+".", "Write a number, a date or an example with which it can be measured.")
		}
	}
}

func categoryOfPart(part string) string {
	switch part {
	case session.PartNeeds, session.PartSuccess:
		return Intent
	case session.PartAlternatives:
		return Design
	}
	return Scope
}

// checkOpen finds what nobody answered. A question of the interview or an open point can also stand in tickets, and is one
// finding all the same. Case, spaces and signs do not count, and questions of one group are one finding too.
func (f *finder) checkOpen() {
	refuted := func(id string) bool { return f.sess.Checks[id].State == session.CheckRefuted }
	// again reports whether another question of the same group was there before, and notes this one.
	again := func(text string) bool {
		words := f.wordsOf(text)
		known := f.known[words] && len(f.sess.SameQuestionsAs(text)) > 0
		f.known[words] = true
		return known
	}
	for _, q := range f.sess.Questions {
		if again(q.Text) {
			continue
		}
		if id, ours := strings.CutPrefix(q.ID, refutedQuestion); !ours || !refuted(id) {
			f.add(Intent, Major, placeBrief, q.Title+": "+q.Text, "Nobody answered this question of the interview.", "Answer it in the interview.")
			f.found[len(f.found)-1].open = true
		}
	}
	for _, point := range f.sess.Brief.OpenPoints() {
		if again(point) {
			continue
		}
		rest, ours := strings.CutPrefix(point, refutedPoint)
		if id, _, _ := strings.Cut(rest, ","); ours && refuted(id) {
			continue
		}
		f.add(Scope, Major, placeBrief, point, "Only a person can decide this open point, and nobody has.", "Decide it in the interview.")
		f.found[len(f.found)-1].open = true
	}
	seen := map[string]bool{}
	for _, t := range f.plan.Tickets {
		for _, question := range t.Open {
			if text := f.wordsOf(question); strings.TrimSpace(question) != "" && !seen[text] && !f.repeated(question) {
				seen[text] = true
				f.add(Tasks, Major, t.Key, question, "Nobody answered this question of the ticket.", "Write the answer into the ticket and take the question out.")
			}
		}
	}
}

// wordsOf returns the words of the question, or of the one that stands for its group.
func (f *finder) wordsOf(question string) string {
	if group := f.sess.SameQuestionsAs(question); len(group) > 0 {
		question = group[0]
	}
	return Words(question)
}

// repeated reports whether a question of a ticket, or another one of its group, stands in the interview or among the open
// points too.
func (f *finder) repeated(question string) bool {
	text := f.wordsOf(question)
	return text != "" && f.known[text]
}

// checkAssumptions lets each one cost points that nobody confirmed, in the category where it is used. A small choice
// of Ideamill costs none.
func (f *finder) checkAssumptions() {
	for _, st := range f.sess.Assumptions() {
		if f.sess.SmallChoice(st) {
			continue
		}
		category := f.usedIn(st)
		check, known := f.sess.Checks[st.ID]
		severity := Minor
		if check.Critical {
			severity = Major
		}
		switch {
		case !known: // it is not technical, or nobody compared it with the code
			f.add(category, Minor, st.ID, st.Text, "Nobody confirmed this assumption.", "Confirm it or correct it in the interview. If it is about the code, let Ideamill compare it with the code.")
		case check.State == session.CheckRefuted:
			severity = Major
			if check.Critical {
				severity = Blocker
			}
			evidence := st.Text
			if len(check.Evidence) > 0 {
				p := check.Evidence[0]
				evidence = fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Quote)
			}
			f.add(category, severity, st.ID, evidence, fmt.Sprintf("The code refutes the assumption %q.", st.Text), "Write what the code says, and change what rests on the assumption.")
		case check.State != session.CheckConfirmed:
			f.add(category, severity, st.ID, st.Text, "Nobody knows whether this technical assumption is true.", "Find the place in the code that confirms it, or write a decision in its place.")
		}
	}
}

// usedIn returns the category in which an assumption is used: that of the part of the proposal that it stands for, or the
// requirements if one names it. A design rests on every other one.
func (f *finder) usedIn(st session.Statement) string {
	if part, _, ok := strings.Cut(st.Text, ":"); ok && slices.Contains(session.ProposalParts(), part) {
		return categoryOfPart(part)
	}
	for _, r := range f.spec.Requirements {
		for _, n := range r.From {
			if "S"+strconv.Itoa(n) == st.ID {
				return Specification
			}
		}
	}
	return Design
}

// checkRepo looks at whether the repo was read, and at what the design says about it. Without a repo nothing is asked,
// and neither is it for one that Ideamill has just created.
func (f *finder) checkRepo() {
	repo := f.sess.Repo
	if !repoCounts(f.sess) {
		return
	}
	content, read := f.sess.Repos[repo]
	code := f.sess.Code[repo]
	if !read && code.Commit == "" {
		f.add(Repository, Blocker, repo, "The session has nothing that was read there.", "The idea names a repo that was not read.", "Let Ideamill read the repo. It cannot read a project on GitLab or in Jira.")
		f.found[len(f.found)-1].all = true
		return
	}
	if code.Commit == "" && len(content.Names) > 0 {
		f.add(Repository, Major, repo, fmt.Sprintf("The repo has %d files that are known by name only.", len(content.Names)), "The code was not read, so nothing proves what the plan says about it.", "Let Ideamill read the code. A private repo needs your yes.")
	}
}

func (f *finder) checkDesign() {
	if f.spec.Design == nil {
		f.add(Design, Blocker, plan.DesignKey, "The specification has no design.", "There is no technical design.", "Write the design, at least "+topicNames(plan.TopicsOf(plan.DepthOf(f.plan, f.spec)))+".")
		return
	}
	d := *f.spec.Design
	for _, problem := range plan.CheckDesign(f.plan, f.spec) {
		f.add(Design, Major, problem.Key, "Depth of the design: "+plan.DepthOf(f.plan, f.spec)+".", sentence(problem.Text), "Write what is missing in the design. A topic that does not apply needs a reason instead.")
	}

	// A design that rests on code is about evidence, unless there is no repo that could count.
	category, files := Repository, f.sess.Code[f.sess.Repo].Files
	if !repoCounts(f.sess) {
		category, files = Design, nil // what Ideamill wrote into a new repo needs no evidence
	}
	known := []string{}
	for _, e := range f.sess.DesignCode[f.hash].Evidence {
		known = append(known, e.ID)
	}
	for _, problem := range plan.CheckDesignEvidence(d, known) {
		f.add(category, Major, problem.Key, "Known evidence: "+orNone(strings.Join(known, ", "))+".", sentence(problem.Text), "Name evidence that exists, or take out what the design says about the code.")
	}
	unproven := func(text string, evidence []string) {
		if len(evidence) > 0 {
			return
		}
		for _, file := range files {
			if namesFile(text, file.Path) {
				f.add(category, Major, file.Path, text, "The design says something about this file without evidence.", "Name the evidence for it, or take the statement out.")
				return
			}
		}
	}
	for _, part := range d.Parts {
		if part.Topic != plan.TopicCurrentState { // CheckDesignEvidence looks at that one
			unproven(part.Text, part.Evidence)
		}
	}
	for _, one := range d.Decisions {
		unproven(one.What+": "+one.Why, one.Evidence)
	}
}

// namesFile finds the path as a word of its own: not a.go in data.go.
func namesFile(text, path string) bool {
	return regexp.MustCompile(`(^|[^\w./-])` + regexp.QuoteMeta(path) + `($|[^\w/-])`).MatchString(text)
}

// advice says what to do about a problem of plan.CheckSpec that starts with these words. A problem without an advice is a
// broken link, which the trace finds too, so it is left to the trace.
var advice = []struct{ start, write string }{
	{"the scenario names the ticket ", ""},
	{"the scenario names the criterion ", ""},
	{"the scenario has no source", ""},
	{"the requirement has no source", ""},
	{"the requirement has no scenario", ""},
	{"no scenario carries the criterion ", ""},
	{"the scenario has no when", "Write a step WHEN: what happens."},
	{"the scenario has no then", "Write a step THEN: what can be seen afterwards."},
	{"the requirement names the epic ", "Name an epic of the plan."},
	{"two requirements of the ", "Give each of them a name of its own."},
	{"the text of the requirement has neither", "Write what the system SHALL do."},
	{"the text of the requirement has ", "Write a shorter text, or two requirements."},
	{"the requirement is removed, so", "Write why it is removed and what takes its place."},
	{"the requirement is renamed, but", "Write the old name in was, and a new one in name."},
	{"the requirement has the old name ", "Take the old name out, or make it a renamed requirement."},
	{"the requirement is ", "Name the capability of the repo that has the requirement."},
	{"the change ", "Write added, modified, removed or renamed."},
}

func (f *finder) checkSpec() {
	for _, problem := range plan.CheckSpec(f.plan, f.spec) {
		if problem.Key == plan.DesignKey {
			continue // see checkDesign
		}
		write := "Give it a number of its own, such as R1, or R1.1 for a scenario."
		for _, one := range advice {
			if strings.HasPrefix(problem.Text, one.start) {
				write = one.write
				break
			}
		}
		if write != "" {
			f.add(Specification, Major, problem.Key, f.textOf(problem.Key), sentence(problem.Text), write)
		}
	}
	for _, r := range f.spec.Requirements {
		for _, s := range r.Scenarios {
			if s.Plain {
				f.add(Specification, Major, s.ID, r.Text, "The scenario is plain: it only repeats the criterion of the ticket.", "Write the requirement in words of its own, with a scenario that says when something happens and what is seen then.")
			}
		}
	}

	// It runs openspec.Check on the files, with the rules for a plan that has a specification.
	_, err := openspec.SpecFilesWithDesignAndExisting(f.sess.ID, f.sess.Brief, f.plan, plan.Complete(f.plan, f.spec), f.sess.Statements,
		f.sess.Proposal, f.sess.Checks, f.sess.DesignCode[f.hash], f.sess.Code[f.sess.Repo].Specs)
	if err != nil {
		evidence := err.Error()
		var bad *openspec.SpecError
		if errors.As(err, &bad) {
			evidence = strings.Join(bad.Problems, "; ")
		}
		f.add(Specification, Blocker, placeSpec, evidence, "No valid OpenSpec files can be made from the specification.", "Correct what the evidence names.")
	}
}

func (f *finder) checkCriteria() {
	if !slices.ContainsFunc(f.spec.Requirements, func(r plan.Requirement) bool { return len(r.Scenarios) > 0 }) {
		f.add(Acceptance, Blocker, placeSpec, "The specification has no scenario.", "Nothing says when a requirement is met.", "Write a scenario with WHEN, THEN and a test for each acceptance criterion.")
	}
	for _, t := range f.plan.Tickets {
		for _, criterion := range t.Acceptance {
			if strings.TrimSpace(criterion) == "" {
				continue
			}
			if why := readiness.Vague(criterion); why != "" {
				f.add(Acceptance, Major, t.Key, criterion, "The criterion is vague: "+why+".", "Write a number or an example that can be checked with yes or no.")
			}
		}
	}
}

// checkTickets does not count a question again that the interview or an open point has.
func (f *finder) checkTickets() {
	if len(f.plan.Tickets) == 0 {
		f.add(Tasks, Blocker, placePlan, "The plan has no ticket.", "There is nothing to build.", "Make a plan with tickets.")
	}
	for _, t := range f.plan.Tickets {
		t.Open = slices.DeleteFunc(slices.Clone(t.Open), f.repeated)
		result := readiness.Check(t, f.plan.Tickets)
		if result.Score >= minTicket {
			continue
		}
		texts := []string{}
		for _, problem := range result.Problems {
			texts = append(texts, problem.Text)
		}
		f.add(Tasks, Major, t.Key, t.Title, fmt.Sprintf("The ticket has %d of 100 points, fewer than %d.", result.Score, minTicket), sentence(strings.Join(texts, "; ")))
	}
}

// gapKinds says for each kind of gap where it counts, whether it is always major, and what is wrong. A gap of another kind
// counts in the trace.
var gapKinds = map[string]struct {
	category string
	major    bool
	wrong    string
}{
	trace.NotSpecified:  {Specification, true, "No requirement carries this statement."},
	trace.NotBuilt:      {Tasks, true, "No ticket builds this requirement."},
	trace.NotTested:     {Acceptance, false, "Nothing says how this scenario is tested."},
	trace.WithoutSource: {Trace, false, "Nothing says where this comes from."},
	trace.Unknown:       {Trace, true, "It leads to something that does not exist."},
	trace.Double:        {Specification, false, "More than one requirement says this."},
	trace.NotPublished:  {Trace, false, "The ticket has no issue."},
}

func (f *finder) checkTrace() {
	if len(f.spec.Requirements) == 0 {
		f.add(Trace, Blocker, placeSpec, "The specification has no requirement.", "Nothing leads from what was said to a ticket.", "Write requirements that name their statements.")
	}
	for _, gap := range trace.Of(f.sess).Gaps {
		kind, ok := gapKinds[gap.Kind]
		if !ok {
			kind.category, kind.wrong = Trace, "The trace is broken here."
		}
		severity := Minor
		if kind.major || gap.Critical {
			severity = Major
		}
		evidence := ""
		if len(gap.Numbers) > 0 {
			evidence = f.textOf(gap.Numbers[0])
		}
		f.add(kind.category, severity, strings.Join(gap.Numbers, ", "), evidence, kind.wrong, gap.Text)
	}
}

// textOf returns what stands at a number or a key, or "" if there is nothing.
func (f *finder) textOf(id string) string {
	if st, ok := f.sess.Statements[id]; ok {
		return st.Text
	}
	for _, r := range f.spec.Requirements {
		if r.ID == id {
			return r.Text
		}
		for _, s := range r.Scenarios {
			if s.ID == id {
				return s.Name
			}
		}
	}
	for _, t := range f.plan.Tickets {
		if t.Key == id {
			return t.Title
		}
	}
	return ""
}

func topicNames(topics []string) string {
	names := []string{}
	for _, topic := range topics {
		names = append(names, strconv.Quote(plan.TopicName(topic)))
	}
	return strings.Join(names, ", ")
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// sentence makes a sentence from a problem, which starts with a small letter and has no full stop.
func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}
