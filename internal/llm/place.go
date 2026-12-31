package llm

import (
	"net/netip"
	"net/url"
	"strings"
)

// unknownPlace completes the sentence "Your words go to ...".
const unknownPlace = "an unknown place"

// SendsTo says who gets the words of the person: a name or a host for the page.
// It returns "" only when the words stay on this machine.
func SendsTo(provider, baseURL, model string) string {
	switch provider {
	case "fake":
		return ""
	case "claude", "anthropic":
		return "Anthropic"
	case "openai":
		base, err := parseBase(baseURL)
		if err != nil {
			return unknownPlace
		}
		if !loopback(base) {
			return base.Hostname()
		}
		if ollamaCloud(model) {
			return "ollama.com"
		}
		return ""
	}
	return unknownPlace
}

// ollamaCloud reports whether Ollama on this machine only passes the words of
// this model on. It marks such models with the end of the name.
func ollamaCloud(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	return strings.HasSuffix(model, "-cloud") || strings.HasSuffix(model, ":cloud")
}

// loopback reports whether the address is on this machine. A private network
// address is another machine.
func loopback(u *url.URL) bool {
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}
