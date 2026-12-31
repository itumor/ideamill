package issue

import "testing"

func TestIsGitLab(t *testing.T) {
	for repo, want := range map[string]bool{
		"gitlab.com/group/project":              true,
		"gitlab.com/group/sub/deep/project.js":  true,
		"GitLab.example.org:8443/a_b/c-d":       true,
		"localhost/group/project":               true,
		"gitlab:443/group/project":              true,
		"127.0.0.1:8080/group/project":          true,
		"":                                      false,
		"octo/shop":                             false,
		"gitlab.com/group":                      false, // a project is always in a group
		"octo/shop/issues":                      false, // a host has a dot or a port
		"a/b/c":                                 false,
		"gitlab.com//project":                   false,
		"gitlab.com/group/":                     false,
		"gitlab.com/group/..":                   false,
		"gitlab.com/./project":                  false,
		"gitlab.com/group/project/-/issues":     false,
		"gitlab.com/group/pro%2fject":           false,
		"gitlab.com/group/project?x=1":          false,
		"gitlab.com/group/project\n":            false,
		"https://gitlab.com/group/project":      false,
		"me:secret@gitlab.com/group/project":    false,
		"gitlab.com:x/group/project":            false,
		"gitlab.com/group/project with a space": false,
	} {
		if got := IsGitLab(repo); got != want {
			t.Errorf("%q: got %v", repo, got)
		}
	}
}
