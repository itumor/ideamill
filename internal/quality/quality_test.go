package quality

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// good returns a session with a complete specification, and with a repo that was read.
func good() *session.Session {
	first, second := "When a plant is dry, a mail is sent within 5 minutes", "When a plant is wet, no mail is sent"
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
	scenario := func(id, when, then, criterion string) plan.Scenario {
		return plan.Scenario{ID: id, Name: when, When: []string{when}, Then: []string{then}, Of: []plan.Criterion{{Ticket: "send-mail", Text: criterion}}, Test: "Go test with a fake mail server"}
	}
	spec := plan.Spec{
		Last: 1,
		Requirements: []plan.Requirement{{
			ID: "R1", Epic: "mails", Name: "Mail about a dry plant", Kind: "functional", Text: "The system SHALL send a mail about each dry plant.",
			From:      []int{1, 2, 3},
			Scenarios: []plan.Scenario{scenario("R1.1", "a plant is dry", "a mail is sent", first), scenario("R1.2", "a plant is wet", "no mail is sent", second)},
		}},
		Design: &plan.Design{Depth: plan.DepthSmall, Parts: []plan.DesignPart{
			{Topic: plan.TopicCurrentState, Text: "There is a list of plants.", Evidence: []string{"E1"}},
			{Topic: plan.TopicArchitecture, Text: "A timer reads list.go every minute.", Evidence: []string{"E1"}},
		}},
	}
	hash := plan.Hash(p)
	evidence := []session.Evidence{{ID: "E1", File: "list.go", Line: 7, Quote: "type List", Says: "There is a list"}}
	entry := func(text string) []session.ProposalEntry { return []session.ProposalEntry{{Text: text}} }
	s := &session.Session{
		ID: "0123456789abcdef", Stage: session.StagePlanned, Repo: "octo/shop",
		Brief: session.Brief{
			Problem: "Plants die", Users: "People with plants", Outcome: "No plant dies in a month",
			InScope: []string{"Mails about dry plants"}, OutOfScope: []string{"Text messages"}, Constraints: []string{"No other service"},
		},
		Plan: &p, Specs: map[string]plan.Spec{hash: spec},
		Repos: map[string]session.RepoContent{"octo/shop": {Names: []string{"list.go"}}},
		Code:  map[string]session.Code{"octo/shop": {Commit: "abc", Files: []session.CodeFile{{Path: "list.go"}}, Evidence: evidence}},
		Proposal: map[string][]session.ProposalEntry{
			session.PartNeeds: entry("People forget to water"), session.PartSuccess: entry("No plant dies within 30 days"),
			session.PartDepends: entry(session.NoneText), session.PartImpact: entry(session.NoneText), session.PartAlternatives: entry(session.NoneText),
		},
		DesignCode: map[string]session.DesignCode{hash: {Plan: hash, Repo: "octo/shop", Commit: "abc", Evidence: evidence}},
	}
	s.NumberStatements(session.NoMessage, nil)
	// Requirement R1 rests on the outcome, the scope and the constraint.
	from := []int{}
	for _, st := range s.ConfirmedStatements() {
		if st.Kind != session.KindOutOfScope {
			from = append(from, int(st.ID[1]-'0'))
		}
	}
	spec.Requirements[0].From = from
	return s
}

func rubric(t *testing.T) Rubric {
	t.Helper()
	r, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// check scores the session and wants that the numbers fit together and that each lost point has its reason.
func check(t *testing.T, s *session.Session, more ...Finding) Report {
	t.Helper()
	report := Check(Input{s}, rubric(t), more)
	lost, points, of := map[string]int{}, 0, 0
	sum := 0
	for _, f := range report.Findings {
		sum += f.Lost
		lost[f.Category] += f.Lost
		for _, text := range []string{f.Category, f.Severity, f.Place, f.Evidence, f.Wrong, f.Write} {
			if strings.TrimSpace(text) == "" {
				t.Errorf("a finding does not say everything: %+v", f)
			}
		}
	}
	if sum != 100-report.Score {
		t.Errorf("the findings lose %d points, the score is %d", sum, report.Score)
	}
	for _, c := range report.Categories {
		points, of = points+c.Points, of+c.Of
		if c.Points < 0 || c.Of-c.Points != lost[c.Name] {
			t.Errorf("%+v, but its findings lose %d", c, lost[c.Name])
		}
	}
	if points != report.Score || of != 100 || len(report.Categories) != 8 {
		t.Errorf("the categories have %d of %d points, the score is %d", points, of, report.Score)
	}
	if !slices.IsSortedFunc(report.Findings, func(a, b Finding) int {
		return slices.Index(severities, a.Severity) - slices.Index(severities, b.Severity)
	}) {
		t.Error("the worst finding does not come first")
	}
	return report
}

func category(t *testing.T, r Report, name string) Category {
	t.Helper()
	i := slices.IndexFunc(r.Categories, func(c Category) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("no category %s", name)
	}
	return r.Categories[i]
}

func setSpec(s *session.Session, change func(*plan.Spec)) {
	hash := plan.Hash(*s.Plan)
	spec := s.Specs[hash]
	change(&spec)
	s.Specs[hash] = spec
}

func TestNoFindingScores100(t *testing.T) {
	report := check(t, good())
	if report.Score != 100 || len(report.Findings) != 0 || len(report.Failed) != 0 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
	if report.Threshold != 90 {
		t.Errorf("threshold %d", report.Threshold)
	}
}

func TestLostPointsAddUp(t *testing.T) {
	finding := func(category, severity string) Finding {
		return Finding{Category: category, Severity: severity, Place: "R1", Evidence: "e", Wrong: "w", Write: "x", Lost: 99}
	}
	report := check(t, good(), finding(Tasks, Minor), finding(Scope, Major), finding(Design, Major), finding(Design, Major))
	if report.Score != 87 {
		t.Errorf("score %d, want 87", report.Score)
	}
	// A category never goes below 0, and the finding that comes too late says so.
	report = check(t, good(), finding(Trace, Major), finding(Trace, Major), finding(Trace, Major))
	if report.Score != 95 || category(t, report, Trace).Points != 0 || report.Findings[1].Lost != 1 || report.Findings[2].Lost != 0 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
	report = check(t, good(), finding(Trace, Minor), finding(Design, Blocker))
	if report.Score != 84 || report.Findings[0].Severity != Blocker || len(report.Failed) != 1 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
}

func TestWithoutRepoNotCounted(t *testing.T) {
	s := good()
	s.Repo, s.Repos, s.Code = "", nil, nil
	report := check(t, s)
	if report.Score != 100 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
	if c := category(t, report, Repository); c.Counted || c.Of != 0 {
		t.Errorf("the category of the repo is %+v", c)
	}
	if c := category(t, report, Specification); !c.Counted || c.Of != 22 {
		t.Errorf("20 of 90 points became %+v", c)
	}
}

func TestUnreadRepoHasNoPoints(t *testing.T) {
	s := good()
	s.Repos, s.Code = nil, nil
	report := check(t, s)
	if c := category(t, report, Repository); !c.Counted || c.Points != 0 || c.Of != 10 {
		t.Errorf("the category of the repo is %+v", c)
	}
	// Also when a blocker costs less in the rubric.
	cheap := rubric(t)
	cheap.Deductions = map[string]Deduction{Blocker: 1, Major: 1, Minor: 1}
	if c := category(t, Check(Input{s}, cheap, nil), Repository); c.Points != 0 {
		t.Errorf("with a cheap blocker it is %+v", c)
	}
}

func TestRealPlansStayBelow90(t *testing.T) {
	for _, name := range []string{"open-ideas", "stop-alerts"} {
		data, err := os.ReadFile(filepath.Join("..", "plan", "testdata", "real", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var file struct{ Tickets []plan.Ticket }
		if err := json.Unmarshal(data, &file); err != nil || len(file.Tickets) == 0 {
			t.Fatalf("%s: %d tickets, %v", name, len(file.Tickets), err)
		}
		bare := plan.Plan{Tickets: file.Tickets}
		// The same tickets with everything around them, so that only the plain specification is left to judge.
		full := plan.Plan{Milestones: good().Plan.Milestones, Epics: good().Plan.Epics, Tickets: slices.Clone(file.Tickets)}
		for i := range full.Tickets {
			ticket := &full.Tickets[i]
			ticket.Epic, ticket.Goal, ticket.Risk = "mails", "A person sees that it works", "low"
			ticket.Build, ticket.Tests, ticket.NotIn, ticket.Covers = []string{"It"}, []string{"A test"}, []string{"More"}, good().Brief.InScope
		}
		for kind, p := range map[string]plan.Plan{"bare": bare, "full": full} {
			s := good()
			s.Repo = ""
			old := s.Specs[plan.Hash(*s.Plan)]
			spec := plan.Complete(p, plan.Spec{})
			if kind == "full" {
				spec.Design = old.Design
			}
			s.Plan, s.Specs = &p, map[string]plan.Spec{plan.Hash(p): spec}
			report := check(t, s)
			t.Logf("%s, %s: %d", name, kind, report.Score)
			if report.Score >= 90 {
				t.Errorf("%s, %s: score %d", name, kind, report.Score)
			}
			if !slices.ContainsFunc(report.Findings, func(f Finding) bool { return f.Category == Specification && strings.Contains(f.Wrong, "plain") }) {
				t.Errorf("%s, %s: nothing says that the scenarios are plain", name, kind)
			}
		}
	}
}

func TestFindings(t *testing.T) {
	assume := func(text string, check *session.Check) func(*session.Session) {
		return func(s *session.Session) {
			s.Brief.Assumptions = []string{text}
			s.NumberStatements(session.NoMessage, nil)
			if check != nil {
				s.Checks = map[string]session.Check{s.Assumptions()[0].ID: *check}
			}
		}
	}
	proof := []session.Proof{{File: "shop.go", Line: 3, Quote: "sqlite"}}
	replan := func(change func(*plan.Ticket)) func(*session.Session) {
		return func(s *session.Session) {
			old := plan.Hash(*s.Plan)
			spec, code := s.Specs[old], s.DesignCode[old]
			change(&s.Plan.Tickets[0])
			hash := plan.Hash(*s.Plan)
			s.Specs, s.DesignCode = map[string]plan.Spec{hash: spec}, map[string]session.DesignCode{hash: code}
		}
	}
	for _, tt := range []struct {
		name                     string
		change                   func(*session.Session)
		category, severity, says string // says stands in the evidence, in what is wrong or in what to write
		score                    int
	}{
		{"no outcome", func(s *session.Session) { s.Brief.Outcome = "" }, Intent, Blocker, "outcome", 85},
		{"no alternatives", func(s *session.Session) { delete(s.Proposal, session.PartAlternatives) }, Design, Minor, "alternatives", 99},
		{"vague success", func(s *session.Session) {
			s.Proposal[session.PartSuccess] = []session.ProposalEntry{{Text: "It is much better than before"}}
		}, Intent, Major, "better", 96},
		{"a question of the interview", func(s *session.Session) { s.Questions = []session.Question{{ID: "q", Title: "Who pays", Text: "Who?"}} }, Intent, Major, "Who pays", 96},
		{"an open point", func(s *session.Session) { s.Brief.Risks = []string{session.OpenPointMark + "Who pays"} }, Scope, Major, "Who pays", 96},
		{"a question of a ticket", replan(func(t *plan.Ticket) { t.Open = []string{"Which server"} }), Tasks, Major, "Which server", 96},
		{"a weak ticket", replan(func(t *plan.Ticket) { t.Tests, t.NotIn = nil, nil }), Tasks, Major, "80 of 100", 96},
		{"no design", func(s *session.Session) { setSpec(s, func(v *plan.Spec) { v.Design = nil }) }, Design, Blocker, "current state", 85},
		{"a missing topic", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) { v.Design = &plan.Design{Parts: v.Design.Parts[:1]} })
		}, Design, Major, "proposed architecture", 96},
		{"a file without evidence", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) { v.Design.Parts[1].Evidence = nil })
		}, Repository, Major, "without evidence", 96},
		{"evidence that does not exist", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) { v.Design.Parts[1].Evidence = []string{"E9"} })
		}, Repository, Major, "E9", 96},
		{"code that was not read", func(s *session.Session) { s.Code = nil }, Repository, Major, "code was not read", 96},
		{"no SHALL", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) { v.Requirements[0].Text = "It sends mails." })
		}, Specification, Blocker, "SHALL", 80},
		{"no test", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) { v.Requirements[0].Scenarios[0].Test = "" })
		}, Acceptance, Major, "R1.1", 96},
		{"no source", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) { v.Requirements[0].From = append(v.Requirements[0].From, 99) })
		}, Trace, Major, "S99", 96},
		{"a broken link is one finding", func(s *session.Session) {
			setSpec(s, func(v *plan.Spec) {
				one := &v.Requirements[0].Scenarios[0]
				one.Of = append(one.Of, plan.Criterion{Ticket: "gone", Text: "x"})
			})
		}, Trace, Major, "gone", 96},
		{"an assumption that nobody compared", assume("People read mails", nil), Design, Minor, "People read mails", 99},
		{"an unknown assumption", assume("The list is in a database", &session.Check{State: session.CheckUnknown}), Design, Minor, "database", 99},
		{"an unknown critical assumption", assume("The list is in a database", &session.Check{State: session.CheckUnknown, Critical: true}), Design, Major, "database", 96},
		{"a refuted assumption", assume("The list is in a database", &session.Check{State: session.CheckRefuted, Evidence: proof}), Design, Major, "shop.go:3: sqlite", 96},
		{"a refuted assumption with its question", func(s *session.Session) {
			assume("The list is in a database", &session.Check{State: session.CheckRefuted, Evidence: proof})(s)
			id := s.Assumptions()[0].ID
			s.Questions = []session.Question{{ID: "check-" + id, Title: "The code refutes an assumption"}}
			s.Brief.Risks = []string{session.OpenPointMark + "The code refutes the assumption " + id + ", which is wrong"}
		}, Design, Major, "sqlite", 96},
		{"an assumption about the needs", assume("needs: People forget to water", nil), Intent, Minor, "forget", 99},
		{"an assumption of a requirement", func(s *session.Session) {
			assume("The list is in a database", &session.Check{State: session.CheckUnknown})(s)
			setSpec(s, func(v *plan.Spec) {
				v.Requirements[0].From = append(v.Requirements[0].From, int(s.Assumptions()[0].ID[1]-'0'))
			})
		}, Specification, Minor, "database", 99},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := good()
			tt.change(s)
			report := check(t, s)
			if report.Score != tt.score {
				t.Errorf("score %d, want %d", report.Score, tt.score)
			}
			if !slices.ContainsFunc(report.Findings, func(f Finding) bool {
				return f.Category == tt.category && f.Severity == tt.severity && strings.Contains(f.Place+"\n"+f.Evidence+"\n"+f.Wrong+"\n"+f.Write, tt.says)
			}) {
				t.Errorf("no such finding in %+v", report.Findings)
			}
		})
	}
}

func TestVagueCriterion(t *testing.T) {
	s := good()
	old := plan.Hash(*s.Plan)
	spec, code := s.Specs[old], s.DesignCode[old]
	vague := "The mail is sent fast"
	s.Plan.Tickets[0].Acceptance[1] = vague
	spec.Requirements[0].Scenarios[1].Of[0].Text = vague
	hash := plan.Hash(*s.Plan)
	s.Specs[hash], s.DesignCode[hash] = spec, code
	report := check(t, s)
	if report.Score != 96 || len(report.Findings) != 1 || report.Findings[0].Category != Acceptance || report.Findings[0].Evidence != vague {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
}

// A topic that is not needed neither earns nor costs, and a confirmed assumption costs nothing.
func TestWhatCostsNothing(t *testing.T) {
	s := good()
	s.Plan.Tickets[0].Risk = "medium" // the design is normal now
	hash := plan.Hash(*s.Plan)
	for old, spec := range s.Specs {
		for _, topic := range plan.TopicsOf(plan.DepthNormal)[2:] {
			spec.Design.NotNeeded = append(spec.Design.NotNeeded, plan.DesignSkip{Topic: topic, Why: "Nothing changes there"})
		}
		s.Specs, s.DesignCode = map[string]plan.Spec{hash: spec}, map[string]session.DesignCode{hash: s.DesignCode[old]}
	}
	s.Brief.Assumptions = []string{"The list is in a file"}
	s.NumberStatements(session.NoMessage, nil)
	s.Checks = map[string]session.Check{s.Assumptions()[0].ID: {State: session.CheckConfirmed, Evidence: []session.Proof{{File: "list.go", Line: 1}}}}
	if report := check(t, s); report.Score != 100 {
		t.Errorf("score %d with %+v", report.Score, report.Findings)
	}
}

func TestNothingEarnsNothing(t *testing.T) {
	report := check(t, &session.Session{})
	if report.Score != 0 {
		t.Errorf("an empty session has %+v", report.Categories)
	}
}

func TestCheckChangesNothing(t *testing.T) {
	s := good()
	s.Questions = []session.Question{{ID: "q", Title: "Who pays"}}
	before, _ := json.Marshal(s)
	more := []Finding{{Category: Trace, Severity: Minor}, {Category: Design, Severity: Blocker}, {Category: "other", Severity: Blocker}, {Category: Design, Severity: "other"}}
	kept := slices.Clone(more)
	Check(Input{s}, rubric(t), more)
	after, _ := json.Marshal(s)
	if string(before) != string(after) || !slices.Equal(more, kept) {
		t.Error("Check changed what it got")
	}
}
