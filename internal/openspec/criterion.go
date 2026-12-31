package openspec

import "github.com/itumor/ideamill/internal/plan"

// split takes a criterion, in one line, apart into its condition and its result. The rule is
// that of plan.Split, so that both packages understand the same criteria.
func split(s string) (when, result string, ok bool) { return plan.Split(s) }
