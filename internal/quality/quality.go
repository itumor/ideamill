// Package quality scores a whole specification from 0 to 100: intent, scope, repo, design, requirements, acceptance,
// tickets and trace. The score is computed from findings and a rubric. No model is asked, and none gives a number.
package quality

import (
	"cmp"
	"slices"

	"github.com/itumor/ideamill/internal/session"
)

// Categories of the score.
const (
	Intent        = "intent"        // why, for whom, and how success is seen
	Scope         = "scope"         // what belongs to it, and what does not
	Repository    = "repository"    // what is said about the code rests on evidence
	Design        = "design"        // the technical design
	Specification = "specification" // the requirements
	Acceptance    = "acceptance"    // whether anybody can check them
	Tasks         = "tasks"         // the tickets
	Trace         = "trace"         // the links between statements, requirements, tickets and issues
)

// Categories returns all of them, in the order in which they are shown.
func Categories() []string {
	return []string{Intent, Scope, Repository, Design, Specification, Acceptance, Tasks, Trace}
}

// Severities of a finding. A blocker takes a whole category. What stops a release is decided by Ready, not by a severity.
const (
	Blocker = "blocker"
	Major   = "major"
	Minor   = "minor"
)

// severities has them from worst to best.
var severities = []string{Blocker, Major, Minor}

// Finding is one reason why points are lost.
type Finding struct {
	Category string `json:"category"`
	Severity string `json:"severity"`
	Place    string `json:"place"`    // a number such as S1, R1 or R1.1, the key of a ticket, a file, or the part of the specification
	Evidence string `json:"evidence"` // what stands there
	Wrong    string `json:"wrong"`    // what is wrong with it
	Write    string `json:"write"`    // what to write instead
	Lost     int    `json:"lost"`     // set by Check; 0 if the category had no points left

	// Waits is set by Check: a question about it was put to the person and is open. The question costs points, so Lost is 0.
	Waits bool `json:"waits"`

	all  bool // it takes all points of the category, whatever the rubric says
	open bool // it is an open question of the interview or an open point itself, so it never waits for one
}

// Input is what is scored.
type Input struct {
	Session *session.Session // its present plan with the specification of that plan
}

// Report is the score with its reasons.
type Report struct {
	Score      int        `json:"score"`      // 0 to 100
	Threshold  int        `json:"threshold"`  // a good specification has at least this score
	Categories []Category `json:"categories"` // in the order of Categories
	Findings   []Finding  `json:"findings"`   // the worst first; their lost points add up to 100 - Score
	Failed     []string   `json:"failed"`     // what is wrong according to each blocker
}

// Category is what one category got.
type Category struct {
	Name    string `json:"name"`
	Points  int    `json:"points"`
	Of      int    `json:"of"`      // the most that it can get
	Counted bool   `json:"counted"` // false for the repository if the idea has no repo, or one that Ideamill has just created
}

// repoCounts reports whether the session has a repo in which something can be read. One that Ideamill has just created
// holds only what Ideamill wrote, so it counts like none.
func repoCounts(sess *session.Session) bool { return sess.Repo != "" && !sess.RepoIsNew() }

// Check scores the specification. findings are further ones, beside those that Go makes from the input; their Lost and
// Waits do not count. One of an unknown category or severity costs nothing, and neither does one that waits for an answer.
// The input stays as it is.
func Check(input Input, rubric Rubric, findings []Finding) Report {
	withRepo := repoCounts(input.Session)
	all := slices.Concat(find(input.Session), findings)
	rank := func(f Finding) int {
		if i := slices.Index(severities, f.Severity); i >= 0 {
			return i
		}
		return len(severities)
	}
	slices.SortStableFunc(all, func(a, b Finding) int { return rank(a) - rank(b) })

	shares := rubric.shares(withRepo)
	left := map[string]int{}
	for name, points := range shares {
		left[name] = points
	}
	report := Report{Threshold: rubric.Threshold, Categories: []Category{}, Findings: []Finding{}, Failed: []string{}}
	asked := openAsked(input.Session)
	for _, f := range all {
		cost := rubric.Deductions[f.Severity]
		f.Lost = min(int(cost), left[f.Category])
		if f.all || cost == All {
			f.Lost = left[f.Category]
		}
		if f.Waits = f.waitsFor(asked); f.Waits {
			f.Lost = 0
		}
		if f.Lost > 0 {
			left[f.Category] -= f.Lost
		}
		if f.Severity == Blocker {
			report.Failed = append(report.Failed, f.Wrong)
		}
		report.Findings = append(report.Findings, f)
	}
	slices.SortStableFunc(report.Findings, func(a, b Finding) int {
		return cmp.Or(rank(a)-rank(b), b.Lost-a.Lost)
	})
	for _, name := range Categories() {
		report.Score += left[name]
		report.Categories = append(report.Categories, Category{
			Name: name, Points: left[name], Of: shares[name], Counted: name != Repository || withRepo,
		})
	}
	return report
}
