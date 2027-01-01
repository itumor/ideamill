package main

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestOutsidePortSetting(t *testing.T) {
	env := map[string]string{"IDEAMILL_OUTSIDE_PORT": "8486"}
	for _, tt := range []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"default", nil, nil, ""},
		{"environment", nil, env, "8486"},
		{"flag", []string{"--outside-port", "8487"}, nil, "8487"},
		{"flag wins", []string{"--outside-port", "8487"}, env, "8487"},
	} {
		cfg, err := serveConfig(tt.args, func(k string) string { return tt.env[k] }, io.Discard)
		if err != nil || cfg.OutsidePort != tt.want {
			t.Errorf("%s: got %q, %v, want %q", tt.name, cfg.OutsidePort, err, tt.want)
		}
	}
}

// composeService returns the environment and the ports of the service ideamill in the text of compose.yaml, with
// ${NAME:-value} filled in as Docker Compose does it.
func composeService(text string, getenv func(string) string) (env map[string]string, ports []string) {
	text = os.Expand(text, func(name string) string {
		name, value, _ := strings.Cut(name, ":-")
		if v := getenv(name); v != "" {
			return v
		}
		return value
	})
	env = map[string]string{}
	service, part := "", ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \r\n")
		key := strings.TrimLeft(line, " ")
		if key == "" || key[0] == '#' {
			continue
		}
		switch len(line) - len(key) {
		case 0:
			service, part = "", ""
		case 2:
			service, part = key, ""
		case 4:
			part = key
		case 6:
			if service != "ideamill:" {
				continue
			}
			if part == "environment:" {
				name, value, _ := strings.Cut(key, ":")
				env[name] = strings.Trim(strings.TrimSpace(value), `"`)
			} else if part == "ports:" {
				ports = append(ports, strings.Trim(strings.TrimPrefix(key, "- "), `"`))
			}
		}
	}
	return env, ports
}

func TestComposePort(t *testing.T) {
	text, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for set, want := range map[string]string{"": "8480", "8486": "8486"} {
		env, ports := composeService(string(text), func(name string) string {
			if name == "IDEAMILL_PORT" {
				return set
			}
			return ""
		})
		if published := []string{"127.0.0.1:" + want + ":8480"}; !slices.Equal(ports, published) {
			t.Errorf("IDEAMILL_PORT=%s: ports %q, want %q", set, ports, published)
		}
		if got := env["IDEAMILL_LISTEN"]; got != "0.0.0.0:8480" {
			t.Errorf("IDEAMILL_PORT=%s: Ideamill listens on %q, want 0.0.0.0:8480", set, got)
		}
		if got := env["IDEAMILL_OUTSIDE_PORT"]; got != want {
			t.Errorf("IDEAMILL_PORT=%s: IDEAMILL_OUTSIDE_PORT is %q, want %s", set, got, want)
		}
	}
}
