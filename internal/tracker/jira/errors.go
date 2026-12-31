package jira

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

// The kinds of errors that all trackers share, and two of this package.
var (
	ErrToken          = issue.ErrToken
	ErrLimit          = issue.ErrLimit
	ErrOutcomeUnknown = issue.ErrOutcomeUnknown
	// ErrNoRepo means that Jira shows no project with that key. It does not tell a wrong key from a private project.
	ErrNoRepo = errors.New("Jira shows no such project")
	// ErrOtherServer means that a project is not on the server of the Client. No call was made.
	ErrOtherServer = errors.New("the project is not on this Jira server")
)

// Error is a call that failed. Use errors.Is with the errors above and with those of package context.
type Error = issue.Error

// fail makes every Error of this package, so that the token is taken out in one place.
func (c *Client) fail(call string, status int, message string, kinds ...error) *Error {
	e := &Error{Tracker: "Jira", Call: c.redact(call), Status: status, Message: shorten(c.redact(message))}
	for _, kind := range kinds {
		if kind != nil {
			e.Kinds = append(e.Kinds, kind)
		}
	}
	return e
}

// failure turns an answer without a 2xx status into an error.
func (c *Client) failure(r request, a answer) *Error {
	var said struct {
		Messages []string       `json:"errorMessages"`
		Errors   map[string]any `json:"errors"` // a text by the id of a field
	}
	_ = json.Unmarshal(a.body, &said) // an answer that is not JSON is only its status
	details := said.Messages
	for _, field := range slices.Sorted(maps.Keys(said.Errors)) {
		if text, ok := said.Errors[field].(string); ok {
			details = append(details, field+": "+text)
		}
	}

	var message string
	var kinds []error
	switch {
	case a.status == http.StatusUnauthorized:
		message = "Jira does not accept the token: check " + TokenVariable + ", which is email:token for Cloud and a personal access token for Data Center"
		kinds = append(kinds, ErrToken)
	case a.status >= 300 && a.status < 400:
		message = "Jira sent the call to " + redirectTarget(a) + ", which is not followed"
		if r.writes() && a.status != http.StatusTemporaryRedirect && a.status != http.StatusPermanentRedirect {
			kinds = append(kinds, ErrOutcomeUnknown) // only 307 and 308 ask to send the same write again
		}
	case a.status >= 500 || a.status == http.StatusRequestTimeout:
		message = "Jira has a problem"
		if r.writes() {
			kinds = append(kinds, ErrOutcomeUnknown)
		}
	case a.status == http.StatusForbidden:
		message = "the token may not do this"
	case a.status == http.StatusNotFound:
		message = "not found, or the token may not see it"
	default:
		message = "Jira refused the call"
	}
	if len(details) > 0 {
		message += ": " + strings.Join(details, ", ")
	}
	return c.fail(r.what, a.status, message, kinds...)
}

func redirectTarget(a answer) string {
	if u, err := url.Parse(a.header.Get("Location")); err == nil && u.Host != "" {
		return u.Host
	}
	return "another address"
}

// unreadable is the error for a 2xx status with an answer that cannot be used.
// After a write the caller must not try again: Jira most likely carried it out.
func (c *Client) unreadable(r request, a answer, err error) *Error {
	var kinds []error
	if r.writes() {
		kinds = append(kinds, ErrOutcomeUnknown)
	}
	message := err.Error()
	if inner := (*Error)(nil); errors.As(err, &inner) {
		message = inner.Message
		kinds = append(kinds, inner.Kinds...)
	}
	return c.fail(r.what, a.status, "cannot read the answer of Jira: "+message, kinds...)
}

// shorten makes one line of at most 500 characters.
func shorten(s string) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > 500 {
		return string(runes[:500]) + "..."
	}
	return string(runes)
}
