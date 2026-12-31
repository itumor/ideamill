package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const plantsSpec = `# plants Specification

## Purpose
Everybody in the team sees which plants there are.

## Requirements
### Requirement: Plant list
The page SHALL list each plant.

#### Scenario: Some plants
- **WHEN** there are 2 plants
- **THEN** the list shows 2 plants

#### Scenario: No plant
- **WHEN** there is no plant
- **THEN** the page says so
`

// specHub is octo/shop with one specification.
type specHub struct{ codeHub }

func (h *specHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const name = "openspec/specs/plants/spec.md"
	switch strings.TrimPrefix(r.URL.Path, "/repos/octo/shop") {
	case "/contents/" + name:
		if r.URL.Query().Get("ref") != shopCommit {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, plantsSpec)
	case "/git/trees/" + shopTree:
		json.NewEncoder(w).Encode(map[string]any{"tree": []map[string]any{
			{"path": "part00.go", "mode": "100644", "type": "blob", "size": 40},
			{"path": name, "mode": "100644", "type": "blob", "size": len(plantsSpec)},
		}})
	default:
		h.codeHub.ServeHTTP(w, r)
	}
}

// From reading the code to the archive, with a fake GitHub and a fake model.
func TestExportUsesSpecificationsOfRepo(t *testing.T) {
	p := goodPlan()
	shows, refuses := p.Tickets[0].Acceptance[0], p.Tickets[0].Acceptance[1]
	of := func(text string) []plan.Criterion {
		return []plan.Criterion{{Ticket: "send", Text: text}, {Ticket: "store", Text: text}}
	}
	wording := map[string]any{"requirements": []plan.Requirement{
		{Name: "Plant list", Kind: "functional", Change: plan.Modified, Spec: "plants", Scenarios: []plan.Scenario{
			{Name: "Some plants", When: []string{"there are 3 plants"}, Then: []string{"the list shows 3 plants"}, Of: of(shows)},
			{Name: "No plant"},
		}},
		{Name: "Long names", Kind: "functional", Text: "The page SHALL refuse long names.", Scenarios: []plan.Scenario{
			{Name: "Too long", When: []string{"a name has 51 letters"}, Then: []string{"it is refused"}, Of: of(refuses)},
		}},
	}}
	s, _, id := withCode(t, naming(t, "part00.go"), proofOfPart00, text(t, wording))
	server := httptest.NewServer(&specHub{})
	t.Cleanup(server.Close)
	s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }

	answer[session.Session](t, collect(s, id, `{}`), http.StatusOK)
	if specs := read(t, s, id).Code["octo/shop"].Specs; len(specs) != 1 || specs[0].Name != "plants" {
		t.Fatalf("stored %+v", specs)
	}
	hash := report(t, s, id).Hash
	written := answer[writtenSpec](t, call(s, "POST", "/api/sessions/"+id+"/spec", fmt.Sprintf(`{"plan_sha256": %q}`, hash)), http.StatusOK)
	if written.Failed != "" || len(written.Problems) != 0 {
		t.Fatalf("failed %q, problems %v", written.Failed, written.Problems)
	}

	folder := "openspec/changes/ideamill-" + id + "/"
	texts := unpacked(t, download(s, id))
	spec := texts[folder+"specs/plants/spec.md"]
	for _, part := range []string{"## MODIFIED Requirements", "The page SHALL list each plant.", "the list shows 3 plants", "#### Scenario: No plant", "the page says so"} {
		if !strings.Contains(spec, part) {
			t.Errorf("%q is not in\n%s", part, spec)
		}
	}
	if strings.Contains(spec, "## Purpose") || strings.Contains(spec, "## ADDED") {
		t.Errorf("the capability is made a second time:\n%s", spec)
	}
	if other := texts[folder+"specs/remind/spec.md"]; !strings.Contains(other, "## Purpose") || !strings.Contains(other, "## ADDED Requirements") {
		t.Errorf("the new capability is\n%s", other)
	}
	if proposal := texts[folder+"proposal.md"]; !strings.Contains(proposal, "### Modified Capabilities\n\n- `plants`: ") {
		t.Errorf("proposal.md is\n%s", proposal)
	}

	// The repo lost the requirement meanwhile.
	change(t, s, id, func(v *session.Session) {
		code := v.Code["octo/shop"]
		code.Specs[0].Requirements = []session.ExistingRequirement{}
		v.Code["octo/shop"] = code
	})
	wantSentence(t, download(s, id), `Plant list`)
}

// The code was read, but one specification had no room: the export must not make its capability a second time.
func TestExportRefusesUnreadSpecification(t *testing.T) {
	s, _, id := withCode(t, naming(t, "part00.go"), proofOfPart00)
	change(t, s, id, func(v *session.Session) {
		v.Code["octo/shop"] = session.Code{Commit: shopCommit, Files: []session.CodeFile{}, LeftOut: []session.CodeFile{}, Evidence: []session.Evidence{},
			Specs: []session.Capability{{Name: v.Plan.Epics[0].Key, Unread: "At most 12 specifications are read.", Requirements: []session.ExistingRequirement{}}}}
		v.Specs[planHash(v)] = plan.Complete(*v.Plan, plan.Spec{})
	})
	wantSentence(t, download(s, id), "At most 12 specifications are read")
}
