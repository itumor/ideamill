package main

import (
	"io"
	"testing"
)

func TestWhisperRemoteFlag(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		env  string
		want bool
	}{
		{"default", nil, "", false},
		{"flag", []string{"--whisper-remote"}, "", true},
		{"environment", nil, "true", true},
		{"environment off", nil, "0", false},
		{"flag wins", []string{"--whisper-remote=false"}, "1", false},
	} {
		getenv := func(k string) string {
			if k == "IDEAMILL_WHISPER_REMOTE" {
				return tt.env
			}
			return ""
		}
		cfg, err := serveConfig(tt.args, getenv, io.Discard)
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
		} else if cfg.WhisperRemote != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, cfg.WhisperRemote, tt.want)
		}
	}
	rubbish := func(k string) string {
		if k == "IDEAMILL_WHISPER_REMOTE" {
			return "rubbish"
		}
		return ""
	}
	if _, err := serveConfig(nil, rubbish, io.Discard); err == nil {
		t.Error("rubbish in the environment was accepted")
	}
}
