package loop

import (
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/session"
)

// stored returns the session with the result in it, as the server stores it.
func stored(s *session.Session, got *Result) *session.Session {
	hash, spec := plan.Hash(got.Plan), plan.HashSpec(got.Spec)
	s.Plan, s.Specs = &got.Plan, map[string]plan.Spec{hash: got.Spec}
	s.DesignCode = map[string]session.DesignCode{hash: got.Code}
	s.Reviews = map[string]session.Review{spec: *got.Review}
	s.Revisions = map[string]session.Revision{spec: got.Revision}
	s.Questions = append(s.Questions, got.Questions...)
	return s
}

// shown is the score of the page.
func shown(t *testing.T, s *session.Session) quality.Report {
	t.Helper()
	rubric, err := quality.Load("")
	if err != nil {
		t.Fatal(err)
	}
	present, ok := s.PresentReview()
	if !ok {
		t.Fatal("there is no review")
	}
	return quality.Check(quality.Input{Session: s}, rubric, review.ForQuality(present))
}

func waiting(r quality.Report) (n int) {
	for _, f := range r.Findings {
		if f.Waits {
			n++
		}
	}
	return n
}

func joined(reviews ...map[string]any) map[string]any {
	all := []session.ReviewFinding{}
	for _, one := range reviews {
		all = append(all, one["findings"].([]session.ReviewFinding)...)
	}
	return map[string]any{"findings": all}
}

func TestAskedFindingWaits(t *testing.T) {
	s := good()
	got, _ := run(t, s, 3, asking("Who may see the mails?"))
	if score := got.Reports[0].Score; score != 96 {
		t.Errorf("the report has %d points", score)
	}
	report := shown(t, stored(s, got))
	if report.Score != 96 || len(report.Findings) != 2 || waiting(report) != 1 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}

	// A finding that asks nothing waits too, if the model that improves asked about it.
	s = good()
	got, _ = run(t, s, 1, lost(3), map[string]any{"questions": []map[string]any{{"finding": 1, "title": "Open", "text": "Who reads them?", "recommended": "As today."}}})
	if report = shown(t, stored(s, got)); report.Score != 88 || len(report.Findings) != 4 || waiting(report) != 1 {
		t.Errorf("asked while improving: score %d with %+v", report.Score, report.Findings)
	}
}

// reworded is the gap of asking, with another question and another quote.
func reworded() map[string]any {
	return map[string]any{"findings": []session.ReviewFinding{{
		Category: quality.Specification, Severity: quality.Major, Place: "R1.1", Quote: "I want mails about dry plants",
		Wrong: "The readers are not named.", Write: "Only the owner.", Asks: "Which people can look at the mails?",
	}}}
}

func TestQuestionsAreNoLoss(t *testing.T) {
	// The improvement corrects one finding and asks about another one. The next review words both gaps anew.
	s := good()
	change := map[string]any{
		"requirements": []requirement{returned(s, func(r *requirement) { r.Name = "Better" })},
		"questions":    []map[string]any{{"finding": 1, "title": "Open", "text": "Who may see the mails?", "recommended": "The owner."}},
	}
	got, _ := run(t, s, 1, lost(3), change, joined(lost(2), reworded()))
	if !got.Changed || got.Spec.Requirements[0].Name != "Better" {
		t.Fatalf("the improvement was lost: stopped by %q", got.Revision.Stop)
	}
	if len(got.Questions) != 1 || got.Revision.Open != 1 {
		t.Errorf("questions %+v, %d open", got.Questions, got.Revision.Open)
	}
	before, after := got.Reports[0].Score, got.Reports[1].Score
	if before != 88 || after != 92 {
		t.Errorf("from %d to %d points, want 88 and 92", before, after)
	}
	// What is stored gives the page the same points as the run had.
	s = stored(s, got)
	if report := shown(t, s); report.Score != after || waiting(report) != 2 {
		t.Errorf("the page shows %d points with %+v", report.Score, report.Findings)
	}

	// After the answer both cost points again.
	s.Questions = nil
	s.Messages = append(s.Messages, session.Message{Role: "person", Text: "Only the owner", At: time.Now()})
	if report := shown(t, s); report.Score != 88 || waiting(report) != 0 {
		t.Errorf("after the answer %d points with %+v", report.Score, report.Findings)
	}
}
