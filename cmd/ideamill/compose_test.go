package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The image of whisper.cpp exists for amd64 only; Ideamill is built for the processor of the machine.
func TestComposePlatform(t *testing.T) {
	text, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	platforms := map[string][]string{} // by service
	section, service := "", ""
	for line := range strings.Lines(string(text)) {
		line = strings.TrimRight(line, " \r\n")
		key := strings.TrimLeft(line, " ")
		if key == "" || key[0] == '#' {
			continue
		}
		switch len(line) - len(key) {
		case 0:
			section, service = key, ""
		case 2:
			service = ""
			if section == "services:" {
				service = strings.TrimSuffix(key, ":")
				platforms[service] = nil
			}
		case 4:
			if value, ok := strings.CutPrefix(key, "platform:"); ok && service != "" {
				platforms[service] = append(platforms[service], strings.TrimSpace(value))
			}
		}
	}
	for service, want := range map[string][]string{
		"speech":   {"linux/amd64"},
		"ideamill": nil,
	} {
		got, ok := platforms[service]
		if !ok {
			t.Errorf("compose.yaml has no service %s", service)
		} else if !slices.Equal(got, want) {
			t.Errorf("platform of %s: %q, want %q", service, got, want)
		}
	}
}
