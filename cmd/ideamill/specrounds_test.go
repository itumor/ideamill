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

func TestSpecRoundsSetting(t *testing.T) {
	env := map[string]string{"IDEAMILL_SPEC_ROUNDS": "5"}
	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"default", nil, nil, ""}, // the server takes 3
		{"environment", nil, env, "5"},
		{"flag", []string{"--spec-rounds", "0"}, nil, "0"},
		{"flag wins", []string{"--spec-rounds", "1"}, env, "1"},
	} {
		cfg, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
		if err != nil || cfg.SpecRounds != tt.want {
			t.Errorf("%s: got %q, %v, want %q", tt.name, cfg.SpecRounds, err, tt.want)
		}
	}
}

func TestServeRefusesSpecRounds(t *testing.T) {
	for _, value := range []string{"-1", "21", "many"} {
		data := filepath.Join(t.TempDir(), "data")
		cfg, err := serveConfig([]string{"--spec-rounds", value, "--listen", "127.0.0.1:0", "--data", data, "--whisper", ""}, func(string) string { return "" }, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second) // ends a server that starts all the same
		err = server.Run(ctx, cfg, io.Discard)
		cancel()
		if err == nil || !strings.Contains(err.Error(), "--spec-rounds") || !strings.Contains(err.Error(), value) {
			t.Errorf("%s: error %v", value, err)
		}
		if _, err := os.Stat(data); !os.IsNotExist(err) {
			t.Errorf("%s: the data folder was created: %v", value, err)
		}
	}
}
