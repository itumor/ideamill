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

// prefixJira begins the name of every project in Jira. No owner on GitHub has a colon in its name, and a host needs
// a dot or a port, so jira:8080/group/project is still a project on the GitLab server jira:8080.
const prefixJira = "jira:"

// The key of a project in Jira.
var jiraKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,99}$`)

// IsJira reports whether a repo is a project in Jira, written jira:host/KEY. The host can have a port and a path.
func IsJira(repo string) bool {
	rest, ok := strings.CutPrefix(repo, prefixJira)
	parts := strings.Split(rest, "/")
	if !ok || len(parts) < 2 || !gitLabHost.MatchString(parts[0]) || !jiraKey.MatchString(parts[len(parts)-1]) {
		return false
	}
	for _, part := range parts[1 : len(parts)-1] {
		if !gitLabPart.MatchString(part) || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// JiraKey returns the key of a project in Jira, such as SHOP.
func JiraKey(repo string) string { return repo[strings.LastIndex(repo, "/")+1:] }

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
