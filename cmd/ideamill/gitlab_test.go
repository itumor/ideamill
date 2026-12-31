package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestGitLabSettings(t *testing.T) {
	env := map[string]string{"IDEAMILL_GITLAB_URL": "https://git.example.org", "IDEAMILL_GITLAB_CA": "ca.pem", "IDEAMILL_GITLAB_TOKEN": "canary"}
	for _, tt := range []struct {
		name    string
		args    []string
		env     map[string]string
		url, ca string
	}{
		{"default", nil, nil, "", ""},
		{"environment", nil, env, "https://git.example.org", "ca.pem"},
		{"flags", []string{"--gitlab-url", "https://a.example", "--gitlab-ca", "a.pem"}, nil, "https://a.example", "a.pem"},
		{"flag wins", []string{"--gitlab-url", "https://a.example"}, env, "https://a.example", "ca.pem"},
	} {
		cfg, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
		if err != nil || cfg.GitLabURL != tt.url || cfg.GitLabCA != tt.ca {
			t.Errorf("%s: got %q and %q, %v", tt.name, cfg.GitLabURL, cfg.GitLabCA, err)
		}
	}
	// The token comes only from the environment: no flag holds it, and the help does not show it.
	var out bytes.Buffer
	if _, err := serveConfig([]string{"--gitlab-token", "x"}, func(k string) string { return env[k] }, &out); err == nil {
		t.Error("a flag for the token was accepted")
	}
	if text := out.String(); strings.Contains(text, "canary") || !strings.Contains(text, "IDEAMILL_GITLAB_URL") || !strings.Contains(text, "IDEAMILL_GITLAB_CA") {
		t.Errorf("the help is\n%s", text)
	}

	compose, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name := range env {
		// Without a value it is passed on from the environment. A value here would be a secret in the repo.
		if !strings.Contains(string(compose), "\n      "+name+":\n") {
			t.Errorf("compose.yaml does not pass on %s", name)
		}
	}
}
