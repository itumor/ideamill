// Package speech turns a recording into text with a whisper.cpp server.
//
// The interface of that server is in docs/reference/whisper.md.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// StartCommand starts a server at the default address of Ideamill.
const StartCommand = "whisper-server -m ggml-base.bin -l auto --port 8178"

// Timeout is the limit for one recording. A long one takes minutes on a slow machine.
const Timeout = 10 * time.Minute

const (
	dialTimeout  = 5 * time.Second
	probeTimeout = time.Second
	maxAnswer    = 1 << 20
)

var (
	// ErrRemote means that the address is outside this machine.
	ErrRemote = errors.New("the whisper server is outside this machine")
	// ErrNotWAV means that the recording is not a WAV file that the server can read.
	ErrNotWAV = errors.New("the recording is no readable WAV file")
	// ErrAway means that no server answers at the address.
	ErrAway = errors.New("the whisper server does not answer")
	// ErrTimeout means that the server took longer than Timeout.
	ErrTimeout = errors.New("the whisper server took too long")
)

// Client talks to one whisper.cpp server.
type Client struct {
	base    *url.URL
	http    *http.Client
	timeout time.Duration
}

// New makes a client for the server at address, such as http://127.0.0.1:8178.
// Unless remote is true, it refuses an address that is neither localhost nor a
// loopback IP, because recordings must not leave this machine by accident.
func New(address string, remote bool) (*Client, error) {
	u, err := url.Parse(address)
	// The address is not repeated in this error: it may hold a password.
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("the address of the whisper server must look like http://127.0.0.1:8178")
	}
	if !remote && !loopback(u.Hostname()) {
		return nil, fmt.Errorf("%w: %s", ErrRemote, u.Host)
	}
	return &Client{
		base:    u,
		timeout: Timeout,
		http: &http.Client{
			// No proxy: it would see the recording. No kept connections: one that
			// the server closed meanwhile would look like a server that is away.
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: dialTimeout}).DialContext,
				TLSHandshakeTimeout: dialTimeout,
				DisableKeepAlives:   true,
			},
			// A redirect could lead the recording to another machine.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// Address is where the client looks for the server.
func (c *Client) Address() string { return c.base.String() }

// Answers reports whether a server answers now. It takes a second at most.
func (c *Client) Answers(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.JoinPath("/").String(), nil)
	if err != nil {
		return false
	}
	res, err := c.http.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return true
}

// Transcribe returns the text of a WAV recording, empty for silence. Its errors
// never contain a part of the recording or of the answer.
func (c *Client) Transcribe(ctx context.Context, wav []byte) (string, error) {
	if !isWAV(wav) {
		return "", ErrNotWAV
	}
	body, contentType, err := form(wav)
	if err != nil {
		return "", fmt.Errorf("pack the recording: %w", err)
	}
	limited, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodPost, c.base.JoinPath("inference").String(), body)
	if err != nil {
		return "", fmt.Errorf("ask the whisper server: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	res, err := c.http.Do(req)
	if err != nil {
		return "", callError(ctx, limited, err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest:
		return "", ErrNotWAV
	default:
		return "", fmt.Errorf("the whisper server answered with status %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return "", callError(ctx, limited, err)
	}
	if len(b) > maxAnswer {
		return "", fmt.Errorf("the whisper server answered with more than %d bytes", maxAnswer)
	}
	var answer struct {
		Text *string `json:"text"`
	}
	if json.Unmarshal(b, &answer) != nil || answer.Text == nil {
		return "", errors.New("the whisper server answered without a text")
	}
	return clean(*answer.Text), nil
}

// callError tells apart why a call failed: the caller gave up, the time was
// over, or the server is away.
func callError(caller, limited context.Context, err error) error {
	switch {
	case caller.Err() != nil:
		return fmt.Errorf("ask the whisper server: %w", caller.Err())
	case limited.Err() != nil:
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	}
	return fmt.Errorf("%w: %w", ErrAway, err)
}

func isWAV(b []byte) bool {
	return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE"
}

func form(wav []byte) (io.Reader, string, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	err := errors.Join(w.WriteField("response_format", "json"), w.WriteField("language", "auto"))
	if err != nil {
		return nil, "", err
	}
	file, err := w.CreateFormFile("file", "recording.wav")
	if err != nil {
		return nil, "", err
	}
	if _, err := file.Write(wav); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &b, w.FormDataContentType(), nil
}

// noSpeech matches what whisper writes for silence and noise, such as
// [BLANK_AUDIO] or (silence): one pair of brackets and nothing else.
var noSpeech = regexp.MustCompile(`^(\[[^\[\]]*\]|\([^()]*\))$`)

// lineBreak matches a line break with the white space around it. Whisper breaks
// lines between its segments, also in the middle of a sentence.
var lineBreak = regexp.MustCompile(`\s*[\r\n]\s*`)

func clean(text string) string {
	text = lineBreak.ReplaceAllString(strings.TrimSpace(text), " ")
	if noSpeech.MatchString(text) {
		return ""
	}
	return text
}
