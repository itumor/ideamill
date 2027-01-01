package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

const (
	dry      = "When a plant is dry, a mail is sent within 5 minutes"
	wet      = "When a plant is wet, no mail is sent"
	wish     = "I want mails about dry plants, and nobody else may see them"
	decision = "Mails go to one address only"
)

// good returns a session whose specification has 100 points.
func good() *session.Session {
	p := plan.Plan{
		Summary:    "Mails about dry plants",
		Milestones: []plan.Milestone{{Key: "m1", Title: "First", Goal: "Mails arrive"}},
		Epics:      []plan.Epic{{Key: "mails", Title: "Mails", Goal: "A person gets a mail about each dry plant in time", Milestone: "m1"}},
		Tickets: []plan.Ticket{{
			Key: "send-mail", Epic: "mails", Title: "Send a mail", Goal: "A person gets a mail when a plant is dry",
			Build: []string{"A timer"}, Acceptance: []string{dry, wet}, Tests: []string{"A test with a fake mail server"},
			NotIn: []string{"Text messages"}, After: []string{}, Risk: "low", Open: []string{}, Covers: []string{"Mails about dry plants"},
		}},
	}
	hash := plan.Hash(p)
	entry := func(text string) []session.ProposalEntry { return []session.ProposalEntry{{Text: text}} }
	s := &session.Session{
		ID: "0123456789abcdef", Stage: session.StagePlanned, Mode: "guided",
		Messages: []session.Message{{Role: "person", Text: wish}},
		Brief: session.Brief{
			Problem: "Plants die", Users: "People with plants", Outcome: "No plant dies in a month",
			InScope: []string{"Mails about dry plants"}, OutOfScope: []string{"Text messages"}, Constraints: []string{"No other service"},
			Decisions: []session.Decision{{What: decision, Why: "It is enough"}},
		},
		Plan: &p,
		Proposal: map[string][]session.ProposalEntry{
			session.PartNeeds: entry("People forget to water"), session.PartSuccess: entry("No plant dies within 30 days"),
			session.PartDepends: entry(session.NoneText), session.PartImpact: entry(session.NoneText), session.PartAlternatives: entry(session.NoneText),
		},
		DesignCode: map[string]session.DesignCode{hash: {Plan: hash, Evidence: []session.Evidence{}}},
	}
	s.NumberStatements(session.NoMessage, nil)
	from := []int{}
	for _, st := range s.ConfirmedStatements() {
		if n, _ := strconv.Atoi(st.ID[1:]); st.Kind != session.KindOutOfScope {
			from = append(from, n)
		}
	}
	s.Specs = map[string]plan.Spec{hash: {
		Last: 1,
		Requirements: []plan.Requirement{{
			ID: "R1", Epic: "mails", Name: "Mail about a dry plant", Kind: "functional",
			Text: "The system SHALL send a mail about each dry plant within 5 minutes. " + decision + ".", From: from,
			Scenarios: []plan.Scenario{
				{ID: "R1.1", Name: "Dry", When: []string{"a plant is dry"}, Then: []string{"a mail is sent within 5 minutes"}, Of: []plan.Criterion{{Ticket: "send-mail", Text: dry}}, Test: "Go test with a fake mail server"},
				{ID: "R1.2", Name: "Wet", When: []string{"a plant is wet"}, Then: []string{"no mail is sent"}, Of: []plan.Criterion{{Ticket: "send-mail", Text: wet}}, Test: "Go test with a fake mail server"},
			},
		}},
		Design: &plan.Design{Depth: plan.DepthSmall, Parts: []plan.DesignPart{
			{Topic: plan.TopicCurrentState, Text: "There is no repo yet.", Evidence: []string{}},
			{Topic: plan.TopicArchitecture, Text: "A timer asks every plant.", Evidence: []string{}},
		}, Decisions: []plan.DesignDecision{}, NotNeeded: []plan.DesignSkip{}},
	}}
	return s
}

// script is a model that gives its answers in order.
type script struct {
	t       *testing.T
	answers []any // a string, an error, or something for json.Marshal
	prompts []string
}

func (s *script) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	s.prompts = append(s.prompts, r.Prompt)
	if len(s.answers) == 0 {
		s.t.Errorf("call %d of the model was not expected: %.300s", len(s.prompts), r.Prompt)
		return nil, errors.New("no answer left")
	}
	next := s.answers[0]
	s.answers = s.answers[1:]
	if err, ok := next.(error); ok {
		return nil, err
	}
	data, err := json.Marshal(next)
	if err != nil {
		s.t.Error(err)
	}
	return data, nil
}

// lost is a review whose findings cost 4 points each, all of them at R1.
func lost(n int) map[string]any {
	findings := []session.ReviewFinding{}
	for i := range n {
		findings = append(findings, session.ReviewFinding{
			Category: []string{quality.Specification, quality.Acceptance, quality.Intent, quality.Design}[i%4], Severity: quality.Major,
			Place: "R1", Quote: wish[:len(wish)-i], Wrong: fmt.Sprintf("Something is missing (%d).", i), Write: "Write it.",
		})
	}
	return map[string]any{"findings": findings}
}

// asking is a review with one question that only the person can answer.
func asking(text string) map[string]any {
	return map[string]any{"findings": []session.ReviewFinding{{
		Category: quality.Specification, Severity: quality.Major, Place: "R1", Quote: "nobody else may see them",
		Wrong: "Nothing says who may see the mails.", Write: "Only the owner may see them.", Asks: text,
	}}}
}

// returned is R1 as the model would return it, with an edit.
func returned(s *session.Session, edit func(*requirement)) requirement {
	one := s.Specs[plan.Hash(*s.Plan)].Requirements[0]
	out := requirement{ID: one.ID, Epic: one.Epic, Name: one.Name, Kind: one.Kind, Text: one.Text, From: slices.Clone(one.From)}
	for _, x := range one.Scenarios {
		out.Scenarios = append(out.Scenarios, scenario{x.ID, x.Name, x.Given, x.When, x.Then, slices.Clone(x.Of), x.Test})
	}
	edit(&out)
	return out
}

func improved(list ...requirement) answer { return answer{Requirements: list} }

// named is an improvement that gives R1 another name.
func named(s *session.Session, name string) answer {
	return improved(returned(s, func(r *requirement) { r.Name = name }))
}

func run(t *testing.T, s *session.Session, rounds int, answers ...any) (*Result, *script) {
	t.Helper()
	rubric, err := quality.Load("")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(s)
	model := &script{t: t, answers: answers}
	got, err := Run(t.Context(), s, Settings{Writer: model, Reviewer: model, Rubric: rubric, Rounds: rounds})
	if err != nil {
		t.Fatal(err)
	}
	if len(model.answers) > 0 {
		t.Errorf("%d answers were not asked for", len(model.answers))
	}
	if after, _ := json.Marshal(s); string(before) != string(after) {
		t.Error("the session of the caller changed")
	}
	if got.Revision.Calls != len(model.prompts) {
		t.Errorf("%d calls were counted, want %d", got.Revision.Calls, len(model.prompts))
	}
	return got, model
}

func wantStop(t *testing.T, got *Result, stop string, rounds, score int) {
	t.Helper()
	if r := got.Revision; r.Stop != stop || r.Rounds != rounds || r.Report.Score != score {
		t.Errorf("stopped by %q after %d rounds with %d points (%v), want %q, %d and %d", r.Stop, r.Rounds, r.Report.Score, got.Problem, stop, rounds, score)
	}
}

func TestLoopKeepsBestRevision(t *testing.T) {
	s := good()
	got, _ := run(t, s, 3, lost(4), named(s, "The good one"), lost(3), named(s, "The bad one"), lost(4))
	wantStop(t, got, session.StopNoGain, 2, 88)
	if name := got.Spec.Requirements[0].Name; name != "The good one" || !got.Changed {
		t.Errorf("kept %q", name)
	}
	if got.Review == nil || len(got.Review.Findings) != 3 {
		t.Errorf("the review is not the one of the best revision: %+v", got.Review)
	}
}

// A failed mandatory check counts more than points.
func TestLoopPrefersFewerFailedChecks(t *testing.T) {
	s := good()
	hash := plan.Hash(*s.Plan)
	s.Specs[hash].Requirements[0].Scenarios[0].Test = "" // R1 rests on a decision, so it is critical
	fixed := returned(s, func(r *requirement) { r.Scenarios[0].Test = "Go test" })
	got, _ := run(t, s, 1, lost(1), improved(fixed), lost(2))
	wantStop(t, got, session.StopPassed, 1, 92)
	if got.Spec.Requirements[0].Scenarios[0].Test != "Go test" {
		t.Error("the correction was lost")
	}
}

// wantRefused wants both tries of an improvement to be refused with these words, and nothing to change.
func wantRefused(t *testing.T, s *session.Session, bad answer, words string) {
	t.Helper()
	got, model := run(t, s, 3, lost(3), bad, bad)
	wantStop(t, got, session.StopNoGain, 1, 88)
	hash := plan.Hash(*s.Plan)
	if got.Changed || plan.Hash(got.Plan) != hash || plan.HashSpec(got.Spec) != plan.HashSpec(s.Specs[hash]) {
		t.Error("something changed")
	}
	if last := model.prompts[len(model.prompts)-1]; !strings.Contains(last, words) {
		t.Errorf("the second try is not told %q: %s", words, last[strings.LastIndex(last, "The reason"):])
	}
}

func TestLoopRefusesChangedDecision(t *testing.T) {
	s := good()
	wantRefused(t, s, improved(returned(s, func(r *requirement) {
		r.Text = strings.Replace(r.Text, decision, "Mails go to every address", 1)
	})), "changes the confirmed statement")
	if s.Brief.Decisions[0].What != decision {
		t.Errorf("the decision is %q", s.Brief.Decisions[0].What)
	}
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.From = nil })), "lost the statement")
}

func TestLoopRefusesEditedText(t *testing.T) {
	s := good()
	hash := plan.Hash(*s.Plan)
	s.HandEdited = session.KeySet{"send-mail": true}
	ticket := ticket{"send-mail", "Another title", "A goal", []string{"A timer"}, []string{dry, wet}, []string{"A test"}, []string{"SMS"}, false}
	wantRefused(t, s, answer{Tickets: []ticketOf{ticket}}, "was corrected by a person")

	part := plan.DesignPart{Topic: plan.TopicArchitecture, Text: "A queue asks every plant."}
	s.NoteDesign(nil, s.Specs[hash].Design)
	wantRefused(t, s, answer{Design: design{Parts: []plan.DesignPart{part}}}, "is locked")
	s.DesignEdits = nil // the words are those of the model
	got, _ := run(t, s, 1, lost(3), answer{Design: design{Parts: []plan.DesignPart{part}}}, lost(0))
	if got.Spec.Design.Parts[1].Text != part.Text {
		t.Error("a part that nobody corrected stays as it was")
	}

	s = good()
	s.Specs[hash].Requirements[0].Edited = true
	other := plan.Requirement{ID: "R2", Epic: "mails", Name: "Other", Kind: "functional", Text: "The system SHALL wait.", From: []int{}, Scenarios: []plan.Scenario{{
		ID: "R2.1", Name: "Wait", When: []string{"a plant is wet"}, Then: []string{"nothing happens"}, Of: []plan.Criterion{{Ticket: "send-mail", Text: wet}}, Test: "Look",
	}}}
	spec := s.Specs[hash]
	spec.Last, spec.Requirements = 2, append(spec.Requirements, other)
	s.Specs[hash] = spec
	rewritten := named(s, "Other words")
	review := lost(3)
	for i := range review["findings"].([]session.ReviewFinding) {
		review["findings"].([]session.ReviewFinding)[i].Place = "R2"
	}
	got, model := run(t, s, 3, review, rewritten, rewritten)
	if got.Changed || got.Revision.Stop != session.StopNoGain || !strings.Contains(model.prompts[2], "R1 was corrected by a person") {
		t.Errorf("changed %v, stopped by %q", got.Changed, got.Revision.Stop)
	}
}

type ticketOf = ticket

func TestLoopRefusesChangedNumber(t *testing.T) {
	s := good()
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.Text = strings.Replace(r.Text, "5 minutes", "10 minutes", 1) })), "lost the number 5")
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.Scenarios[0].Then = []string{"a mail is sent"} })), "lost the number 5")
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.Scenarios[1].Then = []string{"no mail is sent for 48 hours"} })), "48, which nobody said")
}

func TestLoopRefusesLostCriterion(t *testing.T) {
	s := good()
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.Scenarios[1].Of = nil })), "no scenario carries the criterion")
	wantRefused(t, s, improved(returned(s, func(r *requirement) { r.Scenarios = r.Scenarios[:1] })), "lost the scenario R1.2")
	old := s.Plan.Tickets[0]
	wantRefused(t, s, answer{Tickets: []ticket{{old.Key, old.Title, old.Goal, old.Build, []string{dry, "Another one"}, old.Tests, old.NotIn, false}}}, "lost the criterion")
}

// A refused answer goes back once, and a good second one counts.
func TestLoopTakesSecondTry(t *testing.T) {
	s := good()
	got, _ := run(t, s, 3, lost(3), improved(returned(s, func(r *requirement) { r.From = nil })), named(s, "Better"), lost(0))
	wantStop(t, got, session.StopPassed, 1, 100)
	if got.Spec.Requirements[0].Name != "Better" {
		t.Error("the second try was lost")
	}
}

// A new criterion moves the specification to another plan, and the design with it.
func TestLoopChangesTicketAndRequirement(t *testing.T) {
	s := good()
	old := s.Plan.Tickets[0]
	const empty = "When there is no plant, no mail is sent"
	change := improved(requirement{
		Epic: "mails", Name: "No plants", Kind: "functional", Text: "The system SHALL stay quiet without plants.",
		Scenarios: []scenario{{Name: "None", When: []string{"there is no plant"}, Then: []string{"no mail is sent"}, Of: []plan.Criterion{{Ticket: old.Key, Text: empty}}, Test: "Go test"}},
	})
	change.Tickets = []ticket{{old.Key, old.Title, old.Goal, old.Build, []string{dry, wet, empty}, old.Tests, old.NotIn, false}}
	got, _ := run(t, s, 3, lost(3), change, lost(0))
	wantStop(t, got, session.StopPassed, 1, 99) // the new requirement names no statement
	hash := plan.Hash(got.Plan)
	if len(got.Spec.Requirements) != 2 || got.Spec.Requirements[1].ID != "R2" || got.Spec.Requirements[1].Scenarios[0].ID != "R2.1" {
		t.Errorf("requirements %+v", got.Spec.Requirements)
	}
	if hash == plan.Hash(*s.Plan) || got.Revision.Plan != hash || got.Review.Plan != hash || got.Code.Plan != hash {
		t.Error("not everything belongs to the new plan")
	}
}

func TestLoopStopsAtLimit(t *testing.T) {
	for limit := range 4 {
		s := good()
		answers := []any{lost(10)}
		for i := range limit {
			answers = append(answers, named(s, fmt.Sprintf("Try %s", strings.Repeat("x", i+1))), lost(9-i))
		}
		got, _ := run(t, s, limit, answers...)
		if got.Revision.Stop != session.StopLimit || got.Revision.Rounds != limit {
			t.Errorf("limit %d: stopped by %q after %d rounds", limit, got.Revision.Stop, got.Revision.Rounds)
		}
	}
}

func TestLoopStopsWhenGatePassed(t *testing.T) {
	got, _ := run(t, good(), 3, lost(2)) // 92 of 90 points
	wantStop(t, got, session.StopPassed, 0, 92)
	if got.Changed {
		t.Error("something changed")
	}
}

func TestLoopStopsWithoutGain(t *testing.T) {
	s := good()
	got, _ := run(t, s, 3, lost(3), named(s, "Equal"), lost(3))
	wantStop(t, got, session.StopNoGain, 1, 88)
	if got.Changed {
		t.Error("an equal score took the place of the older revision")
	}
	got, _ = run(t, s, 3, lost(3), answer{})
	wantStop(t, got, session.StopNoGain, 1, 88)
}

func TestLoopStopsWithOnlyQuestions(t *testing.T) {
	got, _ := run(t, good(), 3, asking("Who may see the mails?"))
	wantStop(t, got, session.StopQuestions, 0, 92)
	if len(got.Questions) != 1 || got.Questions[0].Text != "Who may see the mails?" || got.Questions[0].Recommended == "" || got.Revision.Open != 1 {
		t.Errorf("questions %+v", got.Questions)
	}

	// The model can find out that a finding needs the person.
	s := good()
	questions := []map[string]any{}
	for i, text := range []string{"Who reads them?", "How often?", "In which language?"} {
		questions = append(questions, map[string]any{"finding": i + 1, "title": "Open", "text": text, "recommended": "As today."})
	}
	got, _ = run(t, s, 3, lost(3), map[string]any{"questions": questions})
	if got.Revision.Stop != session.StopQuestions || got.Revision.Rounds != 1 || len(got.Questions) != 3 || got.Changed {
		t.Errorf("stopped by %q with %+v", got.Revision.Stop, got.Questions)
	}
}

func TestLoopAsksOnlyOnce(t *testing.T) {
	s := good()
	first, _ := run(t, s, 3, asking("Who may see the mails?"))
	store := func(at time.Time) {
		rev := first.Revision
		rev.Time = at
		s.Revisions = map[string]session.Revision{plan.HashSpec(first.Spec): rev}
		s.Questions = append(s.Questions, first.Questions...)
	}
	store(time.Now())
	second, _ := run(t, s, 3, asking("Which people can look at the mails?")) // the same in other words
	wantStop(t, second, session.StopQuestions, 0, 92)
	if len(second.Questions) != 0 || second.Revision.Open != 1 {
		t.Errorf("asked again: %+v", second.Questions)
	}

	// After the answer the finding is work for the model, and there is one round for it.
	s.Questions = nil
	s.Messages = append(s.Messages, session.Message{Role: "person", Text: "Only the owner", At: time.Now().Add(time.Minute)})
	review := lost(5)
	review["findings"] = append(review["findings"].([]session.ReviewFinding), asking("Who is allowed to see the mails?")["findings"].([]session.ReviewFinding)...)
	third, model := run(t, s, 3, review, named(s, "For the owner"), lost(4))
	wantStop(t, third, session.StopLimit, 1, 84)
	if len(third.Questions) != 0 {
		t.Errorf("asked again: %+v", third.Questions)
	}
	if prompt := model.prompts[1]; !strings.Contains(prompt, `"asks":"Who may see the mails?"`) || !strings.Contains(prompt, "Only the owner") {
		t.Errorf("the model does not get the question with the answer: %s", prompt)
	}
}

func TestLoopAsksAsManyAsTheModeAllows(t *testing.T) {
	findings := []session.ReviewFinding{}
	quotes := []string{"mails about dry plants", "nobody else may see them", "I want", "may see", "No plant dies in a month", "Plants die"}
	for i, text := range []string{"How often?", "Which language?", "Whose address?", "What about holidays?", "Any pictures?", "Until when?"} {
		findings = append(findings, session.ReviewFinding{Category: quality.Trace, Severity: quality.Minor, Place: []string{"R1", "send-mail", "Plan", "Specification", "Design", "Brief"}[i],
			Quote: quotes[i], Wrong: "It is open.", Write: "Yes.", Asks: text})
	}
	for mode, want := range map[string][2]int{"guided": {4, 0}, "assisted": {2, 0}, "autonomous": {0, 6}} {
		s := good()
		s.Mode = mode
		got, _ := run(t, s, 3, map[string]any{"findings": findings})
		if len(got.Questions) != want[0] || len(got.OpenPoints) != want[1] || got.Revision.Stop != session.StopQuestions {
			t.Errorf("%s: %d questions, %d open points, stopped by %q", mode, len(got.Questions), len(got.OpenPoints), got.Revision.Stop)
		}
	}
}

func TestLoopModelFails(t *testing.T) {
	s := good()
	got, _ := run(t, s, 3, lost(5), named(s, "The good one"), lost(3), errors.New("no network"))
	wantStop(t, got, session.StopFailed, 2, 88)
	if got.Problem == nil || got.Spec.Requirements[0].Name != "The good one" {
		t.Errorf("problem %v, kept %q", got.Problem, got.Spec.Requirements[0].Name)
	}
	rubric, _ := quality.Load("")
	down := &script{t: t, answers: []any{errors.New("no network")}}
	if got, err := Run(t.Context(), s, Settings{Writer: down, Reviewer: down, Rubric: rubric, Rounds: 3}); err == nil {
		t.Errorf("without any review: %+v", got.Revision)
	}
}

// The code of a private repo that is closed now reaches neither model, also not through what was written from it.
func TestLoopHidesClosedCode(t *testing.T) {
	const secret = "type SecretList"
	s := good()
	hash := plan.Hash(*s.Plan)
	s.Repo = "octo/shop"
	evidence := []session.Evidence{{ID: "E1", File: "list.go", Line: 7, Quote: secret, Says: "There is a " + secret}}
	s.Repos = map[string]session.RepoContent{"octo/shop": {Names: []string{"list.go"}}}
	s.Code = map[string]session.Code{"octo/shop": {Commit: "abc", Private: true, Files: []session.CodeFile{{Path: "list.go"}}, Evidence: evidence}}
	s.DesignCode[hash] = session.DesignCode{Plan: hash, Repo: "octo/shop", Commit: "abc", Evidence: evidence}
	for i := range s.Specs[hash].Design.Parts {
		s.Specs[hash].Design.Parts[i].Evidence = []string{"E1"}
	}
	s.Specs[hash].Design.Parts[1].Text = "A timer reads " + secret
	s.Reviews = map[string]session.Review{plan.HashSpec(s.Specs[hash]): {Plan: hash, Findings: []session.ReviewFinding{{
		Category: quality.Design, Severity: quality.Major, Place: "R1", Quote: secret, Wrong: secret, Write: secret,
	}}}}
	_, model := run(t, s, 1, lost(3), named(s, "Better"), lost(0))
	for i, prompt := range model.prompts {
		if strings.Contains(prompt, "SecretList") {
			t.Errorf("prompt %d has the code", i+1)
		}
	}
}

func TestQuestionHasNoRecommendationAsFact(t *testing.T) {
	s := good()
	review := lost(3)
	review["findings"] = append(review["findings"].([]session.ReviewFinding), asking("Who may see the mails?")["findings"].([]session.ReviewFinding)...)
	_, model := run(t, s, 1, review, named(s, "Better"), lost(0))
	var q question
	if err := json.NewDecoder(strings.NewReader(model.prompts[1])).Decode(&q); err != nil {
		t.Fatal(err)
	}
	if len(q.Findings) != 3 || !reflect.DeepEqual(q.OpenQuestions, []string{"Who may see the mails?"}) || strings.Contains(model.prompts[1], "Only the owner may see them") {
		t.Errorf("findings %+v, open questions %q", q.Findings, q.OpenQuestions)
	}
}
