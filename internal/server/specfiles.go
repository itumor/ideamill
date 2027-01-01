package server

import (
	"errors"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// openSpecFiles returns the OpenSpec files of the present plan, which must be there. They are
// written from its specification if it has one, with the numbers of the statements that count now. The specifications that the repo has decide what is a change of them.
func openSpecFiles(v *session.Session) ([]openspec.File, error) {
	existing := v.Code[v.Repo].Specs
	spec, ok := v.Specs[planHash(v)]
	if !ok {
		return openspec.FilesWithExisting(v.ID, v.Brief, *v.Plan, existing)
	}
	return openspec.SpecFilesWithDesignAndExisting(v.ID, v.Brief, *v.Plan, plan.Complete(*v.Plan, v.FollowSpec(spec)), v.Statements, v.Proposal, v.Checks, v.DesignCode[planHash(v)], existing)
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
