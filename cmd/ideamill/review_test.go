package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestReviewModelSetting(t *testing.T) {
	env := map[string]string{"IDEAMILL_REVIEW_MODEL": "from-env"}
	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"default", nil, nil, ""}, // the one of --model
		{"environment", nil, env, "from-env"},
		{"flag", []string{"--review-model", "from-flag"}, nil, "from-flag"},
		{"flag wins", []string{"--review-model", "from-flag"}, env, "from-flag"},
		{"empty flag wins", []string{"--review-model", ""}, env, ""},
	} {
		cfg, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
		if err != nil || cfg.ReviewModel != tt.want || cfg.Model != "" {
			t.Errorf("%s: got %q and the model %q, %v, want %q", tt.name, cfg.ReviewModel, cfg.Model, err, tt.want)
		}
	}
}

// doctor knows the setting and says what is wrong with it. bench measures without a review.
func TestReviewModelOfOtherCommands(t *testing.T) {
	none := func(string) string { return "" }
	args := []string{"--data", t.TempDir(), "--whisper", "", "--llm", "openai", "--llm-url", "http://127.0.0.1:1/v1", "--model", "small", "--review-model", "big:cloud"}
	var out, errOut bytes.Buffer
	if code := runDoctor(t.Context(), args, none, &out, &errOut); code != 1 || !strings.Contains(out.String(), "--review-model") {
		t.Errorf("doctor: code %d\n%s%s", code, &out, &errOut)
	}
	if code := runBench(t.Context(), []string{"--review-model", "m"}, none, io.Discard, io.Discard); code != 2 {
		t.Errorf("bench: code %d, want 2", code)
	}
}
