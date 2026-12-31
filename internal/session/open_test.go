package session

import (
	"slices"
	"testing"
)

func TestBriefOpenPoints(t *testing.T) {
	for _, tc := range []struct {
		name  string
		risks []string
		want  []string
	}{
		{"none", nil, []string{}},
		{"only risks", []string{"Nobody reads it", "Advised against: no need"}, []string{}},
		{"mixed, in order", []string{"Open point: Who pays?", "Nobody reads it", "Open point: Who may see it?"}, []string{"Who pays?", "Who may see it?"}},
		{"the mark inside a risk", []string{"There is an Open point: Who pays?"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Brief{Risks: tc.risks}.OpenPoints()
			if got == nil || !slices.Equal(got, tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
