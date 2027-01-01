package server

import (
	"errors"
	"net/http"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/session"
)

var errNoRubric = errors.New("the rubric cannot be used")

func init() {
	register(func(s *Server) {
		// Run has refused a rubric that cannot be used already.
		if rubric, err := quality.Load(s.cfg.Rubric); err == nil {
			s.rubric = &rubric
		}
		s.handle("GET /api/sessions/{id}/quality", s.getQuality)
	})
}

// qualityReport is the score of the present plan with its specification. All of it comes from one reading of the session.
type qualityReport struct {
	Hash     string `json:"plan_sha256"`
	SpecHash string `json:"spec_sha256"`
	quality.Report
	// ReviewOutdated says that the last review was for an older text, so nobody should trust the points.
	ReviewOutdated bool `json:"review_outdated"`

	Checks []quality.Mandatory `json:"checks"` // all of them, also those that pass
}

// getQuality computes the report anew at each call and stores nothing.
func (s *Server) getQuality(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	report, err := s.qualityOf(sess)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// qualityOf scores the present specification, with the findings of its review if there is one.
func (s *Server) qualityOf(sess *session.Session) (qualityReport, error) {
	if sess.Plan == nil {
		return qualityReport{}, errNoPlan
	}
	hash := planHash(sess)
	spec, ok := sess.Specs[hash]
	if !ok {
		return qualityReport{}, errNoSpec
	}
	if s.rubric == nil {
		return qualityReport{}, errNoRubric
	}
	present, _ := sess.PresentReview() // none has no findings
	return qualityReport{
		Hash: hash, SpecHash: plan.HashSpec(spec),
		Report:         quality.Check(quality.Input{Session: sess}, *s.rubric, review.ForQuality(present)),
		ReviewOutdated: sess.ReviewOutdated(),
		Checks:         quality.MandatoryChecks(sess, s.rubric),
	}, nil
}

func writeQualityError(w http.ResponseWriter, err error) {
	if errors.Is(err, errNoRubric) {
		writeError(w, http.StatusInternalServerError, "Correct the file that --rubric names and start Ideamill again.")
		return
	}
	writePlanError(w, err)
}
