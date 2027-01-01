package openspec

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

// draftStart begins the line of a draft in proposal.md.
const draftStart = "**DRAFT**: this specification is not ready to be built. Failed checks: "

// Draft returns the files of a plan with a specification with one more line below the title of proposal.md: that it is a
// draft, and the failed checks. existing are the specifications of the repo with which the files were made. The result has
// passed the same check as they have. Without a failed check the files stay as they are.
func Draft(files []File, failed []string, existing []session.Capability) ([]File, error) {
	if len(failed) == 0 {
		return files, nil
	}
	const title = "# Proposal\n\n"
	i := slices.IndexFunc(files, func(f File) bool {
		return strings.HasSuffix(f.Name, "/proposal.md") && strings.HasPrefix(f.Text, title)
	})
	if i < 0 {
		return nil, errors.New("mark the draft: there is no proposal.md with a title")
	}
	files = slices.Clone(files)
	files[i].Text = title + draftStart + inline(strings.Join(failed, " ")) + "\n\n" + strings.TrimPrefix(files[i].Text, title)
	if err := CheckSpecFilesWithExisting(files, existing); err != nil {
		return nil, fmt.Errorf("check the OpenSpec files of the draft: %w", err)
	}
	return files, nil
}
