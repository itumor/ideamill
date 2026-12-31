package plan

import (
	"encoding/json"
	"testing"
)

func TestJSONNames(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"plan", Plan{}, `{"summary":"","milestones":null,"epics":null,"tickets":null}`},
		{"milestone", Milestone{}, `{"key":"","title":"","goal":""}`},
		{"epic", Epic{}, `{"key":"","title":"","goal":"","milestone":""}`},
		{"ticket", Ticket{}, `{"key":"","epic":"","title":"","goal":"","build":null,"acceptance":null,` +
			`"tests":null,"not_in":null,"after":null,"risk":"","open":null,"covers":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
