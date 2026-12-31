package lessons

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
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// model gives one answer after the other and keeps the requests.
type model struct {
	answers  []reply
	requests []llm.Request
}

func (m *model) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	m.requests = append(m.requests, r)
	if len(m.answers) == 0 {
		return nil, errors.New("no answer is left")
	}
	next := m.answers[0]
	m.answers = m.answers[1:]
	return json.Marshal(next)
}

var (
	merged   = session.Progress{State: session.ProgressMerged}
	refused  = session.Progress{State: session.ProgressStuck, Cause: session.CauseRefused, Reason: "Two things in one"}
	cameBack = session.Progress{State: session.ProgressMerged, StuckBefore: session.CauseGivenUp}
	building = session.Progress{State: session.ProgressBuilding}
)

// published returns a session whose tickets have these results. The first has the issue 1. Only a merged one has a goal.
func published(repo string, results ...session.Progress) *session.Session {
	sess := &session.Session{
		ID: repo, Stage: session.StagePublished, Plan: &plan.Plan{}, Issues: map[string]session.Issue{}, Progress: map[string]session.Progress{},
	}
	for i, p := range results {
		key := fmt.Sprintf("t%d", i+1)
		t := plan.Ticket{Key: key, Title: "Ticket " + key, Build: []string{"a", "b"}, Acceptance: []string{"c"}}
		if p == merged {
			t.Goal = "The user can see the list"
		}
		sess.Plan.Tickets = append(sess.Plan.Tickets, t)
		sess.Issues[key] = session.Issue{Repo: "octo/" + repo, Number: i + 1}
		sess.Progress[key] = p
	}
	return sess
}

func open(t *testing.T) (*Book, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b, dir
}

func ids(numbers ...int) []string {
	out := []string{}
	for _, n := range numbers {
		out = append(out, fmt.Sprintf("octo/shop#%d", n))
	}
	return out
}

// fill puts n proposed rules into the book and returns their ids.
func fill(t *testing.T, b *Book, n int) []string {
	t.Helper()
	made := []string{}
	err := b.change(func(c *content) error {
		for range n {
			id, err := newID()
			if err != nil {
				return err
			}
			made = append(made, id)
			c.Rules = append(c.Rules, Rule{ID: id, Text: "Rule " + id, Tickets: []Ticket{}, State: StateProposed, Created: now()})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestRuleNeedsThreeTickets(t *testing.T) {
	sessions := []*session.Session{published("shop", refused, cameBack, merged, building)}
	for _, c := range []struct {
		about   string
		tickets []string
		want    int
	}{
		{"three", ids(1, 2, 3), 3},
		{"two", ids(1, 2), 0},
		{"none", nil, 0},
		{"one of three is named twice", ids(1, 2, 2), 0},
		{"one of three is invented", ids(1, 2, 99), 0},
		{"one of three has no result yet", ids(1, 2, 4), 0},
		{"an invented one beside three", ids(99, 3, 2, 1), 3},
	} {
		t.Run(c.about, func(t *testing.T) {
			b, _ := open(t)
			m := &model{answers: []reply{{[]answer{{"Build one thing in each ticket.", c.tickets}}}}}
			made, err := Propose(t.Context(), m, b, sessions)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := b.List()
			if err != nil || len(stored) != len(made) {
				t.Fatalf("stored %+v, %v, made %+v", stored, err, made)
			}
			if c.want == 0 {
				if len(made) != 0 {
					t.Errorf("made %+v", made)
				}
				return
			}
			if len(made) != 1 || len(made[0].Tickets) != c.want || made[0].State != StateProposed {
				t.Fatalf("made %+v", made)
			}
			if got := made[0].Tickets[0]; got.ID != "octo/shop#1" || got.Title != "Ticket t1" || got.Outcome != OutcomeStuck || got.Cause != session.CauseRefused {
				t.Errorf("the first ticket is %+v", got)
			}
		})
	}
}

func TestProposeAsksOnlyWithEnoughResults(t *testing.T) {
	for about, sess := range map[string]*session.Session{
		"two results":       published("shop", refused, merged, building),
		"nothing got stuck": published("shop", merged, merged, merged),
	} {
		b, _ := open(t)
		m := &model{}
		if _, err := Propose(t.Context(), m, b, []*session.Session{sess}); !errors.Is(err, ErrTooFew) || len(m.requests) != 0 {
			t.Errorf("%s: %v after %d requests", about, err, len(m.requests))
		}
	}
}

func TestProposeRequestAndRepeats(t *testing.T) {
	b, _ := open(t)
	sessions := []*session.Session{published("shop", refused, cameBack, merged, building)}
	first := reply{[]answer{{" Build one\nthing. ", ids(1, 2, 3)}}}
	m := &model{answers: []reply{first, {[]answer{{"build ONE thing.", ids(1, 2, 3)}}}}}
	made, err := Propose(t.Context(), m, b, sessions)
	if err != nil || len(made) != 1 || made[0].Text != "Build one thing." {
		t.Fatalf("made %+v, %v", made, err)
	}
	if _, err := b.Reject(made[0].ID); err != nil {
		t.Fatal(err)
	}
	if again, err := Propose(t.Context(), m, b, sessions); err != nil || len(again) != 0 {
		t.Errorf("a rejected rule came again: %+v, %v", again, err)
	}

	var got question
	if err := json.Unmarshal([]byte(m.requests[1].Prompt), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Tickets) != 3 || got.Tickets[0].Reason != "Two things in one" || !slices.Contains(got.Tickets[0].Missing, "goal") || got.Tickets[0].Build != 2 {
		t.Errorf("tickets %+v", got.Tickets)
	}
	if len(got.Earlier) != 1 || got.Earlier[0] != (shownRule{"Build one thing.", StateRejected}) {
		t.Errorf("earlier %+v", got.Earlier)
	}
	if strings.Contains(m.requests[1].System, "Two things in one") {
		t.Error("a text of other people is among the rules for the model")
	}
}

func TestProposeRefusesBadForm(t *testing.T) {
	sessions := []*session.Session{published("shop", refused, refused, merged)}
	for about, text := range map[string]string{
		"empty": " ", "too long": strings.Repeat("a", maxText+1), "three sentences": "Do this. Do that. And this",
	} {
		b, _ := open(t)
		bad := reply{[]answer{{text, ids(1, 2, 3)}}}
		m := &model{answers: []reply{bad, bad}}
		if _, err := Propose(t.Context(), m, b, sessions); err == nil || len(m.requests) != 2 {
			t.Errorf("%s: %v after %d requests", about, err, len(m.requests))
		}
		if all, _ := b.List(); len(all) != 0 {
			t.Errorf("%s: stored %+v", about, all)
		}
	}
}

func TestSentences(t *testing.T) {
	for text, want := range map[string]int{
		"": 0, "Write one thing": 1, "Write one thing.": 1, "Write 3.5 things. Then stop!": 2,
		"Name a limit, e.g. 5 MB. Give an example (such as \"a.txt\").": 2, "One. Two. Three.": 3,
	} {
		if got := sentences(text); got != want {
			t.Errorf("%q has %d sentences, want %d", text, got, want)
		}
	}
}

func TestPromptHasRoomForBothOutcomes(t *testing.T) {
	long := refused
	long.Reason = strings.Repeat("ä", 5000)
	results := slices.Repeat([]session.Progress{long}, 200)
	results = append(results, merged, merged)
	q, shown := ask(resultsOf([]*session.Session{published("shop", results...)}), nil)
	data, err := json.Marshal(q)
	if err != nil || len(data) > maxPrompt+1000 {
		t.Errorf("%d bytes, %v", len(data), err)
	}
	at := func(r Ticket) bool { return r.Outcome == OutcomeAtOnce }
	if !slices.ContainsFunc(shown, at) || len(shown) != len(q.Tickets) || len(shown) == len(results) {
		t.Errorf("%d tickets are shown, %d in the question", len(shown), len(q.Tickets))
	}
}

func TestAtMostTwentyAcceptedRules(t *testing.T) {
	b, dir := open(t)
	made := fill(t, b, MaxAccepted+1)
	last := made[MaxAccepted]
	for _, id := range made[:MaxAccepted] {
		if _, err := b.Accept(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Accept(last); !errors.Is(err, ErrFull) {
		t.Errorf("rule 21: %v", err)
	}
	if _, err := b.Accept(made[0]); err != nil {
		t.Errorf("accepting an accepted one again: %v", err)
	}

	// What counts is in lessons.json, which only the owner can read, and survives a new start.
	info, err := os.Stat(filepath.Join(dir, "lessons.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lessons.json: %v, %v", info, err)
	}
	if b, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	if active, err := b.Active(); err != nil || len(active) != MaxAccepted {
		t.Fatalf("%d active rules, %v", len(active), err)
	}

	if _, err := b.TurnOff(made[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Accept(last); err != nil {
		t.Errorf("after one was turned off: %v", err)
	}
	active, err := b.Active()
	if err != nil || len(active) != MaxAccepted || slices.ContainsFunc(active, func(r Rule) bool { return r.ID == made[0] }) {
		t.Errorf("active %+v, %v", active, err)
	}
	if all, _ := b.List(); len(all) != MaxAccepted+1 || all[0].State != StateOff {
		t.Errorf("a rule that is off is not in the list: %+v", all[0])
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files are left: %v", files)
	}
}

func TestDecisions(t *testing.T) {
	b, dir := open(t)
	id := fill(t, b, 1)[0]
	for i, step := range []struct {
		do    func(string) (Rule, error)
		err   error
		state string
	}{
		{b.TurnOff, ErrNotAccepted, StateProposed}, {b.Reject, nil, StateRejected}, {b.TurnOff, ErrNotAccepted, StateRejected},
		{b.Accept, nil, StateAccepted}, {b.Reject, ErrAccepted, StateAccepted}, {b.TurnOff, nil, StateOff}, {b.Accept, nil, StateAccepted},
	} {
		if _, err := step.do(id); !errors.Is(err, step.err) {
			t.Errorf("step %d: %v, want %v", i, err, step.err)
		}
		if all, err := b.List(); err != nil || all[0].State != step.state {
			t.Errorf("step %d: %+v, %v", i, all, err)
		}
	}
	if _, err := b.Accept("../x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Active(); err == nil {
		t.Error("a broken file counts as no rules")
	}
}

func TestRuleShowsTicketsBeforeAndAfter(t *testing.T) {
	old := published("old", refused, cameBack, merged, building)
	with := published("new", merged, merged, refused)
	with.Lessons = session.KeySet{"r1": true}
	with.Archived = true
	draft := published("draft", merged, refused)
	draft.Stage = session.StagePlanned
	sessions := []*session.Session{old, with, draft}

	before, after := Effect("r1", sessions)
	if before != (Count{AtOnce: 1, Stuck: 2}) || after != (Count{AtOnce: 2, Stuck: 1}) {
		t.Errorf("before %+v, after %+v", before, after)
	}
	before, after = Effect("r2", sessions)
	if before != (Count{AtOnce: 3, Stuck: 3}) || after != (Count{}) {
		t.Errorf("a rule of no plan: before %+v, after %+v", before, after)
	}
}

func TestCompare(t *testing.T) {
	got := Compare([]*session.Session{published("shop", refused, cameBack, merged, building)})
	if got.Stuck.Tickets != 2 || got.AtOnce.Tickets != 1 || got.Stuck.Score >= got.AtOnce.Score || got.Stuck.Build != 2 || got.Stuck.Acceptance != 1 {
		t.Errorf("comparison %+v", got)
	}
	if got.Stuck.Missing["goal"] != 2 || got.AtOnce.Missing["goal"] != 0 || got.Stuck.Causes[session.CauseRefused] != 1 || got.Stuck.Causes[session.CauseGivenUp] != 1 {
		t.Errorf("comparison %+v", got)
	}
}
