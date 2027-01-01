package speech

import (
	"net/url"
	"regexp"
	"strings"
)

// ModelURL is where to get the file ggml-base.bin that StartCommand names. It is
// the address in docs/guide.md.
const ModelURL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-base.bin"

// plainHost matches a name or an IP that a shell takes as it is.
var plainHost = regexp.MustCompile(`^[A-Za-z0-9:][A-Za-z0-9.:_-]*$`)

// CommandFor returns the command that starts a server at address. That is
// StartCommand for the default address, for none and for one that New refuses.
func CommandFor(address string) string {
	u, err := url.Parse(address)
	if err != nil || !plainHost.MatchString(u.Hostname()) {
		return StartCommand
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	command := "whisper-server -m ggml-base.bin -l auto"
	// The server listens on 127.0.0.1 by itself.
	if host := u.Hostname(); host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
		command += " --host " + host
	}
	return command + " --port " + port
}
