package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

func TestImprovedSpecNotesTakenOut(t *testing.T) {
	var carried []plan.Criterion
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		spec := getSpec(t, s, id).Spec
		first, second := spec.Requirements[0], spec.Requirements[1]
		for i, one := range second.Scenarios {
			carried = append(carried, one.Of...)
			first.Scenarios[i].Of = append(slices.Clone(first.Scenarios[i].Of), one.Of...)
		}
		improvement := text(t, map[string]any{
			"requirements": []plan.Requirement{first}, "take_out": []map[string]string{{"id": second.ID, "stays": first.ID}},
		})
		return []string{flaws(t, 4), improvement, flaws(t, 1)}
	})
	s.cfg.SpecRounds = "1"
	if got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK); !got.Changed {
		t.Fatalf("answer %+v", got)
	}
	if ids := requirementIDs(getSpec(t, s, id).Spec); !slices.Equal(ids, []string{"R1"}) {
		t.Errorf("the specification has %v", ids)
	}
	noted, ok := read(t, s, id).TakenOut["R2"]
	if !ok || !strings.Contains(noted.Reason, "R1") || len(carried) == 0 || !slices.Equal(noted.Criteria, carried) {
		t.Errorf("the session notes %+v, want R1 as the reason and %v", noted, carried)
	}
}
