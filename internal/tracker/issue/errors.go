package issue

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrToken means that the tracker does not accept the token.
	ErrToken = errors.New("the tracker does not accept the token")
	// ErrLimit means that a limit of the tracker refused the call and did not end in time. The call was not carried out.
	ErrLimit = errors.New("the limit of the tracker is reached")
	// ErrOutcomeUnknown means that a write was sent, and that nobody knows whether the tracker carried it out.
	// Look there before you send it again.
	ErrOutcomeUnknown = errors.New("it is not known whether the tracker carried this out")
)

// FieldsError names what a project wants of a new issue and Ideamill cannot give. Nothing was written.
type FieldsError struct {
	Repo   string
	Fields []string // each with its reason, in the words of the project
}

func (e *FieldsError) Error() string {
	return "Ideamill cannot create issues in " + e.Repo + ": " + strings.Join(e.Fields, "; ")
}

// Error is a call that failed. Use errors.Is with the errors above and with those of package context.
type Error struct {
	Tracker string // GitHub, GitLab or Jira
	Call    string // what was tried
	Status  int    // HTTP status, 0 without an answer
	Message string // why it failed

	Exists bool    // the tracker says that the thing is there already
	Kinds  []error // what errors.Is can find
}

func (e *Error) Error() string {
	text := strings.ToLower(e.Tracker) + ": " + e.Call + ": " + e.Message
	if e.Status != 0 {
		text += fmt.Sprintf(" (status %d)", e.Status)
	}
	if errors.Is(e, ErrOutcomeUnknown) {
		text += "; it is not known whether " + e.Tracker + " carried this out, so look there before you send it again"
	}
	return text
}

// Unwrap returns what errors.Is can find.
func (e *Error) Unwrap() []error { return e.Kinds }
