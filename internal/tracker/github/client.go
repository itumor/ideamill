// Package github reads and writes issues, labels and the links between issues with the REST API of GitHub.
//
// The calls are those of docs/reference/github-api.md. The package logs nothing, and the token is in none of its errors.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// TokenVariable is the environment variable that holds the token.
const TokenVariable = "IDEAMILL_GITHUB_TOKEN"

const (
	defaultBase       = "https://api.github.com"
	defaultTimeout    = 30 * time.Second
	defaultWritePause = time.Second

	apiVersion = "2026-03-10"
	acceptJSON = "application/vnd.github+json"
	acceptRaw  = "application/vnd.github.raw+json"

	maxLimitWait = time.Minute // for all waits of one request together
	minLimitWait = time.Second // so that "Retry-After: 0" does not become a tight loop
	maxRedirects = 5
	maxAnswer    = 32 << 20
)

// Client talks to GitHub. Several goroutines may use it; its writes go out one after the other.
type Client struct {
	base       string
	timeout    time.Duration
	writePause time.Duration
	http       *http.Client

	// The token is kept only inside these functions, so that printing a Client does not show it.
	authorize func(*http.Request)
	redact    func(string) string

	writing   chan struct{} // holds one item while a write runs; guards lastWrite
	lastWrite time.Time

	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// Option changes a setting of a new Client.
type Option func(*Client)

// WithBaseURL sets the address of the API. Plain http is accepted only for this machine.
func WithBaseURL(base string) Option { return func(c *Client) { c.base = base } }

// WithTimeout sets the time limit of one HTTP request, 30 seconds without this option.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithWritePause sets the pause between two writes, one second without this option. 0 turns it off.
func WithWritePause(d time.Duration) Option { return func(c *Client) { c.writePause = d } }

// NewFromEnv returns a Client with the token from IDEAMILL_GITHUB_TOKEN.
func NewFromEnv(options ...Option) (*Client, error) {
	return New(os.Getenv(TokenVariable), options...)
}

// New returns a Client that uses the token.
func New(token string, options ...Option) (*Client, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("github: no token: set %s", TokenVariable)
	}
	return newClient(token, options)
}

// Reader reads what a repo says about itself. It has no call that writes, so it may work without a token.
type Reader struct {
	client *Client
}

// NewReaderFromEnv returns a Reader with the token from IDEAMILL_GITHUB_TOKEN. Without one it reads public repos only.
func NewReaderFromEnv(options ...Option) (*Reader, error) {
	return NewReader(os.Getenv(TokenVariable), options...)
}

// NewReader returns a Reader that uses the token. An empty one is allowed.
func NewReader(token string, options ...Option) (*Reader, error) {
	c, err := newClient(strings.TrimSpace(token), options)
	if err != nil {
		return nil, err
	}
	return &Reader{client: c}, nil
}

// newClient accepts an empty token. Then the calls carry none.
func newClient(token string, options []Option) (*Client, error) {
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, fmt.Errorf("github: the token in %s has characters that no token has", TokenVariable)
	}
	authorize := func(*http.Request) {}
	redact := func(s string) string { return s }
	if token != "" {
		authorize = func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
		redact = strings.NewReplacer(
			token, "[token]",
			url.QueryEscape(token), "[token]",
			url.PathEscape(token), "[token]",
		).Replace
	}
	c := &Client{
		base:       defaultBase,
		timeout:    defaultTimeout,
		writePause: defaultWritePause,
		http:       &http.Client{CheckRedirect: checkRedirect},
		authorize:  authorize,
		redact:     redact,
		writing:    make(chan struct{}, 1),
		now:        time.Now,
		sleep:      sleep,
	}
	for _, option := range options {
		option(c)
	}
	if c.timeout <= 0 {
		return nil, errors.New("github: the time limit must be more than 0")
	}
	if err := checkBase(c.base); err != nil {
		return nil, err
	}
	c.base = strings.TrimRight(c.base, "/")
	return c, nil
}

// checkBase does not repeat the address in its errors, because an address can hold a password.
func checkBase(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("github: the address of the API must look like https://api.github.com")
	}
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return errors.New("github: the address of the API must start with https://, or the token could be read on the way")
	}
	return nil
}

// checkRedirect lets only reads follow a redirect, and only to the same scheme, host and port.
// In all other cases the redirect itself is the answer, which failure turns into an error.
func checkRedirect(next *http.Request, via []*http.Request) error {
	first := via[0]
	if first.Method != http.MethodGet || !sameOrigin(first.URL, next.URL) || len(via) > maxRedirects {
		return http.ErrUseLastResponse
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// request is one call of the API.
type request struct {
	what   string // for errors, such as "create an issue in owner/name"
	method string
	path   string // below the base, already escaped
	accept string // acceptJSON when empty
	body   any
}

func (r request) writes() bool { return r.method != http.MethodGet }

// answer is what came back, whatever the status.
type answer struct {
	status  int
	header  http.Header
	body    []byte
	bodyErr error // why the body could not be read
}

func (a answer) ok() bool { return a.status >= 200 && a.status < 300 }

// do sends the request and decodes the answer into result, unless result is nil.
// The request is sent again only after GitHub said that it refused it because of a limit.
func (c *Client) do(ctx context.Context, r request, result any) error {
	a, err := c.send(ctx, r)
	if err != nil {
		return err
	}
	if result == nil {
		return nil
	}
	err = a.bodyErr
	if err == nil {
		err = json.Unmarshal(a.body, result)
	}
	if err != nil {
		return c.unreadable(r, a, err)
	}
	return nil
}

// send returns only answers with a 2xx status.
func (c *Client) send(ctx context.Context, r request) (answer, error) {
	var payload []byte
	if r.body != nil {
		var err error
		if payload, err = json.Marshal(r.body); err != nil {
			return answer{}, c.fail(r.what, 0, "cannot encode the request: "+err.Error())
		}
	}
	if r.writes() {
		select {
		case c.writing <- struct{}{}:
			defer func() { <-c.writing }()
		case <-ctx.Done():
			return answer{}, c.fail(r.what, 0, "stopped before it was sent", ctx.Err())
		}
	}
	var waited time.Duration
	for {
		if r.writes() {
			if err := c.pause(ctx); err != nil {
				return answer{}, c.fail(r.what, 0, "stopped before it was sent", err)
			}
		}
		a, err := c.once(ctx, r, payload)
		if r.writes() {
			c.lastWrite = c.now()
		}
		if err != nil {
			return answer{}, err
		}
		if a.ok() {
			return a, nil
		}
		wait, limited := c.limit(a)
		if !limited {
			return answer{}, c.failure(r, a)
		}
		if wait > maxLimitWait-waited { // a sum could overflow
			return answer{}, c.fail(r.what, a.status, fmt.Sprintf(
				"GitHub's limit is reached, and it asks to wait %s; try again after that", wait.Round(time.Second)), ErrLimit)
		}
		if err := c.sleep(ctx, wait); err != nil {
			return answer{}, c.fail(r.what, a.status, "stopped while waiting for GitHub's limit; nothing was carried out", ErrLimit, err)
		}
		waited += wait
	}
}

// pause waits until the last write is long enough ago.
func (c *Client) pause(ctx context.Context) error {
	if !c.lastWrite.IsZero() {
		if rest := c.writePause - c.now().Sub(c.lastWrite); rest > 0 {
			return c.sleep(ctx, rest)
		}
	}
	return ctx.Err()
}

// once sends the request one time.
func (c *Client) once(ctx context.Context, r request, payload []byte) (answer, error) {
	limited, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	// Without a connection nothing can have reached GitHub.
	var connected atomic.Bool
	traced := httptrace.WithClientTrace(limited, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(traced, r.method, c.base+r.path, body)
	if err != nil {
		return answer{}, c.fail(r.what, 0, "cannot build the request: "+err.Error())
	}
	c.authorize(req)
	accept := r.accept
	if accept == "" {
		accept = acceptJSON
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("User-Agent", "ideamill")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		var kinds []error
		if r.writes() && connected.Load() {
			kinds = append(kinds, ErrOutcomeUnknown)
		}
		message, cause := c.explain(limited, ctx, err)
		return answer{}, c.fail(r.what, 0, message, append(kinds, cause)...)
	}
	defer resp.Body.Close()
	a := answer{status: resp.StatusCode, header: resp.Header}
	a.body, err = io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err == nil && len(a.body) > maxAnswer {
		err = fmt.Errorf("it is larger than %d MB", maxAnswer>>20)
	}
	if err != nil {
		message, cause := c.explain(limited, ctx, err)
		a.bodyErr = c.fail("read the answer", 0, message, cause)
		a.body = nil
	}
	return a, nil
}

// explain says why a request failed. The cause is nil unless a context ended: other errors of
// net/http are passed on as text only, because their fields are not checked for the token.
func (c *Client) explain(limited, caller context.Context, err error) (string, error) {
	if caller.Err() != nil {
		return "stopped: " + caller.Err().Error(), caller.Err()
	}
	if limited.Err() != nil {
		return fmt.Sprintf("GitHub did not answer within %s", c.timeout), limited.Err()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return "the connection to GitHub failed: " + err.Error(), nil
}

// limit reports whether GitHub refused the request because of a limit, and how long it asks to wait.
func (c *Client) limit(a answer) (time.Duration, bool) {
	if a.status != http.StatusForbidden && a.status != http.StatusTooManyRequests {
		return 0, false
	}
	after := strings.TrimSpace(a.header.Get("Retry-After"))
	used := strings.TrimSpace(a.header.Get("X-RateLimit-Remaining")) == "0"
	if a.status == http.StatusForbidden && after == "" && !used && !saysLimit(a.body) {
		return 0, false // a missing permission
	}
	if seconds, ok := parseSeconds(after); ok {
		return max(time.Duration(seconds)*time.Second, minLimitWait), true
	}
	if at, err := http.ParseTime(after); err == nil {
		return max(at.Sub(c.now()), minLimitWait), true
	}
	if reset, ok := parseSeconds(a.header.Get("X-RateLimit-Reset")); used && ok {
		return max(time.Unix(reset, 0).Sub(c.now()), minLimitWait), true
	}
	return maxLimitWait, true // GitHub did not say how long, and wants at least a minute then
}

// saysLimit recognizes a limit by the message alone: the secondary limit can come as a 403 without any header for it.
func saysLimit(body []byte) bool {
	var said struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &said) != nil {
		return false
	}
	message := strings.ToLower(said.Message)
	return strings.Contains(message, "rate limit") || strings.Contains(message, "abuse detection")
}

// parseSeconds reads a number that is not negative. Huge ones become smaller, so that a time.Duration can hold them.
func parseSeconds(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) || n < 0 {
		return 0, false
	}
	return min(n, 1<<33), true
}
