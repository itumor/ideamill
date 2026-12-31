// Package jira reads and writes issues, and the links between issues with the REST API of Jira: version 3 in Jira Cloud,
// and version 2 in Jira Data Center on a server of one's own.
//
// The calls are those of docs/reference/jira-api.md. The package logs nothing, and the token is in none of its errors.
package jira

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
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
	"sync"
	"sync/atomic"
	"time"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	// TokenVariable is the environment variable that holds the token.
	TokenVariable = "IDEAMILL_JIRA_TOKEN"

	defaultTimeout    = 30 * time.Second
	defaultWritePause = time.Second

	maxLimitWait = time.Minute // for all waits of one request together
	minLimitWait = time.Second // so that "Retry-After: 0" does not become a tight loop
	maxRedirects = 5
	maxAnswer    = 128 << 20 // a page has 100 issues, and the text of one can have a million characters
)

// Client talks to one Jira server. Several goroutines may use it; its writes go out one after the other.
type Client struct {
	base        string // address of the server, without a slash at the end
	server      string // how the names of its projects begin, see ServerName
	certificate string // a file, or empty
	timeout     time.Duration
	writePause  time.Duration
	http        *http.Client

	// The token is kept only inside these functions, so that printing a Client does not show it.
	authorize func(*http.Request)
	redact    func(string) string

	writing   chan struct{} // holds one item while a write runs; guards lastWrite
	lastWrite time.Time

	knownMu sync.Mutex        // guards what follows, which is asked only once
	cloud   *bool             // nil until the server said what it is
	types   map[string]*types // by the key of a project

	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// Option changes a setting of a new Client.
type Option func(*Client)

// WithBaseURL sets the address of the server. Plain http is accepted only for this machine.
func WithBaseURL(base string) Option { return func(c *Client) { c.base = base } }

// WithCertificate names a PEM file with certificates that are trusted beside those of the system. Empty means none.
func WithCertificate(file string) Option { return func(c *Client) { c.certificate = file } }

// WithTimeout sets the time limit of one HTTP request, 30 seconds without this option.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithWritePause sets the pause between two writes, one second without this option. 0 turns it off.
func WithWritePause(d time.Duration) Option { return func(c *Client) { c.writePause = d } }

// NewFromEnv returns a Client with the token from IDEAMILL_JIRA_TOKEN.
func NewFromEnv(options ...Option) (*Client, error) {
	return New(os.Getenv(TokenVariable), options...)
}

// New returns a Client that uses the token.
func New(token string, options ...Option) (*Client, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("jira: no token: set %s", TokenVariable)
	}
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, fmt.Errorf("jira: the token in %s has characters that no token has", TokenVariable)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(token))
	authorization, secret := "Bearer "+token, token
	if email, key, ok := strings.Cut(token, ":"); ok {
		if email == "" || key == "" {
			return nil, fmt.Errorf("jira: the token in %s must look like email:token for Jira Cloud", TokenVariable)
		}
		authorization, secret = "Basic "+encoded, key
	}
	c := &Client{
		timeout:    defaultTimeout,
		writePause: defaultWritePause,
		authorize:  func(r *http.Request) { r.Header.Set("Authorization", authorization) },
		redact: strings.NewReplacer(
			encoded, "[token]",
			token, "[token]",
			url.QueryEscape(token), "[token]",
			url.PathEscape(token), "[token]",
			secret, "[token]", // without the email
			url.QueryEscape(secret), "[token]",
			url.PathEscape(secret), "[token]",
		).Replace,
		writing: make(chan struct{}, 1),
		types:   map[string]*types{},
		now:     time.Now,
		sleep:   sleep,
	}
	for _, option := range options {
		option(c)
	}
	if c.timeout <= 0 {
		return nil, errors.New("jira: the time limit must be more than 0")
	}
	var err error
	if c.server, err = ServerName(c.base); err != nil {
		return nil, err
	}
	c.base = strings.TrimRight(c.base, "/")
	transport, err := newTransport(c.certificate)
	if err != nil {
		return nil, err
	}
	c.http = &http.Client{CheckRedirect: checkRedirect, Transport: transport}
	return c, nil
}

// Check finds what is wrong with an address and a file of certificates. It needs no token and makes no call.
// An empty address is fine: then nobody can publish to Jira.
func Check(base, certificate string) error {
	if base != "" {
		if _, err := ServerName(base); err != nil {
			return err
		}
	}
	_, err := newTransport(certificate)
	return err
}

// newTransport trusts the certificates of the file beside those of the system. They are always checked.
func newTransport(certificate string) (http.RoundTripper, error) {
	if certificate == "" {
		return http.DefaultTransport, nil
	}
	data, err := os.ReadFile(certificate)
	if err != nil {
		return nil, fmt.Errorf("jira: read the file of the private certificate: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool() // a system without any
	}
	if !pool.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("jira: %s holds no certificate in the format PEM", certificate)
	}
	standard, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("jira: the private certificate cannot be used with this transport")
	}
	transport := standard.Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return transport, nil
}

// ServerName returns how the names of the projects on a server begin: jira: and its host, the port unless it is the
// usual one, and the path if Jira is below one. The address is not repeated in the errors, because an address can
// hold a password.
func ServerName(base string) (string, error) {
	if base == "" {
		return "", errors.New("jira: no address of the server is set")
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("jira: the address of the server must look like https://example.atlassian.net")
	}
	ip := net.ParseIP(u.Hostname())
	local := strings.EqualFold(u.Hostname(), "localhost") || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("jira: the address of the server must start with https://, or the token could be read on the way")
	}
	const project = "/KEY" // stands for any
	path := strings.TrimRight(u.Path, "/")
	host := "jira:" + strings.ToLower(u.Hostname())
	usual := u.Port() == "" || u.Port() == map[string]string{"https": "443", "http": "80"}[u.Scheme]
	// The host alone is not enough if it has no dot, see issue.IsJira.
	if usual && issue.IsJira(host+project) {
		host += path
	} else {
		host += ":" + port(u) + path
	}
	if !issue.IsJira(host + project) {
		return "", errors.New("jira: the address of the server needs a name or an IPv4 address, and a path of plain characters")
	}
	return host, nil
}

// checkRedirect lets only reads follow a redirect, and only to the same scheme, host and port: the token is in
// a header that net/http would send to every host. In all other cases the redirect itself is the answer,
// which failure turns into an error.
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
	what   string // for errors, such as "create an issue in jira:example.atlassian.net/SHOP"
	method string
	path   string // below the address of the server, already escaped
	body   any
	// anonymous leaves the token out, to see what everybody sees.
	anonymous bool
}

func (r request) writes() bool { return r.method != http.MethodGet }

// answer is what came back, whatever the status.
type answer struct {
	status  int
	header  http.Header
	body    []byte
	bodyErr error // why the body could not be read
}

// do sends the request and decodes the answer into result, unless that is nil: many writes have an empty answer.
// The request is sent again only after Jira said that it refused it because of a limit.
func (c *Client) do(ctx context.Context, r request, result any) error {
	a, err := c.send(ctx, r)
	if err != nil {
		return err
	}
	if err = a.bodyErr; err == nil && result != nil {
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
		if a.status >= 200 && a.status < 300 {
			return a, nil
		}
		if a.status != http.StatusTooManyRequests {
			return answer{}, c.failure(r, a)
		}
		wait := c.limitWait(a)
		if wait > maxLimitWait-waited { // a sum could overflow
			return answer{}, c.fail(r.what, a.status, fmt.Sprintf(
				"Jira's limit is reached, and it asks to wait %s; try again after that", wait.Round(time.Second)), ErrLimit)
		}
		if err := c.sleep(ctx, wait); err != nil {
			return answer{}, c.fail(r.what, a.status, "stopped while waiting for Jira's limit; nothing was carried out", ErrLimit, err)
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

	// Without a connection nothing can have reached Jira.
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
	if !r.anonymous {
		c.authorize(req)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ideamill")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Atlassian-Token", "no-check") // Data Center can take a write for one of another page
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
		return fmt.Sprintf("Jira did not answer within %s", c.timeout), limited.Err()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return "the connection to Jira failed: " + err.Error(), nil
}

// limitWait returns how long an answer with the status 429 asks to wait.
func (c *Client) limitWait(a answer) time.Duration {
	if seconds, ok := parseSeconds(a.header.Get("Retry-After")); ok {
		return max(time.Duration(seconds)*time.Second, minLimitWait)
	}
	return maxLimitWait
}

// parseSeconds reads a number that is not negative. Huge ones become smaller, so that a time.Duration can hold them.
func parseSeconds(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) || n < 0 {
		return 0, false
	}
	return min(n, 1<<33), true
}
