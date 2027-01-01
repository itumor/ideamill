package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/session"
)

// reviewer gives the same answer to every question, or an error.
type reviewer struct {
	answer string
	err    error
}

func (r reviewer) Complete(context.Context, llm.Request) (json.RawMessage, error) {
	return json.RawMessage(r.answer), r.err
}

const findsNothing = `{"findings": []}`

func goodSpecifications(t *testing.T) []Specification {
	t.Helper()
	specs, err := Specifications()
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatal("there is no good specification")
	}
	return specs
}

func plantInto(t *testing.T, provider llm.Provider, specs ...Specification) *Defects {
	t.Helper()
	found, err := PlantDefects(t.Context(), specs, provider)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func countOf(t *testing.T, d *Defects, kind string) Defect {
	t.Helper()
	i := slices.IndexFunc(d.Kinds, func(k Defect) bool { return k.Kind == kind })
	if i < 0 {
		t.Fatalf("the report has no %s", kind)
	}
	return d.Kinds[i]
}

func embeddedRubric(t *testing.T) quality.Rubric {
	t.Helper()
	rubric, err := quality.Load("")
	if err != nil {
		t.Fatal(err)
	}
	return rubric
}

func TestRemovedRequirementIsFoundByGo(t *testing.T) {
	rubric := embeddedRubric(t)
	for _, s := range goodSpecifications(t) {
		good, err := findByGo(t.Context(), s, rubric)
		if err != nil {
			t.Fatal(err)
		}
		all := len(s.Spec.Requirements)
		about, err := removeRequirement(&s)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Spec.Requirements) != all-1 {
			t.Fatalf("%s has %d of %d requirements left", s.Name, len(s.Spec.Requirements), all)
		}
		found, err := findByGo(t.Context(), s, rubric)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(good, about.fitsGo) {
			t.Errorf("%s: the good specification has the finding already", s.Name)
		}
		if !slices.ContainsFunc(found, about.fitsGo) {
			t.Errorf("%s: Go does not find the removed requirement: %+v", s.Name, found)
		}
	}
}

func TestGoFindsPlantedDefects(t *testing.T) {
	specs := goodSpecifications(t)
	found := plantInto(t, reviewer{answer: findsNothing}, specs...)
	for _, kind := range []string{
		RequirementRemoved, CriterionChanged, ScenarioWithoutResult, Double, TicketWithoutRequirement, WrongQuote,
		InventedScope, VagueCriterion, NoWayBack,
	} {
		if got := countOf(t, found, kind); got.Planted != len(specs) || got.FoundByGo != got.Planted || len(got.Missed) > 0 {
			t.Errorf("%s: %+v, want that Go finds all of %d", kind, got, len(specs))
		}
	}
	if got := countOf(t, found, Contradiction); got.Planted != len(specs) {
		t.Errorf("the contradiction was planted %d times, want %d", got.Planted, len(specs))
	}
}

func TestGoodSpecificationsHaveNoBlocker(t *testing.T) {
	rubric := embeddedRubric(t)
	for _, s := range goodSpecifications(t) {
		findings, possible, err := lookAt(t.Context(), s, goodReview, nil)
		if err != nil || !possible {
			t.Fatalf("%s: no review: possible %v, %v", s.Name, possible, err)
		}
		report := quality.Check(quality.Input{Session: s.session()}, rubric, review.ForQuality(session.Review{Findings: findings}))
		if len(report.Failed) > 0 || report.Score < report.Threshold {
			t.Errorf("%s has %d points and the blockers %q", s.Name, report.Score, report.Failed)
		}
		byGo, err := findByGo(t.Context(), s, rubric)
		if err != nil || len(byGo) > 0 {
			t.Errorf("%s: Go finds something in a good specification: %+v, %v", s.Name, byGo, err)
		}
	}
}

func TestMissedContradictionCountsAsMissed(t *testing.T) {
	s := goodSpecifications(t)[0]
	got := countOf(t, plantInto(t, nil, s), Contradiction)
	if got.FoundByReviewer == nil || *got.FoundByReviewer != 1 || len(got.Missed) != 0 {
		t.Fatalf("with the recorded answer: %+v, want it found", got)
	}

	s.Reviews[Contradiction] = json.RawMessage(findsNothing)
	found := plantInto(t, nil, s)
	got = countOf(t, found, Contradiction)
	if got.FoundByReviewer == nil || *got.FoundByReviewer != 0 || got.NotReviewed != 0 || !slices.Equal(got.Missed, []string{s.Name}) {
		t.Errorf("the reviewer says nothing: %+v, want it missed", got)
	}
	var out bytes.Buffer
	if err := (Report{Defects: found}).Print(&out); err != nil {
		t.Fatal(err)
	}
	if want := "contradiction: missed in " + s.Name; !strings.Contains(out.String(), want) {
		t.Errorf("the output does not say %q:\n%s", want, out.String())
	}
}

func TestOnlyFittingFindingsCount(t *testing.T) {
	s := goodSpecifications(t)[0]
	about, err := contradict(&s)
	if err != nil {
		t.Fatal(err)
	}
	last := s.Spec.Requirements[len(s.Spec.Requirements)-1]
	first, other := s.Spec.Requirements[0], s.Spec.Requirements[1]
	result, denied := first.Scenarios[0].Then[0], last.Scenarios[0].Then[0]
	for name, tt := range map[string]struct {
		finding session.ReviewFinding
		want    bool
	}{
		"both sides":       {session.ReviewFinding{Place: last.ID, Quote: last.Text, Against: first.Text}, true},
		"the other way":    {session.ReviewFinding{Place: first.ID, Quote: first.Text, Against: last.Text}, true},
		"with Markdown":    {session.ReviewFinding{Quote: "- **THEN** " + first.Scenarios[0].Then[0], Against: last.Text}, true},
		"only one side":    {session.ReviewFinding{Place: last.ID, Quote: last.Text}, false},
		"another sentence": {session.ReviewFinding{Place: last.ID, Quote: last.Text, Against: other.Text}, false},
		"both results":     {session.ReviewFinding{Quote: denied, Against: result}, true},
		"two of the new":   {session.ReviewFinding{Place: last.ID, Quote: denied, Against: last.Text}, false},
		"new, swapped":     {session.ReviewFinding{Place: last.ID, Quote: last.Text, Against: "- **THEN** " + denied}, false},
		"two of the old":   {session.ReviewFinding{Place: first.ID, Quote: result, Against: first.Text}, false},
		"one result twice": {session.ReviewFinding{Place: first.ID, Quote: result, Against: result}, false},
		"new result twice": {session.ReviewFinding{Place: last.ID, Quote: denied, Against: denied}, false},
	} {
		if got := about.fitsReview(tt.finding); got != tt.want {
			t.Errorf("%s: got %v", name, got)
		}
	}

	// What the reviewer says of the good specification too is not about the defect.
	s = goodSpecifications(t)[0]
	const same = `{"findings": [{"category": "design", "severity": "minor", "place": "Design", "quote": "The log has a line for each cancelled trip", "against": "", "wrong": "No rollback", "write": "Write how to undo it", "asks": ""}]}`
	found := plantInto(t, reviewer{answer: same}, s)
	if n := found.Specifications[0].FalseFindings; n == nil || *n != 1 {
		t.Fatalf("the finding about %s does not count as one without a reason", s.Name)
	}
	if got := countOf(t, found, NoWayBack); got.FoundByReviewer == nil || *got.FoundByReviewer != 0 {
		t.Errorf("a finding that the good specification has too counts: %+v", got)
	}
}

func TestDoubleNeedsBothCopies(t *testing.T) {
	for _, s := range goodSpecifications(t) {
		about, err := doubleRequirement(&s)
		if err != nil {
			t.Fatal(err)
		}
		first, again := s.Spec.Requirements[0], s.Spec.Requirements[len(s.Spec.Requirements)-1]
		step := first.Scenarios[0]
		for name, tt := range map[string]struct {
			quote, against string
			want           bool
		}{
			"the same text":             {first.Text, again.Text, true},
			"the same result":           {step.Then[0], "- **THEN** " + step.Then[0], true},
			"both names":                {again.Name, first.Name, true},
			"only one quote":            {again.Text, "", false},
			"one name twice":            {again.Name, again.Name, false},
			"a text and its own WHEN":   {first.Text, step.When[0], false},
			"a name and its own text":   {again.Name, again.Text, false},
			"a WHEN that others have":   {step.When[0], step.When[0], false},
			"a text of another feature": {s.Spec.Requirements[1].Text, s.Spec.Requirements[1].Text, false},
		} {
			if got := about.fitsReview(session.ReviewFinding{Place: again.ID, Quote: tt.quote, Against: tt.against}); got != tt.want {
				t.Errorf("%s, %s: got %v", s.Name, name, got)
			}
		}
	}
}

func TestReviewWithoutAnswerIsNoMiss(t *testing.T) {
	s := goodSpecifications(t)[0]
	found := plantInto(t, reviewer{err: errors.New("no network")}, s)
	if got := countOf(t, found, Contradiction); got.FoundByReviewer != nil || got.NotReviewed != 1 || len(got.Missed) > 0 {
		t.Errorf("got %+v, want it unknown", got)
	}
	if found.Specifications[0].FalseFindings != nil || len(found.Errors) == 0 || !strings.Contains(found.Errors[0], "no network") {
		t.Errorf("the report does not say that the review failed: %+v", found)
	}

	delete(s.Reviews, Double)
	if got := plantInto(t, nil, s).Errors; len(got) != 1 || !strings.Contains(got[0], Double) {
		t.Errorf("a missing recorded answer gives the errors %q", got)
	}
}

func TestPlantingLeavesTheGoodSpecification(t *testing.T) {
	s := goodSpecifications(t)[0]
	before := plan.Hash(s.Plan) + plan.HashSpec(s.Spec) + s.Evidence[0].Quote
	plantInto(t, nil, s)
	if after := plan.Hash(s.Plan) + plan.HashSpec(s.Spec) + s.Evidence[0].Quote; after != before {
		t.Error("a planted defect changed the good specification")
	}
}

func TestCompareDefects(t *testing.T) {
	of := func(byGo, byReviewer, wrong int) Report {
		return Report{Cases: []Result{{Name: "a"}}, Defects: &Defects{
			Kinds:          []Defect{{Kind: Double, Planted: 2, FoundByGo: byGo, FoundByReviewer: &byReviewer}},
			Specifications: []GoodSpecification{{Name: "s", FalseFindings: &wrong}},
		}}
	}
	without := Report{Cases: []Result{{Name: "a"}}}
	for _, tt := range []struct {
		name         string
		older, newer Report
		worse        bool
		want         string
	}{
		{"equal", of(2, 1, 0), of(2, 1, 0), false, "No measure changed."},
		{"Go finds fewer", of(2, 1, 0), of(1, 1, 0), true, "defect double: found_by_go 2 of 2 -> 1 of 2 (worse)"},
		{"reviewer finds more", of(2, 1, 0), of(2, 2, 0), false, "found_by_reviewer 1 of 2 -> 2 of 2 (better)"},
		{"more without a reason", of(2, 1, 0), of(2, 1, 3), true, "good specification s: false_findings 0 -> 3 (worse)"},
		{"older report", without, of(2, 1, 0), false, "only in the newer report"},
		{"no defects any more", of(2, 1, 0), without, true, "defect double: missing in the newer report (worse)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			worse, err := Compare(&out, tt.older, tt.newer)
			if err != nil {
				t.Fatal(err)
			}
			if worse != tt.worse || !strings.Contains(out.String(), tt.want) {
				t.Errorf("got worse %v and %q, want %v and %q", worse, out.String(), tt.worse, tt.want)
			}
		})
	}
}

func TestParseReportChecksDefects(t *testing.T) {
	for data, ok := range map[string]bool{
		`{"cases":[{"name":"a"}]}`: true,
		`{"cases":[{"name":"a"}],"defects":{"kinds":[{"kind":"double","planted":2,"found_by_go":2,"found_by_reviewer":null}]}}`: true,
		`{"cases":[{"name":"a"}],"defects":{"kinds":[{"kind":"double","planted":2,"found_by_go":3}]}}`:                          false,
		`{"cases":[{"name":"a"}],"defects":{"kinds":[{"kind":"double","planted":0}]}}`:                                          false,
		`{"cases":[{"name":"a"}],"defects":{"kinds":[{"kind":"double","planted":1},{"kind":"double","planted":1}]}}`:            false,
		`{"cases":[{"name":"a"}],"defects":{"specifications":[{"name":"s","false_findings":-1}]}}`:                              false,
	} {
		if _, err := ParseReport([]byte(data)); (err == nil) != ok {
			t.Errorf("%s: got %v", data, err)
		}
	}
}
