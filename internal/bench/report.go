package bench

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// Report is the result of one run. Two runs with recorded answers differ only in Measures.Millis.
type Report struct {
	LLM   string   `json:"llm"`   // as in --llm
	Model string   `json:"model"` // as in --model; empty for the default and for fake
	Cases []Result `json:"cases"`
}

// Result is what was measured for one case.
type Result struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Error    string   `json:"error"` // why the case did not come to its end; then no measure is known
	Measures Measures `json:"measures"`

	Missing       [][]string `json:"missing"`        // groups of expect that no requirement has
	Forbidden     [][]string `json:"forbidden"`      // groups of forbid that a requirement has
	NotAsked      [][]string `json:"not_asked"`      // groups of must_ask that no question has
	OpenSpecError string     `json:"openspec_error"` // why there are no valid OpenSpec files
}

// Measures are the numbers of one case. nil means unknown, which is not 0.
type Measures struct {
	CriteriaKept *Share `json:"criteria_kept"`            // criteria of the plan that a requirement in the OpenSpec files has
	WithTicket   *Share `json:"requirements_with_ticket"` // requirements that name a ticket of the plan
	WithTest     *Share `json:"requirements_with_test"`   // requirements that say how they are tested
	Expected     *Share `json:"expected_found"`
	Forbidden    *Share `json:"forbidden_found"`
	Asked        *Share `json:"questions_asked"`
	OpenSpec     *bool  `json:"openspec_valid"`
	ModelCalls   *int   `json:"model_calls"`
	Millis       *int64 `json:"milliseconds"`
}

// Share is a part of a whole.
type Share struct {
	Count int `json:"count"`
	Of    int `json:"of"` // always more than 0
}

func newResult(c Case) Result {
	return Result{Name: c.Name, Kind: c.Kind, Missing: [][]string{}, Forbidden: [][]string{}, NotAsked: [][]string{}}
}

// value is a measure in the form that the table and the comparison need.
type value struct {
	name    string // as in the JSON
	short   string // for the table
	text    string
	known   bool
	num, of int64
	better  int64 // 1 if more is better, -1 if less is better, 0 if neither counts
}

// values returns all measures, always in the same order.
func (m Measures) values() []value {
	ofShare := func(name, short string, better int64, s *Share) value {
		if s == nil {
			return value{name: name, short: short, better: better, text: "unknown"}
		}
		return value{name, short, fmt.Sprintf("%d of %d", s.Count, s.Of), true, int64(s.Count), int64(s.Of), better}
	}
	openSpec := value{name: "openspec_valid", short: "openspec", better: 1, text: "unknown"}
	if m.OpenSpec != nil {
		openSpec.known, openSpec.of, openSpec.text = true, 1, "no"
		if *m.OpenSpec {
			openSpec.num, openSpec.text = 1, "yes"
		}
	}
	calls := value{name: "model_calls", short: "calls", better: -1, text: "unknown"}
	if m.ModelCalls != nil {
		calls.known, calls.num, calls.of, calls.text = true, int64(*m.ModelCalls), 1, fmt.Sprint(*m.ModelCalls)
	}
	millis := value{name: "milliseconds", short: "ms", text: "unknown"}
	if m.Millis != nil {
		millis.known, millis.num, millis.of, millis.text = true, *m.Millis, 1, fmt.Sprint(*m.Millis)
	}
	return []value{
		ofShare("criteria_kept", "kept", 1, m.CriteriaKept),
		ofShare("requirements_with_ticket", "ticket", 1, m.WithTicket),
		ofShare("requirements_with_test", "test", 1, m.WithTest),
		ofShare("expected_found", "expected", 1, m.Expected),
		ofShare("forbidden_found", "forbidden", -1, m.Forbidden),
		ofShare("questions_asked", "asked", 1, m.Asked),
		openSpec, calls, millis,
	}
}

// Failed returns the names of the cases that did not come to their end.
func (r Report) Failed() []string {
	var names []string
	for _, c := range r.Cases {
		if c.Error != "" {
			names = append(names, c.Name)
		}
	}
	return names
}

// Print writes a table with a line for each case, and below it what is wrong in words.
func (r Report) Print(w io.Writer) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	head := []string{"case"}
	for _, v := range (Measures{}).values() {
		head = append(head, v.short)
	}
	fmt.Fprintln(table, strings.Join(head, "\t"))
	for _, c := range r.Cases {
		row := []string{c.Name}
		for _, v := range c.Measures.values() {
			if !v.known {
				v.text = "-"
			}
			row = append(row, v.text)
		}
		fmt.Fprintln(table, strings.Join(row, "\t"))
	}
	if err := table.Flush(); err != nil {
		return fmt.Errorf("print the report: %w", err)
	}

	var notes strings.Builder
	for _, c := range r.Cases {
		for _, one := range []struct {
			what   string
			groups [][]string
		}{
			{"no requirement has", c.Missing},
			{"a requirement has the forbidden", c.Forbidden},
			{"no question has", c.NotAsked},
		} {
			for _, group := range one.groups {
				fmt.Fprintf(&notes, "%s: %s %q\n", c.Name, one.what, group)
			}
		}
		// Both can have words of a model, so %q keeps them from steering the terminal.
		if c.OpenSpecError != "" {
			fmt.Fprintf(&notes, "%s: no valid OpenSpec files: %q\n", c.Name, c.OpenSpecError)
		}
		if c.Error != "" {
			fmt.Fprintf(&notes, "%s: the case failed: %q\n", c.Name, c.Error)
		}
	}
	if _, err := io.WriteString(w, notes.String()); err != nil {
		return fmt.Errorf("print the report: %w", err)
	}
	return nil
}

// ParseReport reads a report. It refuses other JSON, because two files without a case would look equal.
func ParseReport(data []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(data, &r); err != nil {
		return Report{}, fmt.Errorf("read the report: %w", err)
	}
	if len(r.Cases) == 0 {
		return Report{}, errors.New("read the report: it has no cases")
	}
	seen := map[string]bool{}
	for _, c := range r.Cases {
		if !caseName.MatchString(c.Name) || seen[c.Name] {
			return Report{}, fmt.Errorf("read the report: the name %q of a case is wrong or there twice", c.Name)
		}
		seen[c.Name] = true
		for _, v := range c.Measures.values() {
			if v.known && (v.of <= 0 || v.num < 0) {
				return Report{}, fmt.Errorf("read the report: %s of the case %s cannot be %q", v.name, c.Name, v.text)
			}
		}
	}
	return r, nil
}

// Compare writes a line for each measure that changed and reports whether one got worse. Shares are compared as parts
// of their whole, because a model does not write the same number of criteria each time. A measure or a case that was
// known and is missing in the newer report counts as worse, or a loss could hide there. Time never does.
func Compare(w io.Writer, older, newer Report) (worse bool, err error) {
	var out strings.Builder
	if older.LLM != newer.LLM || older.Model != newer.Model {
		fmt.Fprintf(&out, "The reports are of different models: %q %q and %q %q.\n", older.LLM, older.Model, newer.LLM, newer.Model)
	}
	after := map[string]Result{}
	for _, c := range newer.Cases {
		after[c.Name] = c
	}
	before := map[string]bool{}
	for _, c := range older.Cases {
		before[c.Name] = true
		now, ok := after[c.Name]
		if !ok {
			worse = true
			fmt.Fprintf(&out, "%s: missing in the newer report (worse)\n", c.Name)
			continue
		}
		newValues := now.Measures.values()
		for i, a := range c.Measures.values() {
			b := newValues[i]
			if a.text == b.text {
				continue
			}
			note := ""
			switch change := b.better * (b.num*a.of - a.num*b.of); {
			case a.better == 0 || !a.known:
			case !b.known || change < 0:
				note = " (worse)"
				worse = true
			case change > 0:
				note = " (better)"
			}
			fmt.Fprintf(&out, "%s: %s %s -> %s%s\n", c.Name, a.name, a.text, b.text, note)
		}
	}
	for _, c := range newer.Cases {
		if !before[c.Name] {
			fmt.Fprintf(&out, "%s: only in the newer report\n", c.Name)
		}
	}
	if out.Len() == 0 {
		out.WriteString("No measure changed.\n")
	}
	if _, err := io.WriteString(w, out.String()); err != nil {
		return worse, fmt.Errorf("print the comparison: %w", err)
	}
	return worse, nil
}
