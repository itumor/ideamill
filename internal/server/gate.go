package server

import (
	"strings"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

// notReadyError has the reasons for which no ticket of a session goes to a factory.
type notReadyError struct {
	reasons []quality.Reason
	lacking lacking // the same in numbers
}

func (e *notReadyError) Error() string { return "the specification is not ready: " + textOf(e.reasons) }

// textOf returns the reasons as sentences in one line.
func textOf(reasons []quality.Reason) string { return strings.Join(textsOf(reasons), " ") }

func textsOf(reasons []quality.Reason) []string {
	texts := []string{}
	for _, reason := range reasons {
		texts = append(texts, reason.Text)
	}
	return texts
}

// reasonsAgainst returns what quality.Ready finds, or nothing if the server has no gate.
func (s *Server) reasonsAgainst(v *session.Session) []quality.Reason {
	if !s.gated {
		return nil
	}
	return quality.Ready(v, s.rubric)
}

// checkReady is the check of a tracker.ReleaseRequest.
func (s *Server) checkReady(v *session.Session) error {
	if reasons := s.reasonsAgainst(v); len(reasons) > 0 {
		return &notReadyError{reasons, s.lackingOf(v, decisionsOf(v).count())}
	}
	return nil
}

// publishWarning says that the issues can be published, but not released. It is empty if they can be.
func (s *Server) publishWarning(v *session.Session) string {
	reasons := s.reasonsAgainst(v)
	if len(reasons) == 0 {
		return ""
	}
	return "The specification is not ready. The issues can be published, but no factory gets a ticket before this is corrected: " + textOf(reasons)
}

// exportFiles returns the files of openSpecFiles for everything that leaves Ideamill. A specification that is not ready
// says in proposal.md that it is a draft. A plan without a specification has nothing that could be ready, so its files
// stay as they are.
func (s *Server) exportFiles(v *session.Session) ([]openspec.File, error) {
	files, err := openSpecFiles(v)
	if err != nil {
		return nil, err
	}
	if _, ok := v.Specs[planHash(v)]; !ok {
		return files, nil
	}
	return openspec.Draft(files, textsOf(s.reasonsAgainst(v)), v.Code[v.Repo].Specs)
}
