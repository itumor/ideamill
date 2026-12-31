package gitlab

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
	// ErrNoRepo means that GitLab shows no project with that name. It does not tell a wrong name from a private project.
	ErrNoRepo = errors.New("GitLab shows no such project")
	// ErrOtherServer means that a project is not on the server of the Client. No call was made.
	ErrOtherServer = errors.New("the project is not on this GitLab server")
)

// Error is a call that failed. Use errors.Is with the errors above and with those of package context.
type Error = issue.Error

// fail makes every Error of this package, so that the token is taken out in one place.
func (c *Client) fail(call string, status int, message string, kinds ...error) *Error {
	e := &Error{Tracker: "GitLab", Call: c.redact(call), Status: status, Message: shorten(c.redact(message))}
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
		Message     any    `json:"message"` // a text, or lists of texts by the name of a field
		Error       any    `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(a.body, &said) // an answer that is not JSON is only its status
	details := slices.DeleteFunc(append(append(textsIn(said.Message), textsIn(said.Error)...), said.Description),
		func(text string) bool { return text == "" })

	var message string
	var kinds []error
	switch {
	case a.status == http.StatusUnauthorized:
		message = "GitLab does not accept the token: check " + TokenVariable
		kinds = append(kinds, ErrToken)
	case a.status >= 300 && a.status < 400:
		message = "GitLab sent the call to " + redirectTarget(a) + ", which is not followed; the project may have a new name"
		if r.writes() && a.status != http.StatusTemporaryRedirect && a.status != http.StatusPermanentRedirect {
			kinds = append(kinds, ErrOutcomeUnknown) // only 307 and 308 ask to send the same write again
		}
	case a.status >= 500 || a.status == http.StatusRequestTimeout:
		message = "GitLab has a problem"
		if r.writes() {
			kinds = append(kinds, ErrOutcomeUnknown)
		}
	case a.status == http.StatusForbidden:
		message = "the token may not do this"
	case a.status == http.StatusNotFound:
		message = "not found, or the token may not see it"
	default:
		message = "GitLab refused the call"
	}
	if len(details) > 0 {
		message += ": " + strings.Join(details, ", ")
	}
	e := c.fail(r.what, a.status, message, kinds...)
	// 409, or 400 for a label that a group above the project has.
	e.Exists = a.status == http.StatusConflict ||
		a.status == http.StatusBadRequest && slices.ContainsFunc(details, func(text string) bool { return strings.Contains(text, "already exists") })
	return e
}

// textsIn returns the texts in a value of JSON.
func textsIn(value any) []string {
	var texts []string
	switch v := value.(type) {
	case string:
		texts = append(texts, v)
	case []any:
		for _, item := range v {
			texts = append(texts, textsIn(item)...)
		}
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(v)) {
			for _, text := range textsIn(v[name]) {
				texts = append(texts, name+" "+text)
			}
		}
	}
	return texts
}

func redirectTarget(a answer) string {
	if u, err := url.Parse(a.header.Get("Location")); err == nil && u.Host != "" {
		return u.Host
	}
	return "another address"
}

// unreadable is the error for a 2xx status with an answer that cannot be used.
// After a write the caller must not try again: GitLab most likely carried it out.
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
	return c.fail(r.what, a.status, "cannot read the answer of GitLab: "+message, kinds...)
}

// shorten makes one line of at most 500 characters.
func shorten(s string) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > 500 {
		return string(runes[:500]) + "..."
	}
	return string(runes)
}
