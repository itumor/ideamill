package readiness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

// example is a file in testdata. Its name starts with the expected result.
type example struct {
	Score  int         `json:"score"`
	Keys   []string    `json:"keys"` // the other tickets of the plan
	Ticket plan.Ticket `json:"ticket"`
}

func (e example) all() []plan.Ticket {
	all := []plan.Ticket{e.Ticket}
	for _, key := range e.Keys {
		all = append(all, plan.Ticket{Key: key})
	}
	return all
}

// examples returns the files of testdata by name.
func examples(t *testing.T) map[string]example {
	t.Helper()
	paths, err := filepath.Glob("testdata/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	found := map[string]example{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var e example
		if err := json.Unmarshal(data, &e); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		found[filepath.Base(path)] = e
	}
	return found
}

// goodTicket returns a ticket with 100 points in the plan of goodPlan. Every call returns a new one.
func goodTicket() plan.Ticket {
	return plan.Ticket{
		Key: "t-2", Epic: "e-1", Title: "Log out",
		Goal:       "A person can end the session.",
		Build:      []string{"A button"},
		Acceptance: []string{"The button ends the session.", "The next page asks for the password."},
		Tests:      []string{"A test of the endpoint"},
		NotIn:      []string{"The login"},
		After:      []string{"t-1"},
		Risk:       "low",
		Covers:     []string{"Logout"},
	}
}

func goodPlan() []plan.Ticket {
	return []plan.Ticket{{Key: "t-1"}, {Key: "t-2"}}
}

// items returns n different clear texts.
func items(n int) []string {
	var found []string
	for i := range n {
		found = append(found, fmt.Sprintf("The page shows part %d", i))
	}
	return found
}

// checkSum fails when the lost points do not explain the score.
func checkSum(t *testing.T, got Result) {
	t.Helper()
	lost := 0
	for _, p := range got.Problems {
		if p.Lost <= 0 || p.Part == "" || p.Text == "" {
			t.Errorf("incomplete problem %+v", p)
		}
		lost += p.Lost
	}
	if lost != 100-got.Score {
		t.Errorf("the problems explain %d lost points, the score %d: %+v", lost, 100-got.Score, got.Problems)
	}
}

func TestExamples(t *testing.T) {
	seen := map[string]bool{}
	for name, e := range examples(t) {
		t.Run(name, func(t *testing.T) {
			want, _, _ := strings.Cut(strings.TrimSuffix(name, ".json"), "-")
			seen[want] = true
			got := Check(e.Ticket, e.all())
			if got.Result != want || got.Score != e.Score {
				t.Errorf("got %s with %d points, want %s with %d: %+v", got.Result, got.Score, want, e.Score, got.Problems)
			}
			checkSum(t, got)
		})
	}
	for _, result := range []string{Ready, Review, Refine, Discover, Back} {
		if !seen[result] {
			t.Errorf("no example for %s", result)
		}
	}
}

func TestResultOf(t *testing.T) {
	tests := []struct {
		score int
		want  string
	}{
		{100, Ready}, {95, Ready}, {94, Review}, {85, Review}, {84, Refine}, {70, Refine},
		{69, Discover}, {50, Discover}, {49, Back}, {0, Back},
	}
	for _, tt := range tests {
		if got := resultOf(tt.score, true); got != tt.want {
			t.Errorf("%d points: got %s, want %s", tt.score, got, tt.want)
		}
	}
}

func TestReasons(t *testing.T) {
	if got := Check(goodTicket(), goodPlan()); got.Score != 100 || got.Problems == nil || len(got.Problems) != 0 {
		t.Fatalf("the good ticket: %+v", got)
	}
	type want struct {
		part string
		lost int
		text string // part of the text that says what to write
	}
	tests := []struct {
		name   string
		change func(ticket *plan.Ticket)
		want   []want
	}{
		{"no_goal", func(k *plan.Ticket) { k.Goal = " " }, []want{{"goal", 15, "write what the user can do"}}},
		{"short_goal", func(k *plan.Ticket) { k.Goal = "It works." }, []want{{"goal", 15, "write a sentence"}}},
		{"no_build", func(k *plan.Ticket) { k.Build = []string{" "} }, []want{{"build", 15, "write each thing"}}},
		{"no_acceptance", func(k *plan.Ticket) { k.Acceptance = nil }, []want{{"acceptance", 20, "write at least 2"}}},
		{"one_acceptance", func(k *plan.Ticket) { k.Acceptance = k.Acceptance[:1] }, []want{{"acceptance", 10, "write at least 2"}}},
		{"one_vague_acceptance", func(k *plan.Ticket) { k.Acceptance = []string{"The page is fast."} }, []want{
			{"acceptance", 10, "write a number or an example"},
			{"acceptance", 10, "write at least 2"},
		}},
		{"shares_add_up", func(k *plan.Ticket) {
			k.Acceptance = []string{"The page is fast.", "The page is nice.", "The page is easy."}
		}, []want{{"acceptance", 6, `"fast"`}, {"acceptance", 7, `"nice"`}, {"acceptance", 7, `"easy"`}}},
		{"no_tests", func(k *plan.Ticket) { k.Tests = nil }, []want{{"tests", 10, "write which tests"}}},
		{"no_not_in", func(k *plan.Ticket) { k.NotIn = []string{""} }, []want{{"not_in", 10, "write what does not belong"}}},
		{"no_after", func(k *plan.Ticket) { k.After = nil }, nil},
		{"unknown_after", func(k *plan.Ticket) { k.After = []string{"t-1", "t-8", "t-9"} }, []want{{"after", 10, `"t-8", "t-9"`}}},
		{"empty_after", func(k *plan.Ticket) { k.After = []string{""} }, []want{{"after", 10, "write the key"}}},
		{"no_risk", func(k *plan.Ticket) { k.Risk = "" }, []want{{"risk", 5, "write low, medium or high"}}},
		{"unknown_risk", func(k *plan.Ticket) { k.Risk = "some" }, []want{{"risk", 5, "write low, medium or high"}}},
		{"open", func(k *plan.Ticket) { k.Open = []string{"Who?", "Why?"} }, []want{{"open", 5, `"Who?", "Why?": write the answer`}}},
		{"blank_open", func(k *plan.Ticket) { k.Open = []string{" "} }, nil},
		{"no_covers", func(k *plan.Ticket) { k.Covers = []string{" "} }, []want{{"covers", 10, "write which items"}}},
		{"nothing_at_all", func(k *plan.Ticket) { *k = plan.Ticket{After: []string{"x"}, Open: []string{"What?"}} }, []want{
			{"goal", 15, "write"}, {"build", 15, "write"}, {"acceptance", 20, "write"}, {"tests", 10, "write"},
			{"not_in", 10, "write"}, {"after", 10, "write"}, {"risk", 5, "write"}, {"open", 5, "write"}, {"covers", 10, "write"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ticket := goodTicket()
			tt.change(&ticket)
			got := Check(ticket, goodPlan())
			checkSum(t, got)
			if len(got.Problems) != len(tt.want) {
				t.Fatalf("got %+v, want %+v", got.Problems, tt.want)
			}
			for i, w := range tt.want {
				p := got.Problems[i]
				if p.Part != w.part || p.Lost != w.lost || !strings.Contains(p.Text, w.text) || !strings.Contains(p.Text, "write") {
					t.Errorf("problem %d: got %+v, want %+v", i, p, w)
				}
			}
		})
	}
}

func TestVague(t *testing.T) {
	tests := []struct {
		criterion string
		vague     bool
	}{
		{"The search works well.", true},
		{"The search WORKS  WELL", true},
		{"The page is fast", true},
		{"It reads PNG, JPEG, etc.", true},
		{"Errors are handled properly", true},
		{"The form is user-friendly", true},
		{"It works", true},
		{"...", true},
		{"1. The page is fast", true}, // the number of a list is no number
		{"- [ ] 2) The page is fast", true},
		{`The page is "fast"`, true}, // a vague word is no example
		{"The page works well, for example fast", true},
		{"The page works well, e.g.", true},

		{"The page is fast: it opens in 200ms", false},
		{"The page is fast: it opens in <2 s", false},
		{"The page opens fast, within two seconds", false},
		{"It works well with names such as Zoë", false},
		{"Bad dates are handled properly, e.g. the last of February", false},
		{`Bad dates are handled properly: "tomorrow" gives an error`, false},
		{"Bad dates are handled properly: `tomorrow` gives an error", false},
		{"Exit code 0", false},
		{"The list of breakfasts is empty", false}, // whole words only
		{"A fast-forward keeps the history", false},
		{"The button ends the session", false},
	}
	for _, tt := range tests {
		t.Run(tt.criterion, func(t *testing.T) {
			ticket := goodTicket()
			ticket.Acceptance[0] = tt.criterion
			got := Check(ticket, goodPlan())
			want := 100
			if tt.vague {
				want = 90 // its share is half of 20
			}
			if got.Score != want {
				t.Errorf("got %d points, want %d: %+v", got.Score, want, got.Problems)
			}
			checkSum(t, got)
		})
	}
	for _, term := range vagueTerms {
		if pad(term) != " "+term+" " {
			t.Errorf("the term %q can never be found", term)
		}
	}
}

func TestTooLarge(t *testing.T) {
	tests := []struct {
		name              string
		build, acceptance int
		score             int
		parts             []string // that are too large
	}{
		{"at_the_limits", 7, 10, 100, nil},
		{"build", 8, 10, 85, []string{"build"}},
		{"acceptance", 7, 11, 80, []string{"acceptance"}},
		{"both", 8, 11, 65, []string{"build", "acceptance"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ticket := goodTicket()
			ticket.Build, ticket.Acceptance = items(tt.build), items(tt.acceptance)
			got := Check(ticket, goodPlan())
			var parts []string
			for _, p := range got.Problems {
				if !strings.Contains(p.Text, "too large, split it") {
					t.Errorf("unexpected problem %+v", p)
				}
				parts = append(parts, p.Part)
			}
			if got.Score != tt.score || !slices.Equal(parts, tt.parts) {
				t.Errorf("got %+v, want %d points and %v too large", got, tt.score, tt.parts)
			}
			if (got.Result == Ready) != (tt.parts == nil) {
				t.Errorf("got the result %s", got.Result)
			}
			checkSum(t, got)
		})
	}
}

func TestNeverReady(t *testing.T) {
	open := goodTicket()
	open.Open = []string{"Which colour?"}
	if got := Check(open, goodPlan()); got.Score != 95 || got.Result != Review {
		t.Errorf("open question: got %+v, want review with 95 points", got)
	}
	unknown := goodTicket()
	unknown.After = []string{"t-1", "t-9"}
	if got := Check(unknown, goodPlan()); got.Score != 90 || got.Result != Review {
		t.Errorf("unknown after: got %+v, want review with 90 points", got)
	}
	if got := Check(goodTicket(), nil); got.Result != Review {
		t.Errorf("no other tickets: got %+v, want review", got)
	}
	if got := resultOf(100, false); got != Review {
		t.Errorf("100 points, but not allowed: got %s, want review", got)
	}
}

func TestSameAnswer(t *testing.T) {
	for name, e := range examples(t) {
		before, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		first := Check(e.Ticket, e.all())
		reversed := e.all()
		slices.Reverse(reversed)
		for range 50 {
			if again := Check(e.Ticket, reversed); !reflect.DeepEqual(first, again) {
				t.Fatalf("%s: got %+v, then %+v", name, first, again)
			}
		}
		if after, _ := json.Marshal(e); string(after) != string(before) {
			t.Errorf("%s: the check changed the ticket", name)
		}
	}
}
