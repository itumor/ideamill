package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestSpecDownloadHasProposal(t *testing.T) {
	s := sessionServer(t)
	id, _ := specified(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Proposal = map[string][]session.ProposalEntry{
			session.PartNeeds:        {{Text: "The team needs a reminder"}},
			session.PartSuccess:      {{Text: "No plant dies in a month"}},
			session.PartDepends:      {{Text: "The chat of the team"}},
			session.PartImpact:       {{Text: "The paper list goes away"}},
			session.PartAlternatives: {{Text: "A calendar", WhyNot: "Nobody opens it"}},
		}
	})
	texts := unpacked(t, download(s, id))
	wantSpecFiles(t, id, goodPlan(), texts)
	folder := "openspec/changes/ideamill-" + id + "/"
	for name, parts := range map[string][]string{
		"proposal.md": {"The team needs a reminder", "No plant dies in a month", "The chat of the team", "The paper list goes away"},
		"design.md":   {"A calendar", "Nobody opens it"},
	} {
		for _, part := range parts {
			if !strings.Contains(texts[folder+name], part) {
				t.Errorf("%s does not have %q:\n%s", name, part, texts[folder+name])
			}
		}
	}
}

func TestOldSessionExportsAsBefore(t *testing.T) {
	s := sessionServer(t)
	id, _ := specified(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Brief.Assumptions, v.Brief.Risks = []string{"The team has a chat"}, []string{"Nobody reads it"}
	})

	// A file of an older version has no such field.
	path := filepath.Join(s.cfg.Data, "sessions", id+".json")
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "proposal")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}

	v := read(t, s, id)
	if v.Proposal == nil {
		t.Error("the opened session has no proposal")
	}
	texts := unpacked(t, download(s, id))
	want, err := openspec.SpecFiles(id, v.Brief, *v.Plan, plan.Complete(*v.Plan, v.Specs[planHash(&v)]), v.Statements)
	if err != nil {
		t.Fatal(err)
	}
	if len(texts) != len(want) {
		t.Errorf("%d files, want %d", len(texts), len(want))
	}
	for _, f := range want {
		if texts[f.Name] != f.Text {
			t.Errorf("%s is\n%s\nwant\n%s", f.Name, texts[f.Name], f.Text)
		}
	}
	for name, text := range texts {
		for _, part := range []string{"Needs:", "Success criteria:", "Dependency: ", "Rejected alternatives:"} {
			if strings.Contains(text, part) {
				t.Errorf("%s has %q:\n%s", name, part, text)
			}
		}
		if strings.HasSuffix(name, "/proposal.md") && strings.Contains(text, "The team has a chat") {
			t.Errorf("proposal.md has the assumptions:\n%s", text)
		}
	}
}

func TestMessageStoresProposal(t *testing.T) {
	var round map[string]any
	if err := json.Unmarshal([]byte(askRound), &round); err != nil {
		t.Fatal(err)
	}
	round["proposal"] = map[string]any{"alternatives": []map[string]string{{"text": session.NoneText, "said": "nothing else"}}}
	s := fakeServer(t, text(t, round))
	id := create(t, s, `{"title": "Plants"}`).ID
	answer[session.Session](t, say(s, id, "Reminders, and nothing else came to our mind"), http.StatusOK)
	if got := read(t, s, id).Proposal["alternatives"]; len(got) != 1 || got[0].Text != session.NoneText {
		t.Errorf("stored %+v", got)
	}
}
