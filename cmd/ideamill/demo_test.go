package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/demo/demotest"
	"github.com/itumor/ideamill/internal/server"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// onlyLoopback lets every call that uses the standard transport fail unless it stays on this machine. It returns the
// addresses that were refused.
func onlyLoopback(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var refused []string
	usual := http.DefaultTransport
	guarded := usual.(*http.Transport).Clone()
	guarded.Proxy = nil
	guarded.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if to, err := netip.ParseAddrPort(address); err != nil || !to.Addr().Unmap().IsLoopback() {
			mu.Lock()
			refused = append(refused, address)
			mu.Unlock()
			return nil, &net.AddrError{Err: "outside this machine", Addr: address}
		}
		return new(net.Dialer).DialContext(ctx, network, address)
	}
	http.DefaultTransport = guarded
	t.Cleanup(func() {
		guarded.CloseIdleConnections()
		http.DefaultTransport = usual
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return refused
	}
}

func TestDemoStaysOnThisMachine(t *testing.T) {
	const token = "canary-token"
	t.Setenv(github.TokenVariable, token)
	// serve would take these, and the demo must not.
	t.Setenv("IDEAMILL_LLM", "claude")
	t.Setenv("IDEAMILL_JIRA_URL", "https://example.atlassian.net")
	t.Setenv("IDEAMILL_DATA", t.TempDir())
	refused := onlyLoopback(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	// The parts of serveDemo, with a GitHub that the test can ask afterwards.
	hub := demo.NewGitHub()
	address, stopHub, err := hub.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := demo.Prepare(ctx, t.TempDir(), address)
	if err != nil {
		t.Fatal(err)
	}
	stop, end := context.WithCancel(ctx)
	defer end()
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := server.Run(stop, demoConfig("127.0.0.1:0", prepared, address), in)
		in.CloseWithError(err)
		done <- err
	}()
	page, _ := demotest.Listen(t, out)

	w := &demotest.Walker{T: t, Ctx: ctx, Base: page, ID: prepared.Session}
	var health struct {
		Demo, Speech bool
		LLMSendsTo   string `json:"llm_sends_to"`
	}
	w.Get("/api/health", &health)
	if !health.Demo || health.Speech || health.LLMSendsTo != "" {
		t.Errorf("health %+v, want a demo without speech whose words stay", health)
	}
	// A project on another tracker is refused and not called.
	for _, project := range []string{"gitlab.com/group/project", "jira:example.atlassian.net/SHOP"} {
		body := strings.NewReader(`{"repo": "` + project + `"}`)
		if status, answer := w.Try("POST", "/api/sessions/"+w.ID+"/repo", "application/json", body); status != http.StatusBadRequest {
			t.Errorf("%s: status %d: %s", project, status, answer)
		}
	}

	if n := len(w.Session().Questions); n != 1 {
		t.Fatalf("%d open questions, want 1", n)
	}
	// Not the recommendation: the recorded answers must fit whatever the person says.
	if left := w.Say("I also want a picture of each plant.").Questions; len(left) != 0 {
		t.Fatalf("questions are left: %+v", left)
	}
	_, released := w.PlanToRelease()
	if len(released.Released) != 3 {
		t.Errorf("released %+v, want 3 tickets", released)
	}
	// The other buttons below a published plan that call GitHub.
	w.Post("/api/sessions/"+w.ID+"/progress", struct{}{}, nil)
	var hashes demotest.Hashes
	w.Get("/api/sessions/"+w.ID+"/readiness", &hashes)
	for _, created := range []bool{true, false} {
		var pull struct {
			Number  int
			Created bool
		}
		w.Post("/api/sessions/"+w.ID+"/specification", map[string]string{"plan_sha256": hashes.Plan, "repo": demo.Repo}, &pull)
		if pull.Number == 0 || pull.Created != created {
			t.Errorf("pull request %+v, want created %v", pull, created)
		}
	}

	end()
	if err := <-done; err != nil {
		t.Errorf("Run: %v", err)
	}
	if err := stopHub(); err != nil {
		t.Error(err)
	}
	if left := refused(); len(left) != 0 {
		t.Errorf("the demo called %v", left)
	}
	seen := hub.Authorizations()
	if len(seen) == 0 {
		t.Error("no write reached the stand-in")
	}
	for _, value := range seen {
		if strings.Contains(value, token) {
			t.Errorf("the token of the person arrived at the stand-in")
		}
	}
}

func TestDemoSaysWhatItIsAndLeavesNothing(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	stop, end := context.WithCancel(ctx)
	defer end()
	out, in := io.Pipe()
	var errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		code := runDemo(stop, []string{"--listen", "127.0.0.1:0"}, in, &errOut)
		in.Close()
		done <- code
	}()
	page, before := demotest.Listen(t, out)
	if !strings.Contains(before, "This is a demo") || !strings.Contains(before, demo.Title) {
		t.Errorf("before the address stands %q", before)
	}
	var sessions []struct{ Title string }
	(&demotest.Walker{T: t, Ctx: ctx, Base: page}).Get("/api/sessions", &sessions)
	if len(sessions) != 1 || sessions[0].Title != demo.Title {
		t.Errorf("sessions %+v, want only the prepared one", sessions)
	}
	end()
	if code := <-done; code != 0 {
		t.Errorf("code %d: %s", code, errOut.String())
	}
	if left, err := os.ReadDir(temp); err != nil || len(left) != 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func TestDemoRefuses(t *testing.T) {
	for _, args := range [][]string{
		{"--listen", "example.com:8480"}, {"--listen", "127.0.0.1"},
		{"--llm", "claude"}, {"rubbish"},
	} {
		var errOut bytes.Buffer
		if code := runDemo(t.Context(), args, io.Discard, &errOut); code != 2 || errOut.Len() == 0 {
			t.Errorf("%v: code %d, %q", args, code, errOut.String())
		}
	}
}
