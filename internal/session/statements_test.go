package session

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func fullBrief() Brief {
	return Brief{
		Problem: "problem", Users: "users", Outcome: "outcome",
		InScope: []string{"in"}, OutOfScope: []string{"out"}, Constraints: []string{"constraint"},
		Decisions:   []Decision{{What: "what", Why: "why"}},
		Assumptions: []string{"assumption"}, Risks: []string{"risk"},
		Terms: []Term{{Name: "name", Meaning: "meaning"}},
	}
}

// fullStatements is what fullBrief gets from message.
func fullStatements(message int) map[string]Statement {
	return map[string]Statement{
		"S1":  {ID: "S1", Kind: KindProblem, Text: "problem", Message: message},
		"S2":  {ID: "S2", Kind: KindUsers, Text: "users", Message: message},
		"S3":  {ID: "S3", Kind: KindOutcome, Text: "outcome", Message: message, Confirmed: true},
		"S4":  {ID: "S4", Kind: KindInScope, Text: "in", Message: message, Confirmed: true},
		"S5":  {ID: "S5", Kind: KindOutOfScope, Text: "out", Message: message, Confirmed: true},
		"S6":  {ID: "S6", Kind: KindConstraint, Text: "constraint", Message: message, Confirmed: true},
		"S7":  {ID: "S7", Kind: KindDecision, Text: "what", Message: message, Confirmed: true},
		"S8":  {ID: "S8", Kind: KindAssumption, Text: "assumption", Message: message},
		"S9":  {ID: "S9", Kind: KindRisk, Text: "risk", Message: message},
		"S10": {ID: "S10", Kind: KindTerm, Text: "name: meaning", Message: message},
	}
}

func TestNumberIsNeverUsedAgain(t *testing.T) {
	s := open(t, t.TempDir())
	id := create(t, s, "Ideas").ID
	set := func(risks ...string) map[string]Statement {
		t.Helper()
		got, err := s.Update(id, func(x *Session) error {
			x.Brief = fullBrief()
			x.Brief.Terms = nil
			x.Brief.Risks = append(x.Brief.Risks, risks...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got.Statements
	}
	set("first")
	if got := set()["S10"]; got.Text != "first" || !got.Gone {
		t.Fatalf("the newest one is not gone: %+v", got)
	}
	var newest string
	for id, st := range set("second") {
		if st.Text == "first" && !st.Gone {
			t.Errorf("%s is not gone: %+v", id, st)
		}
		if st.Text == "second" {
			newest = id
		}
	}
	if newest != "S11" {
		t.Errorf("the new statement has the number %q, want S11", newest)
	}

	set()
	got := set("first") // the same text again is a new statement
	if st := got["S12"]; st.Text != "first" || st.Gone || len(got) != 12 {
		t.Errorf("got %+v", got)
	}
}

func TestNumberStatements(t *testing.T) {
	const message = 4
	for _, tc := range []struct {
		name     string
		change   func(*Brief)
		replaced []Replacement
		want     func(map[string]Statement)
	}{
		{"nothing", func(*Brief) {}, nil, func(map[string]Statement) {}},
		{"only spaces", func(b *Brief) { b.Problem = " problem\n" }, nil, func(m map[string]Statement) {
			m["S1"] = Statement{ID: "S1", Kind: KindProblem, Text: " problem\n"}
		}},
		{"reworded", func(b *Brief) { b.Decisions[0].What = "new" }, []Replacement{{Old: "what", New: "new", Quote: "q"}}, func(m map[string]Statement) {
			m["S7"] = Statement{ID: "S7", Kind: KindDecision, Text: "new", Confirmed: true}
		}},
		{"changed without replaced", func(b *Brief) { b.Problem = "new" }, nil, func(m map[string]Statement) {
			m["S1"] = Statement{ID: "S1", Kind: KindProblem, Text: "problem", Gone: true}
			m["S11"] = Statement{ID: "S11", Kind: KindProblem, Text: "new", Message: message}
		}},
		{"moved to another kind", func(b *Brief) { b.InScope, b.OutOfScope = nil, []string{"out", "in"} }, []Replacement{{Old: "in", New: "in", Quote: "q"}}, func(m map[string]Statement) {
			m["S4"] = Statement{ID: "S4", Kind: KindInScope, Text: "in", Confirmed: true, Gone: true}
			m["S11"] = Statement{ID: "S11", Kind: KindOutOfScope, Text: "in", Message: message, Confirmed: true}
		}},
		{"replaced by one that stays", func(b *Brief) { b.InScope = []string{"new"} }, []Replacement{{Old: "out", New: "new"}, {Old: "in", New: "new"}}, func(m map[string]Statement) {
			m["S4"] = Statement{ID: "S4", Kind: KindInScope, Text: "new", Confirmed: true}
		}},
		{"equal ones and blank ones", func(b *Brief) { b.Risks = []string{"risk", " ", "risk"} }, nil, func(map[string]Statement) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := &Session{Brief: fullBrief()}
			sess.NumberStatements(0, nil)
			tc.change(&sess.Brief)
			sess.NumberStatements(message, tc.replaced)
			want := fullStatements(0)
			tc.want(want)
			if !reflect.DeepEqual(sess.Statements, want) {
				t.Errorf("got  %+v\nwant %+v", sess.Statements, want)
			}
		})
	}
}

// oldFile takes the statements out of the file of a session.
func oldFile(t *testing.T, s *Store, id string) {
	t.Helper()
	file, err := os.ReadFile(s.path(id))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["statements"]; !ok {
		t.Fatal("the file has no statements to take out")
	}
	delete(fields, "statements")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(id), file, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOldFileGetsStatements(t *testing.T) {
	s := open(t, t.TempDir())
	id := create(t, s, "old").ID
	if _, err := s.Update(id, func(x *Session) error { x.Brief = fullBrief(); return nil }); err != nil {
		t.Fatal(err)
	}
	oldFile(t, s, id)

	want := fullStatements(NoMessage)
	got, err := s.Get(id)
	if err != nil || !reflect.DeepEqual(got.Statements, want) {
		t.Errorf("get: %+v, %v\nwant %+v", got, err, want)
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Statements, want) {
		t.Errorf("list: %+v, %v", list, err)
	}
	// The first change is compared with the brief as it was in the file.
	got, err = s.Update(id, func(x *Session) error { x.Brief.InScope = nil; return nil })
	if err != nil || !got.Statements["S4"].Gone || len(got.Statements) != len(want) {
		t.Errorf("update: %+v, %v", got, err)
	}
}

func TestReopenKeepsStatements(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	id := create(t, s, "Ideas").ID
	full := Statement{ID: "S7", Kind: KindDecision, Text: "taken back", Message: 2, Confirmed: true, Gone: true}
	requireFilled(t, "Statement", reflect.ValueOf(full))
	want, err := s.Update(id, func(x *Session) error {
		x.Statements[full.ID] = full
		x.Brief.InScope = []string{"in"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want.Statements["S7"] != full || want.Statements["S8"].Text != "in" {
		t.Errorf("written: %+v", want.Statements)
	}
	got, err := open(t, data).Get(id)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
	if file, err := os.ReadFile(s.path(id)); err != nil || !strings.Contains(string(file), `"statements"`) {
		t.Errorf("file %s, %v", file, err)
	}
}
