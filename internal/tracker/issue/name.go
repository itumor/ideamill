package issue

import (
	"regexp"
	"strings"
)

var (
	// A host needs a dot or a port, so that "octo/shop/issues" is not taken for a project on the server octo.
	gitLabHost = regexp.MustCompile(`^(?:localhost|[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+|[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*:[0-9]{1,5})$`)
	// A part of a path starts with no hyphen, so "/-/issues" in an address is no part of a name.
	gitLabPart = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)
)

// IsGitLab reports whether a repo is a project on GitLab, written host/group/project with any number of groups
// inside groups. A repo on GitHub is written owner/name, so the name alone tells the two apart.
func IsGitLab(repo string) bool {
	parts := strings.Split(repo, "/")
	if len(parts) < 3 || !gitLabHost.MatchString(parts[0]) {
		return false
	}
	for _, part := range parts[1:] {
		if !gitLabPart.MatchString(part) || part == "." || part == ".." {
			return false
		}
	}
	return true
}
