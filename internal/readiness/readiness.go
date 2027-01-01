// Package readiness says whether a ticket can be built as it is written. It counts words and shapes and asks no
// model, so the same text always gets the same answer.
package readiness

import (
	"fmt"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
)

// Results of a check, from best to worst.
const (
	Ready    = "ready"    // can be built
	Review   = "review"   // a person should look at it
	Refine   = "refine"   // some parts have to be written better
	Discover = "discover" // too much is unknown
	Back     = "back"     // start again
)

// The lowest scores of the results. Everything below fromDiscover is Back.
const (
	fromReady    = 95
	fromReview   = 85
	fromRefine   = 70
	fromDiscover = 50
)

// Points of each part. Together they are 100.
const (
	pointsGoal       = 15
	pointsBuild      = 15
	pointsAcceptance = 20
	pointsNotIn      = 10
	pointsAfter      = 10
	pointsTests      = 10
	pointsCovers     = 10
	pointsRisk       = 5
	pointsOpen       = 5
)

// A ticket with more entries is too large. Improving a specification has the same limits.
const (
	MaxBuild      = 7  // things to build
	MaxAcceptance = 10 // acceptance criteria
)

const (
	minAcceptance = 2 // plan.Check asks for as many
	minWords      = 3 // a goal or criterion with fewer words says too little
)

// Result is the answer for one ticket.
type Result struct {
	Score    int       `json:"score"`    // 0 to 100
	Result   string    `json:"result"`   // ready, review, refine, discover or back
	Problems []Problem `json:"problems"` // in the order of the parts; the lost points add up to 100 - Score
}

// Problem is one reason why a ticket lost points.
type Problem struct {
	Part string `json:"part"` // JSON name of the field of the ticket
	Lost int    `json:"lost"` // always more than 0
	Text string `json:"text"` // what is wrong and what to write
}

// Check scores the ticket. all holds the tickets of the plan; the keys in `after` are looked up there.
// Circles in `after` and items in `covers` that are not in the scope are found by plan.Check.
func Check(ticket plan.Ticket, all []plan.Ticket) Result {
	problems := []Problem{} // not nil, so that JSON has a list
	lose := func(part string, points int, format string, args ...any) {
		problems = append(problems, Problem{Part: part, Lost: points, Text: fmt.Sprintf(format, args...)})
	}

	if len(words(ticket.Goal)) == 0 {
		lose("goal", pointsGoal, "the goal is missing: write what the user can do afterwards")
	} else if len(words(ticket.Goal)) < minWords {
		lose("goal", pointsGoal, "the goal %q says too little: write a sentence about what the user can do afterwards", ticket.Goal)
	}

	if n := len(filled(ticket.Build)); n == 0 {
		lose("build", pointsBuild, "there is nothing to build: write each thing to build as one item")
	} else if n > MaxBuild {
		lose("build", pointsBuild, "too large, split it: %d things to build, write tickets with at most %d each", n, MaxBuild)
	}

	checkAcceptance(filled(ticket.Acceptance), lose)

	if len(filled(ticket.Tests)) == 0 {
		lose("tests", pointsTests, "the tests are missing: write which tests show that it works")
	}
	if len(filled(ticket.NotIn)) == 0 {
		lose("not_in", pointsNotIn, "the limits are missing: write what does not belong to this ticket")
	}

	unknown := unknownKeys(ticket.After, all)
	if len(unknown) > 0 {
		lose("after", pointsAfter, "the ticket waits for %s, not a ticket of the plan: write the key of a ticket that exists, or remove it", quoted(unknown))
	}

	switch ticket.Risk {
	case "low", "medium", "high":
	case "":
		lose("risk", pointsRisk, "the risk is missing: write low, medium or high")
	default:
		lose("risk", pointsRisk, "the risk %q is unknown: write low, medium or high", ticket.Risk)
	}

	open := filled(ticket.Open)
	if len(open) > 0 {
		lose("open", pointsOpen, "nobody answered %s: write the answer into the ticket and remove the question", quoted(open))
	}

	if len(filled(ticket.Covers)) == 0 {
		lose("covers", pointsCovers, "the link to the brief is missing: write which items of its scope this ticket covers, word for word")
	}

	score := 100
	for _, p := range problems {
		score -= p.Lost
	}
	mayBeReady := len(open) == 0 && len(unknown) == 0
	return Result{Score: score, Result: resultOf(score, mayBeReady), Problems: problems}
}

// checkAcceptance shares the points equally among the criteria. A vague one loses its share.
func checkAcceptance(criteria []string, lose func(part string, points int, format string, args ...any)) {
	const part = "acceptance"
	n := len(criteria)
	if n == 0 {
		lose(part, pointsAcceptance, "the acceptance criteria are missing: write at least %d that can be checked with yes or no", minAcceptance)
		return
	}
	if n > MaxAcceptance {
		lose(part, pointsAcceptance, "too large, split it: %d acceptance criteria, write tickets with at most %d each", n, MaxAcceptance)
		return
	}
	shares := max(n, minAcceptance)
	// share returns the points of criterion i; all shares together are exactly pointsAcceptance.
	share := func(i int) int {
		return pointsAcceptance*(i+1)/shares - pointsAcceptance*i/shares
	}
	for i, criterion := range criteria {
		if why := vague(criterion); why != "" {
			lose(part, share(i), "the criterion %q is vague (%s): write a number or an example that can be checked with yes or no", criterion, why)
		}
	}
	for i := n; i < shares; i++ {
		lose(part, share(i), "there is only %d acceptance criterion: write at least %d that can be checked with yes or no", n, minAcceptance)
	}
}

// resultOf turns the score into a result. A ticket that may not be ready is Review at most.
func resultOf(score int, mayBeReady bool) string {
	switch {
	case score >= fromReady && mayBeReady:
		return Ready
	case score >= fromReview:
		return Review
	case score >= fromRefine:
		return Refine
	case score >= fromDiscover:
		return Discover
	}
	return Back
}

// unknownKeys returns the keys that no ticket has. An empty key is never known.
func unknownKeys(keys []string, all []plan.Ticket) []string {
	known := map[string]bool{}
	for _, t := range all {
		known[t.Key] = true
	}
	var unknown []string
	for _, key := range keys {
		if key == "" || !known[key] {
			unknown = append(unknown, key)
		}
	}
	return unknown
}

// filled returns the items that are more than white space.
func filled(items []string) []string {
	var found []string
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			found = append(found, item)
		}
	}
	return found
}

func quoted(items []string) string {
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = fmt.Sprintf("%q", item)
	}
	return strings.Join(texts, ", ")
}
