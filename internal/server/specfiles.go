package server

import (
	"errors"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// openSpecFiles returns the OpenSpec files of the present plan, which must be there. They are
// written from its specification if it has one.
func openSpecFiles(v *session.Session) ([]openspec.File, error) {
	spec, ok := v.Specs[planHash(v)]
	if !ok {
		return openspec.Files(v.ID, v.Brief, *v.Plan)
	}
	return openspec.SpecFilesWithDesignAndChecks(v.ID, v.Brief, *v.Plan, plan.Complete(*v.Plan, spec), v.Statements, v.Proposal, v.Checks, v.DesignCode[planHash(v)])
}

// specSentence returns the sentence for a specification that cannot become valid files, or ""
// for every other error. next is what the person does after correcting it.
func specSentence(err error, next string) string {
	var bad *openspec.SpecError
	if !errors.As(err, &bad) {
		return ""
	}
	return "Correct the requirements first, then " + next + ": " + bad.Problems[0] + "."
}
