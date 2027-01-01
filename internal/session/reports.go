package session

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"time"

	"github.com/itumor/ideamill/internal/plan"
)

// maxReports is how many reports stay in a session.
const maxReports = 40

// Report is how good one revision of the specification was. A run of improving leaves one of the revision that it started
// from, and one of the best revision if that is another one.
type Report struct {
	Time     time.Time `json:"time"`
	Plan     string    `json:"plan_sha256"`
	SpecHash string    `json:"spec_sha256"`
	Spec     plan.Spec `json:"spec"`

	Score      int              `json:"score"`
	Threshold  int              `json:"threshold"`
	Failed     []string         `json:"failed"`     // names of the mandatory checks that failed
	Categories []CategoryPoints `json:"categories"` // in the order in which they are shown
	Findings   []ReportFinding  `json:"findings"`   // the worst first
	Reviewed   bool             `json:"reviewed"`   // the findings of the independent reviewer are among them
}

// CategoryPoints is what one category of the score got, as in quality.Category.
type CategoryPoints struct {
	Name    string `json:"name"`
	Points  int    `json:"points"`
	Of      int    `json:"of"`
	Counted bool   `json:"counted"`
}

// ReportFinding is one reason why points were lost, as in quality.Finding.
type ReportFinding struct {
	Category string `json:"category"`
	Severity string `json:"severity"`
	Place    string `json:"place"`
	Evidence string `json:"evidence"`
	Wrong    string `json:"wrong"`
	Write    string `json:"write"`
	Lost     int    `json:"lost"`
}

// Key identifies the revision by its plan and its specification, because an improvement can change only a ticket, and then
// the specification stays equal.
func (r Report) Key() string {
	sum := sha256.Sum256([]byte(r.Plan + "\x00" + r.SpecHash))
	return hex.EncodeToString(sum[:])
}

// AddReport stores a report under its key. One with a review is not replaced by one of the same revision without.
func (s *Session) AddReport(r Report) {
	key := r.Key()
	if s.Reports[key].Reviewed && !r.Reviewed {
		return
	}
	if s.Reports == nil {
		s.Reports = map[string]Report{}
	}
	s.Reports[key] = r
}

// ReportsByAge returns the keys of the reports, the newest first.
func (s *Session) ReportsByAge() []string {
	return slices.SortedFunc(maps.Keys(s.Reports), func(a, b string) int {
		return cmp.Or(s.Reports[b].Time.Compare(s.Reports[a].Time), cmp.Compare(a, b))
	})
}

// keepNewestReports drops the oldest ones above the limit.
func (s *Session) keepNewestReports() {
	keys := s.ReportsByAge()
	for _, key := range keys[min(len(keys), maxReports):] {
		delete(s.Reports, key)
	}
}
