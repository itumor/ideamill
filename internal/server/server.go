// Package server answers the browser: the page and the calls below /api/.
//
// Each part registers its routes from a file of its own:
//
//	func init() {
//		register(func(s *Server) {
//			s.handle("GET /api/things", s.listThings)
//		})
//	}
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/lessons"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/speech"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/gitlab"
	"github.com/itumor/ideamill/internal/tracker/jira"
	"github.com/itumor/ideamill/internal/watch"
)

const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	// A route that takes longer extends its own limit with http.ResponseController.
	writeTimeout    = time.Minute
	idleTimeout     = 2 * time.Minute
	shutdownTimeout = 5 * time.Second
	maxHeaderBytes  = 64 << 10
)

// Config holds the settings of "ideamill serve".
type Config struct {
	Listen  string // host:port
	Data    string // folder of the sessions
	LLM     string // name of the model provider, empty for claude
	LLMURL  string // address of the server for openai, empty for OpenAI itself
	Model   string // name of the model, or the file of answers for the provider fake
	Whisper string // address of the whisper.cpp server, empty for no speech

	WhisperRemote bool // allows a Whisper outside this machine

	GitLabURL string // address of the GitLab server, empty for GitLab.com
	GitLabCA  string // PEM file with a private certificate of that server, empty for none

	JiraURL string // address of the Jira server, empty for none
	JiraCA  string // PEM file with a private certificate of that server, empty for none

	ReviewModel string // name of the model that reviews a specification, or its file of answers for fake; empty for Model

	Rubric string // JSON file with the points of a specification, empty for the embedded one

	SpecRounds string // how often a specification is improved at most, 0 for never; empty if nobody said it, which means 3

	OutsidePort string // port under which a browser reaches this server, when it is another one than that of Listen; empty for none

	// These two have no flag: they are for "ideamill demo" and for tests.
	GitHubURL string // address of a stand-in for GitHub on a loopback IP, which never gets the real token; empty for GitHub itself
	Demo      bool   // the page says that this is a demo and opens no link to another host
}

// Server holds what the routes share.
type Server struct {
	cfg  Config
	mux  *http.ServeMux
	self self

	life context.Context // ends with the program

	speech *speech.Client // nil without a whisper server

	provider llm.Provider // nil without a usable model
	reviewer llm.Provider // the one of --review-model; use reviewModel() to get it

	rubric *quality.Rubric // nil if the file of it cannot be used

	// gated makes the server ask quality.Ready before it releases a ticket, warn when it publishes, and mark drafts. Run
	// always sets it, and nothing else may: there is no setting for it, so nobody can go around the gate. A server that a
	// test makes with newServer is without it, because older tests release plans without a specification and compare
	// whole files.
	gated bool

	openGitHub func() (*github.Reader, error) // reads the token at each use, so that no field holds it

	openPublisher func() (*github.Client, error) // the same for the client that writes
	openGitLab    func() (*gitlab.Client, error)
	openJira      func() (*jira.Client, error)
	publishing    sync.Map // ids of the sessions that are being published

	roundsMu sync.Mutex        // guards rounds and problems
	rounds   map[string]*work  // id of a session -> what holds the lock of startRound for it
	problems map[string]string // id of a session -> the sentence of a step that failed when nobody waited for it

	improving sync.Map // id of a session -> the *improving that runs for it

	quickMu sync.Mutex           // guards quicks
	quicks  map[string]*quickRun // id of a session -> the run that goes through all steps of it

	savingSpec sync.Mutex // held while a person's design is noted and then stored, see noteDesign

	storeMu sync.Mutex     // guards store
	store   *session.Store // use sessions() to get it

	proposalsMu sync.Mutex       // guards proposals
	proposals   *improve.Backlog // use backlog() to get it

	watchMu sync.Mutex   // guards looks
	looks   *watch.Watch // use watcher() to get it

	lessonsMu sync.Mutex    // guards lessons
	lessons   *lessons.Book // use lessonBook() to get it
}

var parts []func(*Server)

// register adds the routes of one part. Call it from an init function.
func register(part func(*Server)) {
	parts = append(parts, part)
}

// newServer makes the server for a listener with the address addr.
func newServer(cfg Config, addr *net.TCPAddr) *Server {
	s := &Server{
		cfg: cfg, mux: http.NewServeMux(), self: newSelf(cfg.Listen, addr),
		life: context.Background(), rounds: make(map[string]*work), problems: make(map[string]string), quicks: make(map[string]*quickRun),
	}
	s.self.outside = cfg.OutsidePort
	for _, part := range parts {
		part(s)
	}
	return s
}

// handle registers a route whose body is limited to maxBody.
func (s *Server) handle(pattern string, h http.HandlerFunc) {
	s.handleLimit(pattern, maxBody, h)
}

// handleLimit registers a route with a body limit of its own, in bytes.
func (s *Server) handleLimit(pattern string, limit int64, h http.HandlerFunc) {
	if pattern == savesSpec {
		h = s.noteDesign(h)
	}
	s.mux.Handle(pattern, limitBody(limit, h))
}

// handler returns all routes behind the checks that every request passes.
func (s *Server) handler() http.Handler {
	return secureHeaders(s.self.guard(s.mux))
}

// Run checks the settings, creates the data folder, listens, writes the address
// of the page to out and serves until ctx ends. It returns nil after such an end.
func Run(ctx context.Context, cfg Config, out io.Writer) error {
	if err := checkStandIn(cfg.GitHubURL); err != nil {
		return err
	}
	if _, err := newSpeech(cfg); err != nil {
		return err
	}
	if _, err := newProvider(cfg); err != nil {
		return err
	}
	if _, err := reviewerFrom(cfg, os.Getenv); err != nil {
		return err
	}
	if err := gitlab.Check(cfg.GitLabURL, cfg.GitLabCA); err != nil {
		return fmt.Errorf("check --gitlab-url and --gitlab-ca: %w", err)
	}
	if err := jira.Check(cfg.JiraURL, cfg.JiraCA); err != nil {
		return fmt.Errorf("check --jira-url and --jira-ca: %w", err)
	}
	if _, err := quality.Load(cfg.Rubric); err != nil {
		return fmt.Errorf("check --rubric: %w", err)
	}
	if _, err := specRounds(cfg); err != nil {
		return fmt.Errorf("check --spec-rounds: %w", err)
	}
	outside, err := outsidePort(cfg)
	if err != nil {
		return fmt.Errorf("check --outside-port: %w", err)
	}
	if err := os.MkdirAll(cfg.Data, 0o700); err != nil {
		return fmt.Errorf("create the data folder: %w", err)
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("open the address %q: %w", cfg.Listen, err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("open the address %q: not a TCP address", cfg.Listen)
	}

	s := newServer(cfg, addr)
	s.life = ctx
	s.gated = true
	s.stopCutOffRuns()
	srv := &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	page := *addr
	if outside != 0 {
		page.Port = outside
	}
	if _, err := fmt.Fprintf(out, "Ideamill is ready: %s\n", pageURL(&page)); err != nil {
		return fmt.Errorf("print the address: %w", err)
	}

	defer s.startWatch(ctx)()

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	// ctx is over already, so the requests in progress get a new time limit.
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	err = srv.Shutdown(stop)
	if errors.Is(err, context.DeadlineExceeded) {
		err = srv.Close() // cuts off what is still running
	}
	s.waitForQuickRuns(shutdownTimeout)
	if err != nil {
		return fmt.Errorf("stop the server: %w", err)
	}
	return nil
}

// outsidePort returns the port of --outside-port, or 0 if it is empty. The guard compares the text of it with that of a
// header, so there is only one way to write each port.
func outsidePort(cfg Config) (int, error) {
	if cfg.OutsidePort == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cfg.OutsidePort)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != cfg.OutsidePort {
		return 0, fmt.Errorf("use a whole number from 1 to 65535, such as 8486, not %q", cfg.OutsidePort)
	}
	return n, nil
}

// pageURL is the address to open in the browser on this machine.
func pageURL(addr *net.TCPAddr) string {
	host := addr.IP.String()
	if addr.IP.IsUnspecified() {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(addr.Port))
}
