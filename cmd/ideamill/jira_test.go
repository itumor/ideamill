package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestJiraSettings(t *testing.T) {
	env := map[string]string{"IDEAMILL_JIRA_URL": "https://example.atlassian.net", "IDEAMILL_JIRA_CA": "ca.pem", "IDEAMILL_JIRA_TOKEN": "fake-jira"}
	for _, tt := range []struct {
		name    string
		args    []string
		env     map[string]string
		url, ca string
	}{
		{"default", nil, nil, "", ""},
		{"environment", nil, env, "https://example.atlassian.net", "ca.pem"},
		{"flags", []string{"--jira-url", "https://a.example", "--jira-ca", "a.pem"}, nil, "https://a.example", "a.pem"},
		{"flag wins", []string{"--jira-url", "https://a.example"}, env, "https://a.example", "ca.pem"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
			if err != nil || cfg.JiraURL != tt.url || cfg.JiraCA != tt.ca {
				t.Errorf("got %q and %q, %v", cfg.JiraURL, cfg.JiraCA, err)
			}
		})
	}
	// The token comes only from the environment: no flag holds it, and the help does not show it.
	var out bytes.Buffer
	if _, err := serveConfig([]string{"--jira-token", "x"}, func(k string) string { return env[k] }, &out); err == nil {
		t.Error("a flag for the token was accepted")
	}
	if text := out.String(); strings.Contains(text, "fake-jira") || !strings.Contains(text, "IDEAMILL_JIRA_URL") || !strings.Contains(text, "IDEAMILL_JIRA_CA") {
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
