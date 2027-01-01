package server

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// outsideServer listens on 8480 on every address, as in the container.
func outsideServer(port string) *Server {
	s := newServer(Config{Listen: "0.0.0.0:8480", LLM: "fake", OutsidePort: port}, &net.TCPAddr{IP: net.IPv4zero, Port: 8480})
	s.handle("POST /api/test", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, true)
	})
	return s
}

// outsideStatus sends a request with this Host, and with this Origin unless it is empty.
func outsideStatus(s *Server, method, path, host, origin string) int {
	r := newRequest(method, path, nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	return do(s, r).Code
}

func TestOutsidePortAnswers(t *testing.T) {
	s := outsideServer("8486")
	for _, host := range []string{"localhost:8486", "localhost:8480"} {
		if got := outsideStatus(s, "GET", "/", host, ""); got != http.StatusOK {
			t.Errorf("Host %s: status %d, want 200", host, got)
		}
		if got := outsideStatus(s, "POST", "/api/test", host, "http://"+host); got != http.StatusOK {
			t.Errorf("writing with the Origin http://%s: status %d, want 200", host, got)
		}
	}
	// A browser leaves out the port 80.
	if got := outsideStatus(outsideServer("80"), "POST", "/api/test", "localhost", "http://localhost"); got != http.StatusOK {
		t.Errorf("port 80: status %d, want 200", got)
	}
}

func TestOutsidePortForeign(t *testing.T) {
	s := outsideServer("8486")
	for _, host := range []string{"example.com:8486", "example.com:8480", "localhost.example.com:8486", "192.0.2.1:8486", "localhost:8487", "localhost:", "localhost"} {
		if got := outsideStatus(s, "GET", "/", host, ""); got != http.StatusForbidden {
			t.Errorf("Host %s: status %d, want 403", host, got)
		}
	}
	for _, origin := range []string{"http://example.com:8486", "http://example.com:8480", "https://localhost:8486", "http://localhost:8487", "null"} {
		if got := outsideStatus(s, "POST", "/api/test", "localhost:8486", origin); got != http.StatusForbidden {
			t.Errorf("Origin %s: status %d, want 403", origin, got)
		}
	}
}

func TestOutsidePortEmpty(t *testing.T) {
	s := outsideServer("")
	for _, host := range []string{"localhost:8486", "localhost:", "localhost"} {
		if got := outsideStatus(s, "GET", "/", host, ""); got != http.StatusForbidden {
			t.Errorf("Host %s: status %d, want 403", host, got)
		}
		if got := outsideStatus(s, "POST", "/api/test", "localhost:8480", "http://"+host); got != http.StatusForbidden {
			t.Errorf("Origin http://%s: status %d, want 403", host, got)
		}
	}
	if got := outsideStatus(s, "GET", "/", "localhost:8480", ""); got != http.StatusOK {
		t.Errorf("the port of --listen: status %d, want 200", got)
	}
}

func TestOutsidePortWrong(t *testing.T) {
	for _, value := range []string{"abc", "70000", "0", "-1", "+8486", "08486", " 8486", "65536"} {
		data := filepath.Join(t.TempDir(), "data")
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second) // ends a server that starts all the same
		err := Run(ctx, Config{Listen: "127.0.0.1:0", Data: data, OutsidePort: value}, io.Discard)
		cancel()
		if err == nil {
			t.Errorf("%q: the server started", value)
			continue
		}
		for _, want := range []string{"--outside-port", "from 1 to 65535", value} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%q: the error %q does not name %q", value, err, want)
			}
		}
		if _, err := os.Stat(data); !os.IsNotExist(err) {
			t.Errorf("%q: the data folder was created: %v", value, err)
		}
	}
}

func TestOutsidePortAddress(t *testing.T) {
	// printed starts a server, returns its first line and ends it.
	printed := func(port string) string {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		out, in := io.Pipe()
		done := make(chan error, 1)
		go func() {
			err := Run(ctx, Config{Listen: "127.0.0.1:0", Data: filepath.Join(t.TempDir(), "data"), OutsidePort: port}, in)
			in.Close()
			done <- err
		}()
		line, err := bufio.NewReader(out).ReadString('\n')
		cancel()
		if end := <-done; err != nil || end != nil {
			t.Fatalf("read the line: %v, Run: %v", err, end)
		}
		return strings.TrimSpace(line)
	}
	for _, port := range []string{"1", "8486", "65535"} {
		if line := printed(port); !strings.HasSuffix(line, " http://127.0.0.1:"+port) {
			t.Errorf("the line %q does not name the port %s", line, port)
		}
	}
	line := printed("")
	_, port, err := net.SplitHostPort(line[strings.LastIndex(line, "/")+1:])
	if err != nil || port == "" || port == "0" {
		t.Errorf("without the setting the line %q does not name the port of the listener: %v", line, err)
	}
}
