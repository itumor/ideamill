package readiness

import (
	"fmt"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
)

// CheckSized is Check with the size that the specification has for the ticket. A large ticket loses the points for what
// it builds, so it is never ready. Without a specification, or without a size in it, the result is that of Check.
func CheckSized(ticket plan.Ticket, all []plan.Ticket, spec plan.Spec) Result {
	result := Check(ticket, all)
	if spec.Sizes[ticket.Key] != plan.SizeLarge {
		return result
	}
	const part = "build"
	text := "the ticket is large, split it: " + howToSplit(spec.RequirementsOf(ticket.Key))
	if i := slices.IndexFunc(result.Problems, func(p Problem) bool { return p.Part == part }); i >= 0 {
		result.Problems[i].Text += "; " + text // its points are lost already
		return result
	}
	at := 0 // behind the goal, in the order of the parts
	for at < len(result.Problems) && result.Problems[at].Part == "goal" {
		at++
	}
	result.Problems = slices.Insert(result.Problems, at, Problem{Part: part, Lost: pointsBuild, Text: text})
	result.Score -= pointsBuild
	result.Result = resultOf(result.Score, false)
	return result
}

// howToSplit names the requirements along which a ticket comes apart.
func howToSplit(requirements []plan.Requirement) string {
	const each = "each with its own things to build, criteria and tests, and name in `after` which one comes first"
	if len(requirements) < 2 {
		return "write one ticket for each group of criteria that can be merged alone, " + each
	}
	ids := make([]string, len(requirements))
	for i, r := range requirements {
		ids[i] = r.ID
	}
	return fmt.Sprintf("write tickets for the requirements %s that can be merged alone, %s", strings.Join(ids, ", "), each)
}
