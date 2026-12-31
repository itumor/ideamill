package main

import (
	"io"
	"testing"

	"github.com/itumor/ideamill/internal/server"
)

func TestServeConfig(t *testing.T) {
	defaults := server.Config{Listen: "127.0.0.1:8480", Data: "./data", LLM: "claude", Whisper: "http://127.0.0.1:8178"}
	all := server.Config{Listen: "127.0.0.1:1", Data: "d", LLM: "fake", Model: "m", Whisper: "http://127.0.0.1:2"}
	env := map[string]string{
		"IDEAMILL_LISTEN":  all.Listen,
		"IDEAMILL_DATA":    all.Data,
		"IDEAMILL_LLM":     all.LLM,
		"IDEAMILL_MODEL":   all.Model,
		"IDEAMILL_WHISPER": all.Whisper,
	}
	flagWins := all
	flagWins.Data = "other"

	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want server.Config
	}{
		{"defaults", nil, nil, defaults},
		{"environment", nil, env, all},
		{"flags", []string{"--listen", all.Listen, "--data", all.Data, "--llm", all.LLM, "--model", all.Model, "--whisper", all.Whisper}, nil, all},
		{"flag wins", []string{"--data", "other"}, env, flagWins},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
	for _, args := range [][]string{{"--unknown"}, {"rubbish"}} {
		if _, err := serveConfig(args, func(string) string { return "" }, io.Discard); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}
