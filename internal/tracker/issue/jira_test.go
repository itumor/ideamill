package issue

import "testing"

func TestIsJira(t *testing.T) {
	for repo, want := range map[string]bool{
		"jira:example.atlassian.net/SHOP":          true,
		"jira:jira.example.org:8443/tools/jira/A1": true,
		"jira:localhost:8080/SHOP_2":               true,
		"jira:jira:443/SHOP":                       true,
		"":                                         false,
		"octo/shop":                                false,
		"jira/SHOP":                                false,
		"gitlab.com/group/PROJECT":                 false,
		"example.atlassian.net/SHOP":               false,
		"jira:8080/group/PROJECT":                  false, // on the GitLab server jira:8080
		"jira:jira/SHOP":                           false, // a host has a dot or a port
		"jira:example.atlassian.net":               false,
		"jira:example.atlassian.net/":              false,
		"jira:example.atlassian.net/shop":          false,
		"jira:example.atlassian.net/SHOP-12":       false,
		"jira:example.atlassian.net/../SHOP":       false,
		"jira:example.atlassian.net//SHOP":         false,
		"jira:example.atlassian.net/SHOP\n":        false,
		"jira:https://example.atlassian.net/SHOP":  false,
		"jira:me@example.atlassian.net/SHOP":       false,
	} {
		if got := IsJira(repo); got != want {
			t.Errorf("%q: got %v", repo, got)
		}
		if want && IsGitLab(repo) {
			t.Errorf("%q is a project on GitLab too", repo)
		}
	}
	if !IsGitLab("jira:8080/group/PROJECT") {
		t.Error("a project on the GitLab server jira:8080 has another meaning now")
	}
	if got := JiraKey("jira:example.org/tools/SHOP"); got != "SHOP" {
		t.Errorf("the key is %q", got)
	}
}
