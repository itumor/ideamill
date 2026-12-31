package make

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// recorder keeps the requests that go to the fake model.
type recorder struct {
	llm.Provider
	requests []llm.Request
}

func (r *recorder) Complete(ctx context.Context, q llm.Request) (json.RawMessage, error) {
	r.requests = append(r.requests, q)
	return r.Provider.Complete(ctx, q)
}

func fake(t *testing.T, answers ...any) *recorder {
	t.Helper()
	data, err := json.Marshal(answers)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := llm.NewFake(path)
	if err != nil {
		t.Fatal(err)
	}
	return &recorder{Provider: f}
}

// run makes a plan and checks the number of questions to the model.
func run(t *testing.T, model *recorder, brief session.Brief, calls int) *Result {
	t.Helper()
	result, err := Plan(context.Background(), model, brief)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.requests) != calls {
		t.Fatalf("%d questions to the model, want %d", len(model.requests), calls)
	}
	return result
}

func briefOf(scope ...string) session.Brief {
	return session.Brief{Problem: "Receipts get lost.", Outcome: "Every receipt is found.", InScope: scope}
}

func ticket(key, epic, covers string, after ...string) plan.Ticket {
	return withLists(plan.Ticket{
		Key: key, Epic: epic, Title: "Ticket " + key, Goal: "The user can use " + key,
		Build:      []string{"The part " + key},
		Acceptance: []string{"The list shows 3 receipts", "A file over 5 MB is refused"},
		Tests:      []string{"Add 3 receipts and count them"},
		NotIn:      []string{"Sharing with others"},
		After:      after, Risk: "low", Covers: []string{covers},
	})
}

func epicOf(key, milestone string, covers ...string) epic {
	return epic{plan.Epic{Key: key, Title: key, Goal: "Goal of " + key, Milestone: milestone}, covers}
}

func outlineOf(milestones []string, epics ...epic) outline {
	o := outline{Summary: "A box for receipts.", Epics: epics}
	for _, key := range milestones {
		o.Milestones = append(o.Milestones, plan.Milestone{Key: key, Title: key, Goal: "Goal of " + key})
	}
	return o
}

func keys(tickets []plan.Ticket) []string {
	out := []string{}
	for _, t := range tickets {
		out = append(out, t.Key)
	}
	return out
}

func wantGood(t *testing.T, r *Result) {
	t.Helper()
	if !r.good() {
		t.Fatalf("problems are left: %+v, low: %+v", r.Problems, r.Low)
	}
}

func TestMakeCoversScopeAndRepairsCircle(t *testing.T) {
	scope := []string{"add a receipt", "list receipts", "search receipts", "export as CSV", "delete a receipt"}
	model := fake(t,
		outlineOf([]string{"m1", "m2"}, epicOf("box", "m1", scope[:3]...), epicOf("care", "m2", scope[3:]...)),
		ticketList{[]plan.Ticket{
			ticket("add", "box", scope[0], "list"), ticket("list", "box", scope[1], "add"), ticket("search", "box", scope[2], "list"),
		}},
		ticketList{[]plan.Ticket{ticket("export", "wrong", scope[3], "list"), ticket("delete", "care", scope[4], "list")}},
		changes{},
		changes{Tickets: []plan.Ticket{ticket("add", "box", scope[0])}},
	)
	result := run(t, model, briefOf(scope...), 5)
	wantGood(t, result)

	var covered []string
	for _, ticket := range result.Plan.Tickets {
		covered = append(covered, ticket.Covers...)
	}
	if !slices.Equal(covered, scope) {
		t.Errorf("covered %q, want %q", covered, scope)
	}
	if waves, err := plan.Order(result.Plan); err != nil || len(waves) != 3 {
		t.Errorf("order: %d waves, %v", len(waves), err)
	}
	if got := result.Plan.Tickets[3].Epic; got != "care" {
		t.Errorf("a ticket went to the epic %q, want the one that was asked for", got)
	}
	for i, key := range []string{"box", "care"} {
		var data struct {
			Epics   []onlyKey `json:"epics"`
			Tickets []onlyKey `json:"tickets"`
			Epic    string    `json:"epic"`
		}
		if err := json.Unmarshal([]byte(model.requests[i+1].Prompt), &data); err != nil {
			t.Fatal(err)
		}
		if data.Epic != key || len(data.Epics) != 2 || len(data.Tickets) != 3*i {
			t.Errorf("the question for the epic %s holds %+v", key, data)
		}
	}
	if !strings.Contains(model.requests[4].Prompt, "wait for each other in a circle: add, list") {
		t.Error("the repair does not name the circle")
	}
}

// onlyKey reads only the key of an entry.
type onlyKey struct {
	Key string `json:"key"`
}

func TestMakeReturnsProblemsAfterTwoRepairs(t *testing.T) {
	broken := ticket("add", "box", "add a receipt", "nowhere")
	broken.Goal, broken.Tests = "", nil
	model := fake(t,
		outlineOf([]string{"m1"}, epicOf("box", "m1", "add a receipt")),
		ticketList{[]plan.Ticket{broken}},
		changes{}, changes{}, changes{},
		changes{Tickets: []plan.Ticket{ticket("add", "box", "add a receipt")}}, // must never be asked for
	)
	result := run(t, model, briefOf("add a receipt", "list receipts"), 5)

	want := []plan.Problem{
		{Key: "add", Text: "the ticket has no goal"},
		{Key: "add", Text: `the ticket waits for "nowhere", which is not a ticket of the plan`},
		{Text: `no ticket covers "list receipts" of the scope`},
	}
	if !reflect.DeepEqual(result.Problems, want) {
		t.Errorf("problems %+v, want %+v", result.Problems, want)
	}
	if len(result.Low) != 1 || result.Low[0].Key != "add" || result.Low[0].Score != 65 {
		t.Errorf("low: %+v", result.Low)
	}
	if got := keys(result.Plan.Tickets); !slices.Equal(got, []string{"add"}) {
		t.Errorf("tickets %q", got)
	}
}

func TestMakeSmallIdea(t *testing.T) {
	const item = "count the words of a text"
	model := fake(t,
		// Invented milestones and epics are refused.
		outlineOf([]string{"m1", "m2", "m3"}, epicOf("count", "m1", item), epicOf("teams", "m2")),
		outlineOf([]string{"m1"}, epicOf("count", "m1", item)),
		ticketList{[]plan.Ticket{ticket("paste", "count", item), ticket("file", "count", item, "paste")}},
		changes{},
	)
	result := run(t, model, briefOf(item), 4)
	wantGood(t, result)
	p := result.Plan
	if len(p.Milestones) != 1 || len(p.Epics) != 1 || len(p.Tickets) != 2 {
		t.Errorf("%d milestones, %d epics, %d tickets", len(p.Milestones), len(p.Epics), len(p.Tickets))
	}
	for _, reason := range []string{"2 epics for 1 items", `milestone "m3" has no epic`} {
		if !strings.Contains(model.requests[1].Prompt, reason) {
			t.Errorf("the refusal does not say %q", reason)
		}
	}
	if !strings.Contains(model.requests[0].System, "exactly one milestone and one\nepic") {
		t.Error("the rules do not ask for a small plan")
	}
}

func TestMakeSendsBackLowScores(t *testing.T) {
	const item = "add a receipt"
	low := ticket("add", "box", item)
	low.Acceptance = []string{"It works well", "It is fast"} // plan.Check has nothing against these
	low.Open = []string{"Which currency?"}
	better := ticket("add", "box", item)
	better.Open = low.Open
	model := fake(t,
		outlineOf([]string{"m1"}, epicOf("box", "m1", item)),
		ticketList{[]plan.Ticket{low, ticket("list", "box", item, "add")}},
		changes{},
		changes{Tickets: []plan.Ticket{better}},
	)
	result := run(t, model, briefOf(item), 4)
	wantGood(t, result) // an open question alone does not go back
	if got := result.Plan.Tickets[0]; !reflect.DeepEqual(got, better) {
		t.Errorf("the ticket is %+v", got)
	}

	var sent struct {
		Problems []plan.Problem `json:"problems"`
		Low      []Low          `json:"low"`
	}
	if err := json.Unmarshal([]byte(model.requests[3].Prompt), &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Problems) != 0 || len(sent.Low) != 1 || sent.Low[0].Key != "add" || sent.Low[0].Score != 75 {
		t.Fatalf("sent back: %+v", sent)
	}
	for _, p := range sent.Low[0].Problems {
		if p.Part != "acceptance" {
			t.Errorf("the model is told to repair %q", p.Part)
		}
	}
}

func TestMakeAssumptionsAndOpenPoints(t *testing.T) {
	const item = "add a receipt"
	brief := briefOf(item)
	brief.Assumptions = []string{"Receipts are photos <10 MB"}
	brief.Risks = []string{"Nobody knows yet how long receipts must be kept"}
	first := ticket("add", "box", item)
	first.Build = append(first.Build, "Assumption: "+brief.Assumptions[0])
	first.Open = []string{"How long must receipts be kept?"}
	model := fake(t,
		outlineOf([]string{"m1"}, epicOf("box", "m1", item)),
		ticketList{[]plan.Ticket{first}},
		changes{Tickets: []plan.Ticket{ticket("list", "box", item, "gone")}},
		changes{Tickets: []plan.Ticket{ticket("list", "box", item, "add")}},
	)
	result := run(t, model, brief, 4)
	wantGood(t, result)
	if got := result.Plan.Tickets[0]; !reflect.DeepEqual(got, first) {
		t.Errorf("the ticket is %+v, want %+v", got, first)
	}
	for i, r := range model.requests {
		var data struct {
			Brief session.Brief `json:"brief"`
		}
		if err := json.Unmarshal([]byte(r.Prompt), &data); err != nil {
			t.Fatalf("prompt %d: %v", i, err)
		}
		if !reflect.DeepEqual(data.Brief, brief) {
			t.Errorf("prompt %d has the brief %+v", i, data.Brief)
		}
		for _, text := range []string{brief.Problem, brief.Outcome, item, brief.Assumptions[0], brief.Risks[0]} {
			if strings.Contains(r.System, text) {
				t.Errorf("the rules of question %d hold %q of the brief", i, text)
			}
		}
		for _, rule := range []string{`"Assumption: "`, "becomes a question in `open`"} {
			if !strings.Contains(r.System, rule) {
				t.Errorf("the rules of question %d do not say %s", i, rule)
			}
		}
		if !json.Valid(r.Schema) {
			t.Errorf("the schema of question %d is not JSON", i)
		}
	}
}

func TestMakeErrors(t *testing.T) {
	good := outlineOf([]string{"m1"}, epicOf("box", "m1", "add a receipt"))
	bad := outlineOf(nil)
	for _, tt := range []struct {
		name    string
		scope   []string
		answers []any
		want    string
	}{
		{"no scope", []string{" "}, nil, "the brief has no scope"},
		{"two bad outlines", []string{"add a receipt"}, []any{bad, bad}, "there is no epic"},
		{"model fails", []string{"add a receipt"}, []any{good}, `tickets of the epic "box"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Plan(context.Background(), fake(t, tt.answers...), briefOf(tt.scope...))
			if result != nil || err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, %v; want an error with %q", result, err, tt.want)
			}
		})
	}
}

func TestCheckOutline(t *testing.T) {
	scope := []string{"a", "b"}
	for _, tt := range []struct {
		name string
		in   outline
		want string // empty: accepted
	}{
		{"good", outlineOf([]string{"m1", "m2"}, epicOf("x", "m1"), epicOf("y", "m2")), ""},
		{"bad key", outlineOf([]string{"m1"}, epicOf("X y", "m1")), `epic key "X y"`},
		{"no key", outlineOf([]string{""}, epicOf("x", "")), `milestone key ""`},
		{"key of both kinds", outlineOf([]string{"x"}, epicOf("x", "x")), "used twice"},
		{"unknown milestone", outlineOf([]string{"m1"}, epicOf("x", "m1"), epicOf("y", "m9")), `milestone "m9"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := checkOutline(tt.in, scope)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestApply(t *testing.T) {
	old := []plan.Ticket{ticket("a", "x", "1"), ticket("b", "x", "1"), ticket("b", "y", "1"), ticket("c", "y", "1")}
	for _, tt := range []struct {
		name string
		in   changes
		want []string
	}{
		{"nothing", changes{}, []string{"a", "b", "b", "c"}},
		{"replace keeps the place", changes{Tickets: []plan.Ticket{ticket("a", "y", "1")}}, []string{"a", "b", "b", "c"}},
		{"new keys for a double", changes{
			Tickets: []plan.Ticket{ticket("b1", "x", "1"), ticket("b2", "y", "1")}, Remove: []string{"b"},
		}, []string{"a", "c", "b1", "b2"}},
		{"one for a double", changes{Tickets: []plan.Ticket{ticket("b", "x", "1")}}, []string{"a", "b", "c"}},
		{"unknown key", changes{Remove: []string{"z"}}, []string{"a", "b", "b", "c"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := keys(tt.in.apply(old)); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
