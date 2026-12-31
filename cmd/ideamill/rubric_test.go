package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/server"
)

func TestRubricSetting(t *testing.T) {
	env := map[string]string{"IDEAMILL_RUBRIC": "env.json"}
	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"default", nil, nil, ""}, // the embedded one
		{"environment", nil, env, "env.json"},
		{"empty environment", nil, map[string]string{"IDEAMILL_RUBRIC": ""}, ""},
		{"flag", []string{"--rubric", "flag.json"}, nil, "flag.json"},
		{"flag wins", []string{"--rubric", "flag.json"}, env, "flag.json"},
		{"empty flag wins", []string{"--rubric", ""}, env, ""},
	} {
		cfg, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
		if err != nil || cfg.Rubric != tt.want {
			t.Errorf("%s: got %q, %v, want %q", tt.name, cfg.Rubric, err, tt.want)
		}
	}
}

func TestServeRefusesRubricOf95(t *testing.T) {
	folder := t.TempDir()
	file, data := filepath.Join(folder, "rubric.json"), filepath.Join(folder, "data")
	rubric := `{"threshold": 90, "points": {"intent": 15, "scope": 10, "repository": 10, "design": 15, "specification": 20,
		"acceptance": 15, "tasks": 10}, "deductions": {"blocker": "all", "major": 4, "minor": 1}}`
	if err := os.WriteFile(file, []byte(rubric), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := serveConfig([]string{"--rubric", file, "--listen", "127.0.0.1:0", "--data", data, "--whisper", ""}, func(string) string { return "" }, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second) // ends a server that starts all the same
	defer cancel()
	var out strings.Builder
	err = server.Run(ctx, cfg, &out)
	if err == nil || !strings.Contains(err.Error(), "95") || !strings.Contains(err.Error(), "--rubric") {
		t.Errorf("error %v, want one that names --rubric and the sum 95", err)
	}
	if out.Len() > 0 {
		t.Errorf("it started: %s", out.String())
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("the data folder was created: %v", err)
	}
}
