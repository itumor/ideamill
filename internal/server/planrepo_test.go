package server

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestServerPlanGetsRepo(t *testing.T) {
	s := fakeServer(t, append(planAnswers(t), changesAnswer(t))...)
	model := &listener{Provider: s.provider}
	s.provider = model
	id := scoped(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Repo = "octo/shop"
		v.Repos[v.Repo] = session.RepoContent{
			Files: []session.RepoFile{{Path: "AGENTS.md", Text: "No dependencies."}},
			Names: []string{"AGENTS.md", "go.mod"},
			Facts: []session.Fact{{What: "It has no database", File: "AGENTS.md"}},
		}
	})
	answer[session.Session](t, makeIt(s, id), http.StatusOK)
	answer[proposal](t, instruct(s, id, "make it better"), http.StatusOK)
	if len(model.requests) != 4 {
		t.Fatalf("%d requests, want 4", len(model.requests))
	}
	for i, r := range model.requests {
		var data struct {
			Repo struct {
				Name  string                `json:"name"`
				Facts []session.Fact        `json:"facts"`
				Rules struct{ Text string } `json:"rules"`
				Names []string              `json:"names"`
			} `json:"repo"`
		}
		if err := json.Unmarshal([]byte(r.Prompt), &data); err != nil {
			t.Fatal(err)
		}
		got := data.Repo
		if got.Name != "octo/shop" || len(got.Facts) != 1 || got.Rules.Text != "No dependencies." || len(got.Names) != 2 {
			t.Errorf("request %d has the repo %+v", i, got)
		}
	}
}

func TestServerStoresQuotes(t *testing.T) {
	s := fakeServer(t, append([]string{askRound, readyRound}, planAnswers(t)...)...)
	model := &listener{Provider: s.provider}
	s.provider = model
	made := create(t, s, `{"title": "Plants"}`)
	if made.Quotes == nil {
		t.Error("a new session has no map of quotes")
	}
	answer[session.Session](t, say(s, made.ID, "Something with reminders"), http.StatusOK)
	answer[session.Session](t, say(s, made.ID, "Only for your own team."), http.StatusOK)
	want := map[string]session.Quote{"Only for the own team": {Said: "Only for your own team."}}
	if got := read(t, s, made.ID).Quotes; !reflect.DeepEqual(got, want) {
		t.Errorf("quotes %+v, want %+v", got, want)
	}

	answer[session.Session](t, makeIt(s, made.ID), http.StatusOK)
	for i, r := range model.requests[2:] {
		if !strings.Contains(r.Prompt, `"said": "Only for your own team."`) {
			t.Errorf("request %d for the plan lacks the words of the person", i)
		}
	}
}

func TestServerPlanOfOlderSession(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := scoped(t, s)
	change(t, s, id, func(v *session.Session) { v.Quotes, v.Repos = nil, nil })
	got := answer[session.Session](t, makeIt(s, id), http.StatusOK)
	if got.Plan == nil || !reflect.DeepEqual(got.Plan.Tickets, goodPlan().Tickets) || got.Quotes == nil {
		t.Errorf("got %+v", got)
	}
}

// TestReopenKeepsQuotes does for Session.Quotes what TestReopenKeepsEveryField of the package session does for the
// other fields. That test also passes with an empty map of quotes, so said and who are checked here.
func TestReopenKeepsQuotes(t *testing.T) {
	data := t.TempDir()
	store, err := session.NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	made, err := store.Create("Plants", "guided", "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]session.Quote{
		"Only photos": {Said: "We <only> take \"photos\" ä", Who: "Anna"},
		"No export":   {Said: "no export"},
	}
	if _, err := store.Update(made.ID, func(v *session.Session) error {
		v.Quotes = want
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	reopened, err := session.NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Quotes, want) {
		t.Errorf("quotes %+v, want %+v", got.Quotes, want)
	}
}
