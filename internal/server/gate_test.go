package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const openQuestion = "Who waters the plants in August?"

// gatedServer is a server as Run makes it. rubric is the text of the file for --rubric, empty for the embedded one.
func gatedServer(t *testing.T, rubric string) *Server {
	t.Helper()
	cfg := Config{Listen: testListen, Data: t.TempDir()}
	if rubric != "" {
		cfg.Rubric = filepath.Join(t.TempDir(), "rubric.json")
		if err := os.WriteFile(cfg.Rubric, []byte(rubric), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := newServer(cfg, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	s.gated = true
	return s
}

// complete gives the session of planned a specification with 100 points.
func complete(t *testing.T, s *Server) (id, hash string) {
	t.Helper()
	id, hash = planned(t, s)
	evidence := []session.Evidence{{ID: "E1", File: "list.go", Line: 7, Quote: "type List", Says: "There is a list"}}
	change(t, s, id, func(v *session.Session) {
		v.Brief.Problem, v.Brief.Users, v.Brief.Outcome = "Plants die", "A team with plants", "No plant dies in a month"
		v.Brief.OutOfScope = []string{"Text messages"}
		v.Repos = map[string]session.RepoContent{"octo/shop": {Names: []string{"list.go"}}}
		v.Code = map[string]session.Code{"octo/shop": {Commit: "abc", Files: []session.CodeFile{{Path: "list.go"}}, Evidence: evidence}}
		v.DesignCode = map[string]session.DesignCode{hash: {Plan: hash, Repo: "octo/shop", Commit: "abc", Evidence: evidence}}
		v.Proposal = map[string][]session.ProposalEntry{}
		for _, part := range session.ProposalParts() {
			v.Proposal[part] = []session.ProposalEntry{{Text: session.NoneText}}
		}
		v.Proposal[session.PartNeeds] = []session.ProposalEntry{{Text: "People forget to water"}}
		v.Proposal[session.PartSuccess] = []session.ProposalEntry{{Text: "No plant dies within 30 days"}}
	})
	change(t, s, id, func(v *session.Session) { // the statements have their numbers now
		var from []int
		for _, st := range v.ConfirmedStatements() {
			if n, err := strconv.Atoi(strings.TrimPrefix(st.ID, "S")); err == nil && st.Kind != session.KindOutOfScope {
				from = append(from, n)
			}
		}
		spec := plan.Spec{Design: &plan.Design{Depth: plan.DepthSmall, Parts: []plan.DesignPart{
			{Topic: plan.TopicCurrentState, Text: "There is a list of plants.", Evidence: []string{"E1"}},
			{Topic: plan.TopicArchitecture, Text: "A timer reads the list each Monday.", Evidence: []string{"E1"}},
		}}}
		for _, ticket := range v.Plan.Tickets {
			spec.Last++
			r := plan.Requirement{
				ID: fmt.Sprintf("R%d", spec.Last), Epic: ticket.Epic, Name: "List of " + ticket.Key, Kind: "functional",
				Text: "The system SHALL list the plants for " + ticket.Key + ".", From: from,
			}
			for i, criterion := range ticket.Acceptance {
				r.Scenarios = append(r.Scenarios, plan.Scenario{
					ID: fmt.Sprintf("%s.%d", r.ID, i+1), Name: fmt.Sprintf("Case %d", i+1), When: []string{"a person adds a plant"}, Then: []string{"the list answers"},
					Of: []plan.Criterion{{Ticket: ticket.Key, Text: criterion}}, Test: "Add 3 plants and count them",
				})
			}
			spec.Requirements = append(spec.Requirements, r)
		}
		v.Specs = map[string]plan.Spec{hash: spec}
	})
	wantPoints(t, s, id, 100)
	return id, hash
}

func wantPoints(t *testing.T, s *Server, id string, want int) {
	t.Helper()
	if got := answer[qualityReport](t, call(s, "GET", "/api/sessions/"+id+"/quality", ""), http.StatusOK); got.Score != want {
		t.Fatalf("score %d, want %d: %+v", got.Score, want, got.Findings)
	}
}

// publishComplete approves and publishes the plan of complete, and forgets the calls for it.
func publishComplete(t *testing.T, s *Server, h *labelHub, id, hash string) {
	t.Helper()
	answer[session.Session](t, approveBoth(s, id, hash, report(t, s, id).SpecHash), http.StatusOK)
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	h.calls, h.writes = nil, nil
}

// assume adds so many assumptions that nobody confirmed. Each costs one point, and none is critical.
func assume(t *testing.T, s *Server, id string, n int) {
	t.Helper()
	change(t, s, id, func(v *session.Session) {
		for i := range n {
			v.Brief.Assumptions = append(v.Brief.Assumptions, fmt.Sprintf("Person %d likes plants", i+1))
		}
	})
}

// wantRefused wants a release to be refused before any call to GitHub, with these words in the answer.
func wantRefused(t *testing.T, s *Server, h *labelHub, id, hash string, words ...string) {
	t.Helper()
	w := releaseThem(t, s, id, hash, "octo/shop", "send", "store")
	wantError(t, w, http.StatusConflict)
	for _, part := range words {
		if !strings.Contains(w.Body.String(), part) {
			t.Errorf("the answer is %s, want %q in it", w.Body, part)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestRunRefusesPlanWithoutSpecification(t *testing.T) {
	old := sessionServer(t)
	h := withLabelHub(t, old)
	id, hash := published(t, old, h, goodPlan())
	t.Setenv(github.TokenVariable, "") // should the gate be open, the test must not reach the real GitHub

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	stop, end := context.WithCancel(ctx)
	defer end()
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := Run(stop, Config{Listen: "127.0.0.1:0", Data: old.cfg.Data}, in)
		in.Close()
		done <- err
	}()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("no address: %v, Run: %v", err, <-done)
	}
	_, url, _ := strings.Cut(strings.TrimSpace(line), ": ")
	body := text(t, map[string]any{"plan_sha256": hash, "repo": "octo/shop", "keys": []string{"store"}})
	req, err := http.NewRequestWithContext(ctx, "POST", url+"/api/sessions/"+id+"/release", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(got), "Write the specification") {
		t.Errorf("status %d, answer %s", res.StatusCode, got)
	}
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
	end()
	if err := <-done; err != nil {
		t.Errorf("Run: %v", err)
	}
}

func TestGateNamesTheOpenQuestionAt97Points(t *testing.T) {
	s := gatedServer(t, `{"threshold": 90, "points": {"intent": 15, "scope": 10, "repository": 10, "design": 15, "specification": 20, "acceptance": 15,
		"tasks": 10, "trace": 5}, "deductions": {"blocker": "all", "major": 3, "minor": 1}}`)
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	publishComplete(t, s, h, id, hash)
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{{ID: "q1", Title: "Holidays", Text: openQuestion}}
	})
	wantPoints(t, s, id, 97)
	wantRefused(t, s, h, id, hash, openQuestion)
}

func TestGateReleasesAt90Points(t *testing.T) {
	s := gatedServer(t, "")
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	assume(t, s, id, 10)
	publishComplete(t, s, h, id, hash)
	wantPoints(t, s, id, 90)
	got := answer[tracker.ReleaseResult](t, releaseThem(t, s, id, hash, "octo/shop", "send", "store"), http.StatusOK)
	writes := factoryWrites(h)
	if len(got.Released) != 2 || len(writes) != 3 || writes[0] != "POST /issues/2/labels factory" || writes[2] != "POST /issues/3/labels factory" {
		t.Errorf("got %+v, writes %q", got, writes)
	}
}

func TestGateRefusesAt89Points(t *testing.T) {
	s := gatedServer(t, "")
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	assume(t, s, id, 11)
	publishComplete(t, s, h, id, hash)
	wantPoints(t, s, id, 89)
	for _, check := range answer[qualityReport](t, call(s, "GET", "/api/sessions/"+id+"/quality", ""), http.StatusOK).Checks {
		if check.OK != (check.Name != "score") {
			t.Errorf("check %+v", check)
		}
	}
	wantRefused(t, s, h, id, hash, "89 of 100", "90")
}

func TestGateNamesAllReasons(t *testing.T) {
	s := gatedServer(t, "")
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	publishComplete(t, s, h, id, hash)
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{{ID: "q1", Title: "Holidays", Text: openQuestion}}
		delete(v.Proposal, session.PartSuccess)
		v.Specs[hash].Requirements[0].Scenarios[0].Plain = true
	})
	wantRefused(t, s, h, id, hash, openQuestion, "success criterion", "R1.1")
}

// The first check passes, and the session changes before tracker.Release reads it again.
func TestGateRefusesPlanChangedAfterCheck(t *testing.T) {
	hushLog(t)
	for name, edit := range map[string]func(t *testing.T, s *Server, id string){
		"another plan": func(t *testing.T, s *Server, id string) {
			p := goodPlan()
			p.Tickets[0].Title = "Another title"
			save(t, s, id, p)
		},
		"a new question": func(t *testing.T, s *Server, id string) {
			change(t, s, id, func(v *session.Session) { v.Questions = []session.Question{{ID: "q1", Text: openQuestion}} })
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := gatedServer(t, "")
			h := withLabelHub(t, s)
			id, hash := complete(t, s)
			publishComplete(t, s, h, id, hash)
			opened := false
			open := s.openPublisher
			s.openPublisher = func() (*github.Client, error) { // after the check of the server
				opened = true
				edit(t, s, id)
				return open()
			}
			wantRefused(t, s, h, id, hash)
			if !opened {
				t.Error("the first check has refused already")
			}
		})
	}
}

func TestDraftDownloadNamesFailedChecks(t *testing.T) {
	s := gatedServer(t, "")
	id, hash := complete(t, s)
	proposal := "openspec/changes/ideamill-" + id + "/proposal.md"
	if got := unpacked(t, download(s, id))[proposal]; strings.Contains(got, "DRAFT") {
		t.Errorf("a ready specification is called a draft:\n%s", got)
	}
	change(t, s, id, func(v *session.Session) {
		v.Questions = []session.Question{{ID: "q1", Text: openQuestion + "\n## Why <b>"}}
		v.Specs[hash].Requirements[0].Scenarios[1].Test = ""
	})
	texts := unpacked(t, download(s, id))
	lines := strings.Split(texts[proposal], "\n")
	if lines[0] != "# Proposal" || !strings.Contains(lines[2], "DRAFT") || !strings.Contains(lines[2], openQuestion) || !strings.Contains(lines[2], "R1.2") || strings.Contains(lines[2], "<b>") {
		t.Errorf("proposal.md starts with %q", lines[:3])
	}
	var files []openspec.File
	for name, text := range texts {
		files = append(files, openspec.File{Name: name, Text: text})
	}
	if err := openspec.CheckSpecFiles(files); err != nil {
		t.Error(err)
	}
}

func TestDraftInNewRepoAndPullRequest(t *testing.T) {
	s := gatedServer(t, "")
	h := withCreationHub(t, s)
	id, hash := complete(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Repo = ""
		delete(v.Proposal, session.PartSuccess)
	})
	proposal := "openspec/changes/ideamill-" + id + "/proposal.md"
	wantDraft := func(where string) {
		t.Helper()
		if text := h.files[proposal]; !strings.Contains(text, "DRAFT") || !strings.Contains(text, "success criterion") {
			t.Errorf("%s: proposal.md is\n%s", where, text)
		}
	}
	answer[session.Session](t, approveBoth(s, id, hash, report(t, s, id).SpecHash), http.StatusOK)
	answer[tracker.NewRepoResult](t, createIt(t, s, id, hash, nil), http.StatusOK)
	wantDraft("new repo")

	h.files = nil
	answer[publishReport](t, publish(s, id, hash, "octo/shop", false), http.StatusOK)
	answer[tracker.SpecificationResult](t, bring(t, s, id, hash, "octo/shop"), http.StatusOK)
	wantDraft("pull request")
}

func TestPlanWithoutSpecificationIsNoDraft(t *testing.T) {
	s := gatedServer(t, "")
	id := scoped(t, s)
	save(t, s, id, specPlan())
	for name, text := range unpacked(t, download(s, id)) {
		if strings.Contains(text, "DRAFT") {
			t.Errorf("%s is called a draft:\n%s", name, text)
		}
	}
}

func TestPublishWarnsWhenNotReady(t *testing.T) {
	s := gatedServer(t, "")
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	change(t, s, id, func(v *session.Session) { v.Questions = []session.Question{{ID: "q1", Text: openQuestion}} })
	answer[session.Session](t, approveBoth(s, id, hash, report(t, s, id).SpecHash), http.StatusOK)
	for _, dryRun := range []bool{true, false} {
		if got := answer[publishReport](t, publish(s, id, hash, "octo/shop", dryRun), http.StatusOK); !strings.Contains(got.Warning, openQuestion) {
			t.Errorf("dry run %v: the warning is %q", dryRun, got.Warning)
		}
	}
	if len(h.issues) != 3 || len(factoryWrites(h)) != 0 {
		t.Errorf("%d issues, writes %v", len(h.issues), h.writes)
	}
	change(t, s, id, func(v *session.Session) { v.Questions = nil })
	if got := answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK); got.Warning != "" {
		t.Errorf("a ready specification has the warning %q", got.Warning)
	}
}

// What the review found costs points, and the gate judges the score that the page shows.
func TestGateCountsTheReview(t *testing.T) {
	s := gatedServer(t, "")
	h := withLabelHub(t, s)
	id, hash := complete(t, s)
	publishComplete(t, s, h, id, hash)
	change(t, s, id, func(v *session.Session) {
		v.Reviews = map[string]session.Review{plan.HashSpec(v.Specs[hash]): {Plan: hash, Findings: []session.ReviewFinding{
			{Category: "design", Severity: "blocker", Place: "Design", Quote: "A timer", Wrong: "Nobody starts the timer", Write: "Say who starts it"},
		}}}
	})
	wantPoints(t, s, id, 85)
	wantRefused(t, s, h, id, hash, "85 of 100")
	if got := unpacked(t, download(s, id))["openspec/changes/ideamill-"+id+"/proposal.md"]; !strings.Contains(got, "DRAFT") {
		t.Errorf("the download is no draft:\n%s", got)
	}
	if got := answer[publishReport](t, publish(s, id, hash, "octo/shop", true), http.StatusOK); !strings.Contains(got.Warning, "85 of 100") {
		t.Errorf("the warning is %q", got.Warning)
	}
}
