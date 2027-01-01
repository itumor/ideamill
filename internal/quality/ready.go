package quality

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
)

// Names of the mandatory checks.
const (
	MustSpecification = "specification"
	MustScore         = "score"
	MustRequirements  = "requirements"
	MustScenarios     = "scenarios"
	MustSuccess       = "success"
	MustOpen          = "open"
	MustAssumptions   = "assumptions"
	MustTrace         = "trace"
	MustPlan          = "plan"
	MustFiles         = "files"
	MustReview        = "review" // only there while it is the one check that fails, see MandatoryChecks
)

// placeInterview is where the open questions stand.
const placeInterview = "Interview"

// reviewAgain is the reason against a specification that was changed after its review.
var reviewAgain = Reason{Place: placeSpec, Text: "Review the specification again: the last review was for an older text."}

// Mandatory is one check that must pass before a factory gets a ticket. No score outweighs it.
type Mandatory struct {
	Name    string   `json:"name"`
	Text    string   `json:"text"`    // what must be so
	OK      bool     `json:"ok"`      // there is no reason against it
	Reasons []Reason `json:"reasons"` // never nil
}

// Reason is why a mandatory check fails.
type Reason struct {
	Place string `json:"place"` // like that of a Finding, or Interview
	Text  string `json:"text"`  // sentences that say what is wrong or what to do
}

// gate holds what the checks look at.
type gate struct {
	sess    *session.Session
	rubric  *Rubric
	plan    plan.Plan
	spec    plan.Spec
	reasons []Reason // of the check that runs
}

// Ready returns every reason against giving tickets of the present plan to a factory, in the order of MandatoryChecks.
// The specification is ready if there is none. The rubric has the threshold; without one nothing is ready.
// An outdated review is always a reason, and the last one.
func Ready(sess *session.Session, rubric *Rubric) []Reason {
	reasons := []Reason{}
	for _, check := range MandatoryChecks(sess, rubric) {
		if check.Name != MustReview {
			reasons = append(reasons, check.Reasons...)
		}
	}
	if sess.ReviewOutdated() {
		reasons = append(reasons, reviewAgain)
	}
	return reasons
}

// MandatoryChecks runs the checks, always in the same order. Those that judge a specification are left out if there is
// none, because the first check says so. MustReview comes last, and only if the review is outdated and no other check
// fails: what else is wrong is corrected first, and the new text needs a review anyway. The session stays as it is.
func MandatoryChecks(sess *session.Session, rubric *Rubric) []Mandatory {
	g := &gate{sess: sess, rubric: rubric}
	if sess.Plan == nil {
		g.add(placePlan, "Make a plan first: there is none.")
		return []Mandatory{{Name: MustSpecification, Text: "The plan has a specification", Reasons: g.reasons}}
	}
	g.plan = *sess.Plan
	g.spec = sess.Specs[plan.Hash(g.plan)]
	hasSpec := len(g.spec.Requirements) > 0

	checks := []Mandatory{}
	for _, one := range []struct {
		name, text string
		ofSpec     bool // it says nothing without a specification
		run        func()
	}{
		{MustSpecification, "The plan has a specification", false, g.checkSpecification},
		{MustScore, "The score reaches the threshold", true, g.checkScore},
		{MustRequirements, "Every critical requirement and every confirmed statement is specified", true, g.checkRequirements},
		{MustScenarios, "Every critical scenario has conditions, a result and a test, and is not plain", true, g.checkScenarios},
		{MustSuccess, "There are success criteria", false, g.checkSuccess},
		{MustOpen, "No question and no open point is left", false, g.checkOpen},
		{MustAssumptions, "No critical assumption is refuted or unknown", false, g.checkAssumptions},
		{MustTrace, "The trace has no other critical gap", true, g.checkTrace},
		{MustPlan, "The plan has no errors, so the order of its tickets is known", false, g.checkPlan},
		{MustFiles, "The OpenSpec files pass their check", true, g.checkFiles},
	} {
		if one.ofSpec && !hasSpec {
			continue
		}
		g.reasons = []Reason{}
		one.run()
		checks = append(checks, Mandatory{Name: one.name, Text: one.text, OK: len(g.reasons) == 0, Reasons: g.reasons})
	}
	if sess.ReviewOutdated() && !slices.ContainsFunc(checks, func(check Mandatory) bool { return !check.OK }) {
		checks = append(checks, Mandatory{Name: MustReview, Text: "The last review was for the present text", Reasons: []Reason{reviewAgain}})
	}
	return checks
}

func (g *gate) add(place, format string, args ...any) {
	if place == "" {
		place = placePlan
	}
	g.reasons = append(g.reasons, Reason{Place: place, Text: fmt.Sprintf(format, args...)})
}

func (g *gate) checkSpecification() {
	if len(g.spec.Requirements) == 0 {
		g.add(placePlan, "Write the specification, then approve and publish the plan again: the plan has none.")
	}
}

func (g *gate) checkScore() {
	if g.rubric == nil {
		g.add(placeSpec, "Correct the file that --rubric names and start Ideamill again: without it there is no score.")
		return
	}
	if report := Check(Input{Session: g.sess}, *g.rubric, reviewed(g.sess)); report.Score < report.Threshold {
		g.add(placeSpec, "Correct what costs points: the score is %d of 100, and at least %d are needed.", report.Score, report.Threshold)
	}
}

// reviewed returns the findings of the present review with what the score needs, such as the quote by which an open question
// about them is found, so that it is the score that the page shows. review.ForQuality makes the whole findings, but its package imports this one.
func reviewed(sess *session.Session) []Finding {
	present, _ := sess.PresentReview() // none has no findings
	var findings []Finding
	for _, f := range present.Findings {
		findings = append(findings, Finding{Category: f.Category, Severity: f.Severity, Place: f.Place, Evidence: `"` + f.Quote + `"`, Wrong: f.Wrong, Write: f.Write})
	}
	return findings
}

// checkRequirements counts the statements that the trace counts: what is out of scope needs no requirement.
func (g *gate) checkRequirements() {
	for _, r := range g.spec.Requirements {
		if !trace.IsCritical(g.sess, r) {
			continue
		}
		switch {
		case r.Change == plan.Removed && len(r.Scenarios) == 0:
			// It needs no text, but plan.CheckSpec and the export want the scenario: it leads to the ticket that removes it.
			g.add(r.ID, "Write a scenario for the removal of %s that names a criterion of the ticket that removes it: no ticket is known to do it.", r.ID)
		case len(r.Scenarios) == 0 || r.Change != plan.Removed && strings.TrimSpace(r.Text) == "":
			g.add(r.ID, "Write the text and the scenarios of %s: the requirement is critical and not specified.", r.ID)
		}
	}
	for _, gap := range trace.Of(g.sess).Gaps {
		if gap.Kind == trace.NotSpecified {
			g.add(strings.Join(gap.Numbers, ", "), "%s", gap.Text)
		}
	}
}

func (g *gate) checkScenarios() {
	for _, r := range g.spec.Requirements {
		if !trace.IsCritical(g.sess, r) {
			continue
		}
		for _, s := range r.Scenarios {
			var missing []string
			if !g.inheritsSteps(r, s) {
				if !filled(s.When) {
					missing = append(missing, "a condition")
				}
				if !filled(s.Then) {
					missing = append(missing, "a result")
				}
			}
			if strings.TrimSpace(s.Test) == "" {
				missing = append(missing, "a test")
			}
			if len(missing) > 0 {
				g.add(s.ID, "Complete the critical scenario %s: it does not have %s.", s.ID, strings.Join(missing, ", "))
			}
			if s.Plain {
				g.add(s.ID, "Write the critical scenario %s in words of its own: it is plain and only repeats a criterion.", s.ID)
			}
		}
	}
}

// inheritsSteps reports whether a scenario without steps stands in the repo already, with steps that stay.
func (g *gate) inheritsSteps(r plan.Requirement, s plan.Scenario) bool {
	if r.Change != plan.Modified && r.Change != plan.Renamed || filled(s.Given) || filled(s.When) || filled(s.Then) {
		return false
	}
	old, _ := openspec.Target(g.sess.Code[g.sess.Repo].Specs, r)
	return slices.ContainsFunc(old.Scenarios, func(was session.ExistingScenario) bool {
		return session.SameText(was.Name, s.Name) && (was.Text != "" || filled(was.When) && filled(was.Then))
	})
}

// checkSuccess does not take the answer that there is none: nobody could tell then whether the work is done.
func (g *gate) checkSuccess() {
	if !slices.ContainsFunc(g.sess.Proposal[session.PartSuccess], func(e session.ProposalEntry) bool {
		return strings.TrimSpace(e.Text) != "" && !session.IsNone(e.Text)
	}) {
		g.add(placeBrief, "Say in the interview how success is measured: there is no success criterion.")
	}
}

// checkOpen names a point that stands in the brief and in tickets once, at the first ticket. Of questions that ask the same
// it names the first.
func (g *gate) checkOpen() {
	named := map[string]bool{} // the first text of each group that has a reason
	again := func(text string) bool {
		group := g.sess.SameQuestionsAs(text)
		if len(group) == 0 {
			return false
		}
		was := named[group[0]]
		named[group[0]] = true
		return was
	}
	for _, q := range g.sess.Questions {
		if again(q.Text) {
			continue
		}
		g.add(placeInterview, "Answer the open question of the interview: %q.", joinedText(q.Title, q.Text))
	}
	known := map[string]bool{"": true}
	for _, t := range g.plan.Tickets {
		for _, question := range t.Open {
			if text := oneLine(question); !known[text] && !again(text) {
				known[text] = true
				g.add(t.Key, "Answer the open question of the ticket %q and take it out there: %q.", t.Key, text)
			}
		}
	}
	for _, point := range g.sess.Brief.OpenPoints() {
		if text := oneLine(point); !known[text] && !again(text) {
			known[text] = true
			g.add(placeBrief, "Decide the open point of the brief in the interview: %q.", text)
		}
	}
}

// checkAssumptions takes one that was not compared with the code as unknown. It is critical by the same rule as a check:
// if a critical requirement or a ticket of high risk rests on it. A small choice of Ideamill is nothing to confirm.
func (g *gate) checkAssumptions() {
	assumptions := g.sess.Assumptions()
	judged := session.Session{Checks: maps.Clone(g.sess.Checks)}
	if judged.Checks == nil {
		judged.Checks = map[string]session.Check{}
	}
	for _, st := range assumptions {
		if _, ok := judged.Checks[st.ID]; !ok {
			judged.Checks[st.ID] = session.Check{State: session.CheckUnknown}
		}
	}
	judged.RaiseCritical(g.plan, g.spec)
	for _, st := range assumptions {
		if g.sess.SmallChoice(st) {
			continue
		}
		check := judged.Checks[st.ID]
		switch {
		case !check.Critical || check.State == session.CheckConfirmed:
		case check.State == session.CheckRefuted:
			g.add(st.ID, "Correct the critical assumption %s, because the code refutes it: %q.", st.ID, oneLine(st.Text))
		default:
			g.add(st.ID, "Confirm or correct the critical assumption %s, because nobody knows whether it is true: %q.", st.ID, oneLine(st.Text))
		}
	}
}

// checkTrace leaves out the gaps that checkRequirements and checkScenarios name.
func (g *gate) checkTrace() {
	for _, gap := range trace.Of(g.sess).Gaps {
		if gap.Critical && gap.Kind != trace.NotSpecified && gap.Kind != trace.NotTested && !g.staysInRepo(gap) {
			g.add(strings.Join(gap.Numbers, ", "), "%s", gap.Text)
		}
	}
}

// staysInRepo reports whether the gap is only that a scenario names no criterion which stays as it stands in the repo.
// Such a one needs none. One that is new or says something else does, as when the requirements are written.
func (g *gate) staysInRepo(gap trace.Gap) bool {
	return gap.Kind == trace.WithoutSource && slices.ContainsFunc(g.spec.Requirements, func(r plan.Requirement) bool {
		return slices.ContainsFunc(g.staying(r), func(id string) bool { return slices.Contains(gap.Numbers, id) })
	})
}

// staying returns the numbers of the scenarios of a changed requirement that stand in the repo with the same name and
// steps, or that leave their steps out. The steps of one with a Text cannot be compared, so there the name decides.
// Each scenario of the repo counts for one.
func (g *gate) staying(r plan.Requirement) []string {
	if r.Change != plan.Modified && r.Change != plan.Renamed {
		return nil
	}
	old, _ := openspec.Target(g.sess.Code[g.sess.Repo].Specs, r)
	var ids []string
	used := map[int]bool{}
	for _, s := range r.Scenarios {
		for i, was := range old.Scenarios {
			if !used[i] && session.SameText(was.Name, s.Name) && (was.Text != "" || !filled(slices.Concat(s.Given, s.When, s.Then)) ||
				sameSteps(was.Given, s.Given) && sameSteps(was.When, s.When) && sameSteps(was.Then, s.Then)) {
				used[i] = true
				ids = append(ids, s.ID)
				break
			}
		}
	}
	return ids
}

// checkPlan leaves the open points to checkOpen. A blank item of the scope counts for nothing, as when a plan is made.
func (g *gate) checkPlan() {
	scope := slices.DeleteFunc(slices.Clone(g.sess.Brief.InScope), func(item string) bool { return strings.TrimSpace(item) == "" })
	for _, problem := range plan.Check(g.plan, plan.Input{InScope: scope}) {
		about := ""
		if problem.Key != "" {
			about = fmt.Sprintf(" %q", problem.Key)
		}
		g.add(problem.Key, "Correct the plan%s: %s.", about, problem.Text)
	}
}

// checkFiles makes the files that the export makes, which runs openspec.CheckSpecFilesWithExisting on them.
func (g *gate) checkFiles() {
	s := g.sess
	_, err := openspec.SpecFilesWithDesignAndExisting(s.ID, s.Brief, g.plan, plan.Complete(g.plan, g.spec), s.Statements,
		s.Proposal, s.Checks, s.DesignCode[plan.Hash(g.plan)], s.Code[s.Repo].Specs)
	var bad *openspec.SpecError
	switch {
	case err == nil:
	case errors.As(err, &bad):
		for _, problem := range bad.Problems {
			g.add(placeSpec, "Correct the specification, so that valid OpenSpec files can be made: %s.", oneLine(problem))
		}
	default:
		g.add(placeSpec, "Correct the specification, so that valid OpenSpec files can be made: %s.", oneLine(err.Error()))
	}
}

// filled reports whether one of the texts is not blank.
func filled(texts []string) bool {
	return slices.ContainsFunc(texts, func(s string) bool { return strings.TrimSpace(s) != "" })
}

// sameSteps compares the steps that are not blank. Lines and spaces do not count.
func sameSteps(a, b []string) bool {
	tidy := func(steps []string) []string {
		var out []string
		for _, step := range steps {
			if step = oneLine(step); step != "" {
				out = append(out, step)
			}
		}
		return out
	}
	return slices.Equal(tidy(a), tidy(b))
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func joinedText(title, text string) string {
	return strings.TrimPrefix(oneLine(title)+": "+oneLine(text), ": ")
}
