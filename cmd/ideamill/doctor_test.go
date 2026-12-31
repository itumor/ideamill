package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// None of these cases has what it needs for a call to the internet.
func TestDoctorReportsAllParts(t *testing.T) {
	const key = "dummy"
	data := filepath.Join(t.TempDir(), "none")
	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"no key", []string{"--llm", "anthropic", "--model", "m"}, nil, "ANTHROPIC_API_KEY"},
		{"no model", nil, map[string]string{"IDEAMILL_LLM": "anthropic", "ANTHROPIC_API_KEY": key}, "--model"},
		{"unknown provider", []string{"--llm", "rubbish"}, nil, "rubbish"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			args := append([]string{"--data", data, "--whisper", "http://127.0.0.1:1"}, tt.args...)
			code := runDoctor(t.Context(), args, func(k string) string { return tt.env[k] }, &out, &errOut)
			if code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			for _, want := range []string{"model", "speech", "IDEAMILL_GITHUB_TOKEN", data, tt.want} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("%q is missing in:\n%s", want, out.String())
				}
			}
			if strings.Contains(out.String()+errOut.String(), key) {
				t.Errorf("the output shows the key:\n%s%s", out.String(), errOut.String())
			}
		})
	}
}

func TestDoctorFlags(t *testing.T) {
	for arg, want := range map[string]int{"-h": 0, "--unknown": 2, "rubbish": 2} {
		var out, errOut bytes.Buffer
		if got := runDoctor(t.Context(), []string{arg}, func(string) string { return "" }, &out, &errOut); got != want {
			t.Errorf("%s: exit code %d, want %d", arg, got, want)
		}
		if out.Len() > 0 || errOut.Len() == 0 {
			t.Errorf("%s: printed %q and %q", arg, out.String(), errOut.String())
		}
	}
}
