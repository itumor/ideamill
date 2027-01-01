package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

// asked is a model that keeps what it was asked.
type asked struct {
	answers  []string
	requests []llm.Request
}

func (a *asked) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	a.requests = append(a.requests, r)
	if len(a.answers) == 0 {
		return nil, errors.New("no answer left")
	}
	answer := a.answers[0]
	a.answers = a.answers[1:]
	return json.RawMessage(answer), nil
}

const wish = "I also want a list of all mails that were sent."

// written returns a session with a specification: R1 is critical and R2 is not.
func written() *session.Session {
	first, second := "When a plant is dry, a mail is sent within 5 minutes", "When it is night, no mail is sent"
	p := plan.Plan{
		Summary:    "Mails about dry plants",
		Milestones: []plan.Milestone{{Key: "m1", Title: "First", Goal: "Mails arrive"}},
		Epics:      []plan.Epic{{Key: "mails", Title: "Mails", Goal: "A person gets a mail about each dry plant in time", Milestone: "m1"}},
		Tickets: []plan.Ticket{{
			Key: "send-mail", Epic: "mails", Title: "Send a mail", Goal: "A person gets a mail when a plant is dry",
			Build: []string{"A timer"}, Acceptance: []string{first, second}, Tests: []string{"A test with a fake mail server"},
			NotIn: []string{"Text messages"}, Risk: "low", Covers: []string{"Mails about dry plants"},
		}},
	}
	requirement := func(id, name, text, when, then, criterion string, critical bool) plan.Requirement {
		return plan.Requirement{ID: id, Epic: "mails", Name: name, Kind: "functional", Text: text, Critical: critical, From: []int{1}, Scenarios: []plan.Scenario{{
			ID: id + ".1", Name: name, When: []string{when}, Then: []string{then}, Of: []plan.Criterion{{Ticket: "send-mail", Text: criterion}}, Test: "Go test",
		}}}
	}
	spec := plan.Spec{Last: 2, Requirements: []plan.Requirement{
		requirement("R1", "Mail at once", "The system SHALL send a mail within 5 minutes at any hour.", "a plant is dry", "a mail is sent", first, true),
		requirement("R2", "Quiet night", "The system SHALL send no mail at night.", "it is night", "no mail is sent", second, false),
	}, Design: &plan.Design{Depth: plan.DepthSmall, Parts: []plan.DesignPart{
		{Topic: plan.TopicCurrentState, Text: "There is a table of plants.", Evidence: []string{"E1"}},
		{Topic: plan.TopicArchitecture, Text: "A timer looks at each plant.", Evidence: []string{}},
	}}}
	hash := plan.Hash(p)
	evidence := []session.Evidence{{ID: "E1", File: "list.go", Line: 7, Quote: "type Plants []Plant", Says: "Plants are a list in memory"}}
	s := &session.Session{
		ID: "0123456789abcdef", Title: "Plants", Stage: session.StagePlanned, Repo: "octo/shop",
		Messages: []session.Message{
			{Role: "person", Text: "My plants die.\n" + wish},
			{Role: "ideamill", Text: "An earlier answer of the model"},
		},
		Brief: session.Brief{Problem: "Plants die", Outcome: "No plant dies in a month", InScope: []string{"Mails about dry plants"}, Assumptions: []string{"Mails can be sent"}},
		Plan:  &p, Specs: map[string]plan.Spec{hash: spec},
		Code:       map[string]session.Code{"octo/shop": {Commit: "abc1234", Files: []session.CodeFile{{Path: "list.go"}}, Evidence: evidence}},
		DesignCode: map[string]session.DesignCode{hash: {Plan: hash, Repo: "octo/shop", Commit: "abc1234", Evidence: evidence}},
	}
	s.NumberStatements(session.NoMessage, nil)
	return s
}

func finding(edit func(*session.ReviewFinding)) session.ReviewFinding {
	f := session.ReviewFinding{Category: quality.Specification, Severity: quality.Major, Place: "R2", Quote: "The system SHALL send no mail at night.", Wrong: "It is unclear.", Write: "Name the hours."}
	edit(&f)
	return f
}

func reply(t *testing.T, findings ...session.ReviewFinding) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"findings": append([]session.ReviewFinding{}, findings...)})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func review(t *testing.T, sess *session.Session, known []quality.Finding, findings ...session.ReviewFinding) []session.ReviewFinding {
	t.Helper()
	got, err := Review(t.Context(), &asked{answers: []string{reply(t, findings...)}}, sess, known)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// promptFor returns what the model gets about a session.
func promptFor(t *testing.T, sess *session.Session) string {
	t.Helper()
	model := &asked{answers: []string{reply(t)}}
	if _, err := Review(t.Context(), model, sess, nil); err != nil {
		t.Fatal(err)
	}
	return model.requests[0].Prompt
}

func TestRequestIsIndependent(t *testing.T) {
	model := &asked{answers: []string{`{"findings": []}`}}
	sess := written()
	if _, err := Review(t.Context(), model, sess, quality.Check(quality.Input{Session: sess}, quality.Rubric{}, nil).Findings); err != nil {
		t.Fatal(err)
	}
	if len(model.requests) != 1 {
		t.Fatalf("%d calls, want 1", len(model.requests))
	}
	r := model.requests[0]
	all := r.System + "\n" + r.Prompt + "\n" + string(r.Schema)

	rubric, err := os.ReadFile("../rubric.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{string(rubric), "threshold", "deductions", "An earlier answer of the model", "Nobody confirmed this assumption."} {
		if strings.Contains(all, words) {
			t.Errorf("the request has %q", words)
		}
	}
	// No line of the rules of another step.
	files := []string{}
	for _, pattern := range []string{"../../*/*.md", "../../*/*/*.md"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	steps := 0
	for _, name := range files {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(name) == "review.md" && filepath.Base(filepath.Dir(name)) == "review" {
			continue
		}
		steps++
		for line := range strings.Lines(string(text)) {
			if line = strings.TrimSpace(line); len(line) > 20 && strings.Contains(all, line) {
				t.Errorf("the request has a line of %s: %q", name, line)
			}
		}
	}
	if steps < 10 {
		t.Errorf("only %d files with rules were found", steps)
	}

	// What it does get.
	for _, words := range []string{wish, "Mails about dry plants", "type Plants []Plant", "The system SHALL send no mail at night.", "A timer looks at each plant."} {
		if !strings.Contains(r.Prompt, words) {
			t.Errorf("the reviewer does not get %q", words)
		}
	}
}

func TestFindingsAreFiltered(t *testing.T) {
	keep := func(*session.ReviewFinding) {}
	for _, tt := range []struct {
		name  string
		edit  func(*session.ReviewFinding)
		known []quality.Finding
		want  string // the severity that is left, or "" for dropped
	}{
		{"proved", keep, nil, quality.Major},
		{"no quote", func(f *session.ReviewFinding) { f.Quote = " " }, nil, ""},
		{"unknown quote", func(f *session.ReviewFinding) { f.Quote = "The system SHALL send mails at night." }, nil, ""},
		{"other case", func(f *session.ReviewFinding) { f.Quote = "the system shall send no mail at night." }, nil, ""},
		{"unknown second quote", func(f *session.ReviewFinding) { f.Against = "Mails go out at night" }, nil, ""},
		{"quote of a question of Ideamill", func(f *session.ReviewFinding) { f.Quote = "An earlier answer of the model" }, nil, ""},
		{"quote over two lines", func(f *session.ReviewFinding) { f.Quote = "My plants die. " + wish }, nil, quality.Major},
		{"quote of the evidence", func(f *session.ReviewFinding) { f.Place, f.Quote = "list.go", "type Plants []Plant" }, nil, quality.Major},
		{"unknown place", func(f *session.ReviewFinding) { f.Place = "R3" }, nil, ""},
		{"a statement", func(f *session.ReviewFinding) { f.Place = "S1" }, nil, quality.Major},
		{"a scenario", func(f *session.ReviewFinding) { f.Place = "R1.1" }, nil, quality.Major},
		{"a ticket", func(f *session.ReviewFinding) { f.Place = "send-mail" }, nil, quality.Major},
		{"the design", func(f *session.ReviewFinding) { f.Place = "Design" }, nil, quality.Major},
		{"unknown category", func(f *session.ReviewFinding) { f.Category = "style" }, nil, ""},
		{"unknown severity", func(f *session.ReviewFinding) { f.Severity = "fatal" }, nil, ""},
		{"nothing to write", func(f *session.ReviewFinding) { f.Write = "" }, nil, ""},
		{"repeats Go", keep, []quality.Finding{{Category: quality.Specification, Place: "R1, R2", Evidence: "The system SHALL send no mail at night."}}, ""},
		{"other words at the same place", keep, []quality.Finding{{Category: quality.Specification, Place: "R2", Evidence: "Quiet night"}}, quality.Major},
		{"other place", keep, []quality.Finding{{Category: quality.Specification, Place: "R1", Evidence: "The system SHALL send no mail at night."}}, quality.Major},
		{"wish that Go misses too", func(f *session.ReviewFinding) { f.Place, f.Quote = "S2", wish }, []quality.Finding{{Category: quality.Specification, Place: "S2", Evidence: "No plant dies in a month"}}, ""},
		{"other fault at a statement", func(f *session.ReviewFinding) { f.Place, f.Quote = "S1", wish }, []quality.Finding{{Category: quality.Specification, Place: "S1", Evidence: "Plants die"}}, quality.Major},
		{"misunderstood wish", func(f *session.ReviewFinding) {
			f.Place, f.Quote, f.Against = "S1", "Plants die", "a mail is sent"
		}, []quality.Finding{{Category: quality.Specification, Place: "S1", Evidence: "Plants die"}}, quality.Major},
		{"contradiction at a place of Go", func(f *session.ReviewFinding) { f.Against = "at any hour" }, []quality.Finding{{Category: quality.Specification, Place: "R2", Evidence: "The system SHALL send no mail at night."}}, quality.Major},
		{"blocker without weight", func(f *session.ReviewFinding) { f.Severity = quality.Blocker }, nil, quality.Major},
		{"blocker with words of the person", func(f *session.ReviewFinding) { f.Severity, f.Quote = quality.Blocker, wish }, nil, quality.Blocker},
		{"blocker against a critical requirement", func(f *session.ReviewFinding) {
			f.Severity, f.Against = quality.Blocker, "within 5 minutes at any hour"
		}, nil, quality.Blocker},
		{"blocker with a step as the file has it", func(f *session.ReviewFinding) {
			f.Severity, f.Quote = quality.Blocker, "- **WHEN** a plant is dry"
		}, nil, quality.Blocker},
		{"blocker with a heading as the file has it", func(f *session.ReviewFinding) {
			f.Severity, f.Quote = quality.Blocker, "### Requirement: Mail at once"
		}, nil, quality.Blocker},
		{"blocker with a step of a requirement that is not critical", func(f *session.ReviewFinding) {
			f.Severity, f.Quote = quality.Blocker, "- **WHEN** it is night"
		}, nil, quality.Major},
	} {
		got := review(t, written(), tt.known, finding(tt.edit))
		if tt.want == "" && len(got) != 0 || tt.want != "" && (len(got) != 1 || got[0].Severity != tt.want) {
			t.Errorf("%s: got %+v, want %q", tt.name, got, tt.want)
		}
	}

	if got := review(t, written(), nil, finding(keep), finding(keep)); len(got) != 1 {
		t.Errorf("the same finding counts %d times", len(got))
	}
	many := []session.ReviewFinding{}
	message := ""
	for i := range 30 {
		message += fmt.Sprintf("wish number %d.\n", i)
		many = append(many, finding(func(f *session.ReviewFinding) { f.Quote = fmt.Sprintf("wish number %d.", i) }))
	}
	many[29].Severity = quality.Blocker
	sess := written()
	sess.Messages[0].Text = message
	if got := review(t, sess, nil, many...); len(got) != 20 || got[0].Severity != quality.Blocker {
		t.Errorf("%d findings, want 20 with the blocker first: %+v", len(got), got)
	}
}

func TestReviewErrors(t *testing.T) {
	if _, err := Review(t.Context(), nil, written(), nil); !errors.Is(err, ErrNoModel) {
		t.Errorf("without a model: %v", err)
	}
	none := written()
	none.Specs = nil
	if _, err := Review(t.Context(), &asked{}, none, nil); !errors.Is(err, ErrNoSpec) {
		t.Errorf("without a specification: %v", err)
	}
	broken := written()
	for _, spec := range broken.Specs {
		spec.Requirements[0].Text = "It sends mails."
	}
	model := &asked{answers: []string{reply(t)}}
	var bad *openspec.SpecError
	if _, err := Review(t.Context(), model, broken, nil); !errors.As(err, &bad) || len(model.requests) != 0 {
		t.Errorf("without valid files: %v after %d calls", err, len(model.requests))
	}
	// An answer without the list is no clean review. It goes back once.
	model = &asked{answers: []string{`{"score": 100}`, `{"score": 100}`}}
	if _, err := Review(t.Context(), model, written(), nil); err == nil || len(model.requests) != 2 {
		t.Errorf("without findings: %v after %d calls", err, len(model.requests))
	}
}

// What was read of a repo that is private now, and that nobody allows any more, does not go to the model.
func TestClosedCodeIsLeftOut(t *testing.T) {
	sess := written()
	code := sess.Code["octo/shop"]
	code.Private = true
	sess.Code["octo/shop"] = code
	id := sess.Assumptions()[0].ID
	sess.Checks = map[string]session.Check{id: {State: session.CheckConfirmed, Evidence: []session.Proof{{Repo: "octo/shop", File: "mail.go", Line: 1, Quote: "smtp.Dial", Says: "It has a client"}}}}
	secrets := []string{"type Plants", "Plants are a list in memory", "list.go", "There is a table of plants.", "smtp.Dial", "mail.go", "It has a client"}
	closed := promptFor(t, sess)
	for _, words := range secrets {
		if strings.Contains(closed, words) {
			t.Errorf("the model gets %q", words)
		}
	}
	if !strings.Contains(closed, "left_out") {
		t.Error("the model is not told that something is left out")
	}
	code.Allowed = true
	sess.Code["octo/shop"] = code
	open := promptFor(t, sess)
	if i := slices.IndexFunc(secrets, func(words string) bool { return !strings.Contains(open, words) }); i >= 0 || strings.Contains(open, "left_out") {
		t.Errorf("with a yes something is left out: %d", i)
	}
}

// The evidence of a design stays in the session when the design is gone.
func TestClosedEvidenceWithoutDesign(t *testing.T) {
	sess := written()
	for hash, spec := range sess.Specs {
		spec.Design = nil
		sess.Specs[hash] = spec
		code := sess.DesignCode[hash]
		code.Repo = "octo/secret"
		code.Evidence = []session.Evidence{{ID: "E1", File: "vault.go", Line: 3, Quote: "type Vault struct", Says: "There is a vault"}}
		sess.DesignCode[hash] = code
	}
	for _, tt := range []struct {
		name string
		code *session.Code
		want bool
	}{
		{"private", &session.Code{Commit: "abc1234", Private: true}, false},
		{"unknown", nil, false},
		{"allowed", &session.Code{Commit: "abc1234", Private: true, Allowed: true}, true},
	} {
		delete(sess.Code, "octo/secret")
		if tt.code != nil {
			sess.Code["octo/secret"] = *tt.code
		}
		prompt := promptFor(t, sess)
		for _, words := range []string{"vault.go", "type Vault struct", "There is a vault"} {
			if strings.Contains(prompt, words) != tt.want {
				t.Errorf("%s: the model gets %q: %t, want %t", tt.name, words, !tt.want, tt.want)
			}
		}
	}
}

// A proof counts by its own repo, also when the session has another repo now.
func TestProofsOfAnotherClosedRepo(t *testing.T) {
	sess := written()
	sess.Code["octo/secret"] = session.Code{Commit: "abc1234", Private: true}
	id := sess.Assumptions()[0].ID
	sess.Checks = map[string]session.Check{id: {State: session.CheckConfirmed, Evidence: []session.Proof{
		{Repo: "octo/secret", File: "vault.go", Line: 3, Quote: "type Vault struct", Says: "There is a vault"},
		{Repo: "octo/shop", File: "mail.go", Line: 1, Quote: "smtp.Dial", Says: "It has a client"},
	}}}
	prompt := promptFor(t, sess)
	for _, words := range []string{"vault.go", "type Vault struct", "There is a vault"} {
		if strings.Contains(prompt, words) {
			t.Errorf("the model gets %q", words)
		}
	}
	for _, words := range []string{"mail.go", "smtp.Dial", "It has a client", "left_out"} {
		if !strings.Contains(prompt, words) {
			t.Errorf("the model does not get %q", words)
		}
	}
	if len(sess.Checks[id].Evidence) != 2 {
		t.Error("the session was changed")
	}
}

func TestForQuality(t *testing.T) {
	got := ForQuality(session.Review{Findings: []session.ReviewFinding{finding(func(f *session.ReviewFinding) { f.Against, f.Asks = "at any hour", "Which one?" })}})
	if len(got) != 1 || got[0].Evidence != `"The system SHALL send no mail at night." against "at any hour"` || !strings.HasSuffix(got[0].Write, "Which one?") {
		t.Errorf("got %+v", got)
	}
	if got := ForQuality(session.Review{}); len(got) != 0 {
		t.Errorf("without a review: %+v", got)
	}
}
