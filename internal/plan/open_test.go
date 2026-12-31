package plan

import (
	"strings"
	"testing"
)

func TestCheckOpenPoints(t *testing.T) {
	const point = "Who pays for the server?"
	for _, tc := range []struct {
		name   string
		points []string
		open   []string // of the ticket t-2
		want   int
	}{
		{"no open point", nil, nil, 0},
		{"in a ticket", []string{point}, []string{"Which colour?", point}, 0},
		{"in no ticket", []string{point}, nil, 1},
		{"in other words", []string{point}, []string{"Who pays?"}, 1},
		{"one of two", []string{point, "Who may see it?"}, []string{point}, 1},
		{"listed twice", []string{point, point}, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, in := validPlan(), validInput()
			p.Tickets[1].Open, in.OpenPoints = tc.open, tc.points
			got := Check(p, in)
			if len(got) != tc.want {
				t.Fatalf("got %+v, want %d problems", got, tc.want)
			}
			for _, problem := range got {
				if problem.Key != "" || !strings.Contains(problem.Text, "open point") {
					t.Errorf("got %+v", problem)
				}
			}
		})
	}
}
