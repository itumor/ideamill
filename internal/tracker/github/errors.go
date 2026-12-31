package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

var (
	// ErrToken means that GitHub does not accept the token.
	ErrToken = errors.New("GitHub does not accept the token")
	// ErrLimit means that a limit of GitHub refused the call and did not end in time. The call was not carried out.
	ErrLimit = errors.New("GitHub's limit is reached")
	// ErrOutcomeUnknown means that a write was sent, and that nobody knows whether GitHub carried it out.
	// Look at GitHub before you send it again.
	ErrOutcomeUnknown = errors.New("it is not known whether GitHub carried this out")
)

// Error is a call that failed. Use errors.Is with the errors above and with those of package context.
type Error struct {
	Call    string // what was tried
	Status  int    // HTTP status, 0 without an answer
	Message string // why it failed

	exists bool // GitHub says that the thing is there already
	kinds  []error
}

func (e *Error) Error() string {
	text := "github: " + e.Call + ": " + e.Message
	if e.Status != 0 {
		text += fmt.Sprintf(" (status %d)", e.Status)
	}
	if errors.Is(e, ErrOutcomeUnknown) {
		text += "; " + ErrOutcomeUnknown.Error() + ", so look there before you send it again"
	}
	return text
}

// Unwrap returns what errors.Is can find.
func (e *Error) Unwrap() []error { return e.kinds }

// fail makes every Error of this package, so that the token is taken out in one place.
func (c *Client) fail(call string, status int, message string, kinds ...error) *Error {
	e := &Error{Call: c.redact(call), Status: status, Message: shorten(c.redact(message))}
	for _, kind := range kinds {
		if kind != nil {
			e.kinds = append(e.kinds, kind)
		}
	}
	return e
}

// failure turns an answer without a 2xx status into an error.
func (c *Client) failure(r request, a answer) *Error {
	var said struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"` // objects or plain texts
	}
	_ = json.Unmarshal(a.body, &said) // an answer that is not JSON is only its status
	details := []string{}
	if said.Message != "" {
		details = append(details, said.Message)
	}
	exists := false
	for _, raw := range said.Errors {
		var text string
		var item struct{ Field, Code, Message string }
		if json.Unmarshal(raw, &text) != nil && json.Unmarshal(raw, &item) == nil {
			exists = exists || item.Code == "already_exists"
			text = strings.TrimSpace(item.Field + " " + item.Code + " " + item.Message)
		}
		if text != "" {
			details = append(details, text)
		}
	}

	var message string
	var kinds []error
	switch {
	case a.status == http.StatusUnauthorized:
		message = "GitHub does not accept the token: check " + TokenVariable
		kinds = append(kinds, ErrToken)
	case a.status >= 300 && a.status < 400:
		message = "GitHub sent the call to " + redirectTarget(a) + ", which is not followed; the repo may have a new name"
		if r.writes() && a.status != http.StatusTemporaryRedirect && a.status != http.StatusPermanentRedirect {
			kinds = append(kinds, ErrOutcomeUnknown) // only 307 and 308 ask to send the same write again
		}
	case a.status >= 500 || a.status == http.StatusRequestTimeout:
		message = "GitHub has a problem"
		if r.writes() {
			kinds = append(kinds, ErrOutcomeUnknown)
		}
	case a.status == http.StatusForbidden:
		message = "the token may not do this"
	case a.status == http.StatusNotFound:
		message = "not found, or the token may not see it"
	default:
		message = "GitHub refused the call"
	}
	if len(details) > 0 {
		message += ": " + strings.Join(details, ", ")
	}
	e := c.fail(r.what, a.status, message, kinds...)
	e.exists = exists
	return e
}

func redirectTarget(a answer) string {
	if u, err := url.Parse(a.header.Get("Location")); err == nil && u.Host != "" {
		return u.Host
	}
	return "another address"
}

// unreadable is the error for a 2xx status with an answer that cannot be used.
// After a write the caller must not try again: GitHub most likely carried it out.
func (c *Client) unreadable(r request, a answer, err error) *Error {
	var kinds []error
	if r.writes() {
		kinds = append(kinds, ErrOutcomeUnknown)
	}
	message := err.Error()
	if inner := (*Error)(nil); errors.As(err, &inner) {
		message = inner.Message
		kinds = append(kinds, inner.kinds...)
	}
	return c.fail(r.what, a.status, "cannot read the answer of GitHub: "+message, kinds...)
}

// shorten makes one line of at most 500 characters.
func shorten(s string) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > 500 {
		return string(runes[:500]) + "..."
	}
	return string(runes)
}
