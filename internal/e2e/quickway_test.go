package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/bench"
	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/demo/demotest"
	"github.com/itumor/ideamill/internal/server"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	quickCase = "timer-mute"
	// quickSentence is all that the person types. The decision of the case is in it, because an answer has to quote the person.
	quickSentence = "The bell of our kitchen timer page wakes the baby, so I want a switch that silences it and " + quickSaid + "."
	quickSaid     = "keeps its position for the next visit"
)

// TestQuickStartWholeWay goes from one sentence to the issues. The person decides once: with the button of the card.
func TestQuickStartWholeWay(t *testing.T) {
	t.Setenv(github.TokenVariable, "") // the stand-in needs no token of a person
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	hub := demo.NewGitHub()
	address, stop, err := hub.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	old := len(hub.Issues())
	w := &demotest.Walker{T: t, Ctx: ctx, Base: startServer(t, ctx, server.Config{
		Listen: "127.0.0.1:0", Data: t.TempDir(), LLM: "fake", Model: quickAnswers(t), GitHubURL: address,
	})}

	// The sentence, as web/quickpage.mjs sends it.
	var created session.Session
	w.Post("/api/sessions", map[string]string{"title": quickSentence, "mode": "autonomous"}, &created)
	w.ID = created.ID
	w.Post(quickPath(w, "/quick"), map[string]string{"text": quickSentence, "repo": demo.Repo}, nil)
	card := waitForCard(w)
	if card.Target.Repo != demo.Repo || card.Target.Public == nil || card.Target.Problem != "" {
		t.Fatalf("the card goes to %+v, want %s without a problem", card.Target, demo.Repo)
	}

	// A step that is only a help does not end the run, so its sentence tells whether the answers fit.
	if last := card.Steps[len(card.Steps)-1]; !strings.Contains(last.Says, "after 0 improvements") {
		t.Errorf("the recorded answers do not lead to a good specification: %+v", card.Steps)
	}

	sess := w.Session()
	if sess.Stage != session.StagePlanned || len(sess.Approvals) != 0 || len(sess.Issues) != 0 {
		t.Errorf("before the decision the stage is %q, with %d approvals and %d issues", sess.Stage, len(sess.Approvals), len(sess.Issues))
	}
	said := 0
	for _, m := range sess.Messages {
		if m.Role == "person" {
			said++
		}
	}
	if said != 1 || len(sess.Questions) != 0 {
		t.Errorf("the person said %d things and has %d questions, want one sentence and no question", said, len(sess.Questions))
	}

	press(w, hub, *card.Target.Public)
	checkQuickIssues(t, hub.Issues()[old:], w.Session())
	for _, write := range hub.Writes() {
		if slices.Contains(write.Labels, "factory") {
			t.Errorf("%s %s gave the label factory, and nobody decided that", write.Method, write.Path)
		}
	}
}

type quickCard struct {
	State, Reason string
	Steps         []session.QuickStep
	Target        struct {
		Repo    string
		Public  *bool
		Problem string
	}
}

func quickPath(w *demotest.Walker, below string) string { return "/api/sessions/" + w.ID + below }

// waitForCard looks until the run has ended, as the page does, and returns what it says then.
func waitForCard(w *demotest.Walker) quickCard {
	w.T.Helper()
	look := time.NewTicker(20 * time.Millisecond)
	defer look.Stop()
	for {
		var card quickCard
		w.Get(quickPath(w, "/quick"), &card)
		switch card.State {
		case session.QuickReady:
			return card
		case session.QuickRunning:
		default:
			w.T.Fatalf("the run is %q: %s: %+v", card.State, card.Reason, card.Steps)
		}
		select {
		case <-look.C:
		case <-w.Ctx.Done():
			w.T.Fatalf("the run does not end: %+v", card.Steps)
		}
	}
}

// press does the calls of one press of the button, in the order of web/roadmappage.mjs. The button asks once more only if
// the dry run finds what the card did not show, and that would be a second decision.
func press(w *demotest.Walker, hub *demo.GitHub, public bool) {
	w.T.Helper()
	var hashes demotest.Hashes
	w.Get(quickPath(w, "/readiness"), &hashes)
	if n := len(hub.Writes()); n != 0 {
		w.T.Errorf("%d writes before the decision", n)
	}

	w.Post(quickPath(w, "/approve"), hashes, nil)
	publish := func(dry bool) (result struct {
		tracker.Result
		Public bool
	}) {
		w.T.Helper()
		w.Post(quickPath(w, "/publish"), map[string]any{"dry_run": dry, "plan_sha256": hashes.Plan, "repo": demo.Repo}, &result)
		return result
	}
	if dry := publish(true); len(dry.Doubles) != 0 || dry.Public != public {
		w.T.Fatalf("the button asks once more: doubles %+v, public %v, and the card said %v", dry.Doubles, dry.Public, public)
	}
	if n := len(hub.Writes()); n != 0 {
		w.T.Errorf("%d writes before the issues are created", n)
	}
	publish(false)
}

// checkQuickIssues wants one issue for each epic and each ticket, and no other.
func checkQuickIssues(t *testing.T, issues []demo.Issue, sess *session.Session) {
	t.Helper()
	titles := map[string]string{}
	for _, e := range sess.Plan.Epics {
		titles[e.Key] = e.Title
	}
	for _, ticket := range sess.Plan.Tickets {
		titles[ticket.Key] = ticket.Title
	}
	if len(sess.Plan.Epics) == 0 || len(sess.Plan.Tickets) == 0 {
		t.Fatalf("the plan has %d epics and %d tickets", len(sess.Plan.Epics), len(sess.Plan.Tickets))
	}
	if len(issues) != len(titles) || sess.Stage != session.StagePublished {
		t.Errorf("%d new issues in the stage %q, want %d in %q", len(issues), sess.Stage, len(titles), session.StagePublished)
	}
	for key, title := range titles {
		n := 0
		for _, issue := range issues {
			if issue.Number == sess.Issues[key].Number && issue.Title == title {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s has %d issues, want 1", key, n)
		}
	}
	for _, issue := range issues {
		if slices.Contains(issue.Labels, "factory") {
			t.Errorf("issue %d has the label factory", issue.Number)
		}
	}
}

// quickAnswers writes the answers of the model for the case in the order of the run, and returns the file. The case starts
// from a brief, so the answer of the interview is made from it. What the benchmark does not need stands in way/<case>.json.
func quickAnswers(t *testing.T) string {
	t.Helper()
	cases, err := bench.Cases()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cases, func(c bench.Case) bool { return c.Name == quickCase })
	if i < 0 || cases[i].Brief == nil {
		t.Fatalf("the benchmark has no case %s with a brief", quickCase)
	}
	data, err := os.ReadFile(filepath.Join("..", "bench", "way", quickCase+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var way struct {
		Proposal       map[string][]map[string]string
		Sources        map[string][]int // name of a requirement -> numbers of its statements
		Design, Review []json.RawMessage
	}
	if err := json.Unmarshal(data, &way); err != nil {
		t.Fatal(err)
	}

	answers := []any{interviewAnswer(t, *cases[i].Brief, way.Proposal)}
	plan, requirements := cases[i].Answers[:len(cases[i].Answers)-1], cases[i].Answers[len(cases[i].Answers)-1]
	for _, one := range plan {
		answers = append(answers, one)
	}
	// The repo of the stand-in has nothing about a timer. None of the assumptions is about the code.
	var none []map[string]any
	for n := range 20 {
		none = append(none, map[string]any{"id": fmt.Sprintf("S%d", n+1), "technical": false, "state": "unknown", "evidence": []any{}, "tickets": []any{}})
	}
	answers = append(answers,
		map[string]any{"files": []any{}},
		map[string]any{"assumptions": none, "more": []any{}},
		withSources(t, requirements, way.Sources))
	for _, one := range slices.Concat(way.Design, way.Review) {
		answers = append(answers, one)
	}

	if data, err = json.Marshal(answers); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// withSources returns the recorded requirements, in which each one names its statements. The case leaves them out.
func withSources(t *testing.T, recorded json.RawMessage, sources map[string][]int) map[string]any {
	t.Helper()
	var answer map[string]any
	if err := json.Unmarshal(recorded, &answer); err != nil {
		t.Fatal(err)
	}
	for _, one := range answer["requirements"].([]any) {
		r := one.(map[string]any)
		r["from"] = sources[r["name"].(string)]
	}
	return answer
}

// interviewAnswer is the brief of the case as the model answers it after the sentence. The sentence does not say what is in
// the proposal, so each entry is an assumption with its reason.
func interviewAnswer(t *testing.T, brief session.Brief, proposal map[string][]map[string]string) map[string]any {
	t.Helper()
	data, err := json.Marshal(brief)
	if err != nil {
		t.Fatal(err)
	}
	var b map[string]any
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	for _, d := range b["decisions"].([]any) {
		d.(map[string]any)["said"] = quickSaid
	}
	assumptions, reasons := []string{}, []map[string]string{}
	for _, part := range slices.Sorted(maps.Keys(proposal)) {
		for _, entry := range proposal[part] {
			text := part + ": " + strings.TrimSpace(entry["text"])
			assumptions = append(assumptions, text)
			reasons = append(reasons, map[string]string{"assumption": text, "why": "The sentence does not say it, and it is easy to change.", "topic": "none"})
		}
	}
	b["assumptions"] = assumptions
	return map[string]any{
		"say": "I decided the rest.", "against": "The sound of the device can be turned off already.", "verdict": "ready", "reason": "", "exists": "",
		"questions": []any{}, "contradictions": []any{}, "facts": []any{}, "reasons": reasons, "open_points": []any{}, "settled": []any{}, "replaced": []any{},
		"proposal": proposal, "brief": b,
	}
}
