package session

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestMissingProposalNamesSuccess(t *testing.T) {
	x := Session{Proposal: map[string][]ProposalEntry{
		PartNeeds:        {{Text: "The team needs a reminder"}},
		PartDepends:      {{Text: "The chat"}},
		PartImpact:       {{Text: "The paper list goes away"}},
		PartAlternatives: {{Text: "A calendar", WhyNot: "Nobody reads it"}},
	}}
	if got := x.MissingProposal(); !slices.Equal(got, []string{PartSuccess}) {
		t.Errorf("without success: %q", got)
	}
	x.Proposal[PartSuccess] = []ProposalEntry{{Text: " \n"}}
	if got := x.MissingProposal(); !slices.Equal(got, []string{PartSuccess}) {
		t.Errorf("with a blank entry: %q", got)
	}
	x.Proposal[PartSuccess] = []ProposalEntry{{Text: "No plant dies in a month"}}
	if got := x.MissingProposal(); len(got) != 0 {
		t.Errorf("with all parts: %q", got)
	}
	if got := new(Session).MissingProposal(); !slices.Equal(got, ProposalParts()) {
		t.Errorf("an empty session: %q", got)
	}
}

func TestMissingProposalAcceptsNone(t *testing.T) {
	x := Session{Proposal: map[string][]ProposalEntry{PartAlternatives: {{Text: NoneText}}}}
	if got := x.MissingProposal(); slices.Contains(got, PartAlternatives) {
		t.Errorf("missing: %q", got)
	}
	for text, want := range map[string]bool{NoneText: true, " there is  None. ": true, "": false, "There is none better": false} {
		if IsNone(text) != want {
			t.Errorf("IsNone(%q) is not %t", text, want)
		}
	}
}

func TestProposalIsNeverNil(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	if made.Proposal == nil {
		t.Error("nil after create")
	}

	// A file of an older version has no such field.
	file, err := os.ReadFile(s.path(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["proposal"]; !ok {
		t.Error("a new file has no proposal")
	}
	delete(fields, "proposal")
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(made.ID), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(made.ID); err != nil || got.Proposal == nil {
		t.Errorf("an older file: nil or %v", err)
	}
	got, err := s.Update(made.ID, func(x *Session) error { x.Proposal = nil; return nil })
	if err != nil || got.Proposal == nil {
		t.Errorf("after a write: nil or %v", err)
	}

	want := ProposalEntry{Text: "A <b>calendar</b>", WhyNot: "Nobody reads it"}
	if _, err := s.Update(made.ID, func(x *Session) error {
		x.Proposal[PartAlternatives] = []ProposalEntry{want}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !slices.Equal(got.Proposal[PartAlternatives], []ProposalEntry{want}) {
		t.Errorf("after opening again: %+v, %v", got, err)
	}
}
