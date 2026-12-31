package quality

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
)

// maxPoints is what all categories have together.
const maxPoints = 100

//go:embed rubric.json
var embedded []byte

// Rubric says how many points each category has and what a finding costs.
type Rubric struct {
	Threshold  int                  `json:"threshold"`  // a good specification has at least this score
	Points     map[string]int       `json:"points"`     // category -> its points, together 100; one that is missing has none
	Deductions map[string]Deduction `json:"deductions"` // severity -> what one finding costs
}

// Deduction is a number of points, or All.
type Deduction int

// All stands for all points of the category. In the file it is "all".
const All Deduction = -1

// UnmarshalJSON reads a number that is not negative, or "all".
func (d *Deduction) UnmarshalJSON(data []byte) error {
	if string(data) == `"all"` {
		*d = All
		return nil
	}
	var n *int
	if err := json.Unmarshal(data, &n); err != nil || n == nil {
		return fmt.Errorf(`a deduction is a whole number or "all", not %s`, data)
	}
	if *n < 0 {
		return fmt.Errorf("a deduction is negative: %d", *n)
	}
	*d = Deduction(*n)
	return nil
}

// Load reads the rubric in the file path, or the embedded one for an empty path, and refuses one that cannot be used.
func Load(path string) (Rubric, error) {
	data := embedded
	if path != "" {
		var err error
		if data, err = os.ReadFile(path); err != nil {
			return Rubric{}, fmt.Errorf("read the rubric: %w", err)
		}
	}
	rubric, err := parse(data)
	if err != nil {
		return Rubric{}, fmt.Errorf("check the rubric: %w", err)
	}
	return rubric, nil
}

func parse(data []byte) (Rubric, error) {
	var file struct {
		Rubric
		Threshold *int `json:"threshold"` // hides the one of Rubric, to tell a missing one from 0
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return Rubric{}, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Rubric{}, errors.New("there is something behind the end of the JSON object")
	}
	r := file.Rubric
	if file.Threshold == nil {
		return Rubric{}, errors.New("the threshold is missing")
	}
	r.Threshold = *file.Threshold
	if r.Threshold < 0 || r.Threshold > maxPoints {
		return Rubric{}, fmt.Errorf("the threshold is %d, it must be from 0 to %d", r.Threshold, maxPoints)
	}

	sum := 0
	for _, name := range slices.Sorted(maps.Keys(r.Points)) {
		n := r.Points[name]
		switch {
		case !slices.Contains(Categories(), name):
			return Rubric{}, fmt.Errorf("the category %q does not exist, use %q", name, Categories())
		case n < 0:
			return Rubric{}, fmt.Errorf("the points of the category %q are negative: %d", name, n)
		case n > maxPoints: // also keeps the sum from overflowing
			return Rubric{}, fmt.Errorf("the category %q has %d points, more than %d", name, n, maxPoints)
		}
		sum += n
	}
	if sum != maxPoints {
		return Rubric{}, fmt.Errorf("the points of the categories add up to %d, not to %d", sum, maxPoints)
	}
	if r.Points[Repository] == maxPoints {
		return Rubric{}, fmt.Errorf("only the category %q has points, so an idea without a repo cannot get a score", Repository)
	}

	for _, name := range slices.Sorted(maps.Keys(r.Deductions)) {
		if !slices.Contains(severities, name) {
			return Rubric{}, fmt.Errorf("the severity %q does not exist, use %q", name, severities)
		}
	}
	for _, name := range severities {
		if _, ok := r.Deductions[name]; !ok {
			return Rubric{}, fmt.Errorf("the deduction for %q is missing", name)
		}
	}
	return r, nil
}

// shares returns the points of each category. Without a repo that category has none, and the others get whole points
// that add up to 100 again: what rounding down leaves over goes to those that lost most by it, the first ones first.
func (r Rubric) shares(withRepo bool) map[string]int {
	shares := map[string]int{}
	total := 0
	for _, name := range Categories() {
		if name != Repository || withRepo {
			shares[name] = r.Points[name]
			total += r.Points[name]
		}
	}
	if total == 0 || total == maxPoints {
		return shares
	}
	names := []string{}
	left := maxPoints
	rest := map[string]int{}
	for _, name := range Categories() {
		if n := shares[name]; n > 0 {
			shares[name], rest[name] = n*maxPoints/total, n*maxPoints%total
			left -= shares[name]
			names = append(names, name)
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return rest[b] - rest[a] })
	for _, name := range names[:left] {
		shares[name]++
	}
	return shares
}
