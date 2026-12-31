package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestServeAnthropicNeedsKeyAndModel(t *testing.T) {
	const key = "canary-key"
	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want []string // what the message names; none means that it starts
	}{
		{"both", []string{"--llm", "anthropic", "--model", "m"}, map[string]string{"ANTHROPIC_API_KEY": key}, nil},
		{"both from the environment", nil, map[string]string{"IDEAMILL_LLM": "anthropic", "IDEAMILL_MODEL": "m", "ANTHROPIC_API_KEY": key}, nil},
		{"no key", []string{"--llm", "anthropic", "--model", "m"}, nil, []string{"ANTHROPIC_API_KEY"}},
		{"no model", []string{"--llm", "anthropic"}, map[string]string{"ANTHROPIC_API_KEY": key}, []string{"--model"}},
		{"nothing", []string{"--llm", "anthropic"}, nil, []string{"ANTHROPIC_API_KEY", "--model"}},
		{"another provider", []string{"--llm", "claude"}, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			_, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, &out)
			if (err != nil) != (len(tt.want) > 0) {
				t.Fatalf("error %v, want one that names %q", err, tt.want)
			}
			for _, want := range tt.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("%q does not name %s", out.String(), want)
				}
			}
			if strings.Contains(out.String(), key) {
				t.Errorf("the message shows the key: %s", out.String())
			}
		})
	}
}
