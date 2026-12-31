package llm

import "testing"

func TestSendsTo(t *testing.T) {
	const local = "http://localhost:11434/v1"
	for _, tt := range []struct{ provider, base, model, want string }{
		{"fake", "", "", ""},
		{"fake", "https://llm.example/v1", "m", ""},
		{"claude", "", "", "Anthropic"},
		{"claude", local, "m", "Anthropic"},
		{"anthropic", "", "m", "Anthropic"},

		{"openai", local, "m", ""},
		{"openai", "http://LOCALHOST:11434/v1", "m", ""},
		{"openai", "http://127.0.0.1:8000", "m", ""},
		{"openai", "http://127.1.2.3/v1", "m", ""},
		{"openai", "http://[::1]:11434/v1", "m", ""},
		{"openai", "http://[::ffff:127.0.0.1]/v1", "m", ""},

		{"openai", local, "gpt-oss:120b-cloud", "ollama.com"},
		{"openai", local, "glm:cloud", "ollama.com"},
		{"openai", local, "GLM:Cloud ", "ollama.com"},
		{"openai", local, "cloud-model", ""},
		{"openai", "https://llm.example/v1", "glm:cloud", "llm.example"},

		{"openai", "", "m", "api.openai.com"},
		{"openai", "https://llm.example:8443/v1", "m", "llm.example"},
		{"openai", "http://192.168.1.5:11434/v1", "m", "192.168.1.5"},
		{"openai", "http://0.0.0.0:11434/v1", "m", "0.0.0.0"},
		{"openai", "http://localhost.evil.example/v1", "m", "localhost.evil.example"},
		{"openai", "http://127.0.0.1.evil.example/v1", "m", "127.0.0.1.evil.example"},

		{"openai", "localhost:11434", "m", unknownPlace},
		{"openai", "http://localhost@evil.example/v1", "m", unknownPlace},
		{"openai", "http://%zz", "m", unknownPlace},
		{"other", local, "m", unknownPlace},
		{"", "", "", unknownPlace},
	} {
		if got := SendsTo(tt.provider, tt.base, tt.model); got != tt.want {
			t.Errorf("SendsTo(%q, %q, %q) = %q, want %q", tt.provider, tt.base, tt.model, got, tt.want)
		}
	}
}
