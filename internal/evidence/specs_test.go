package evidence

import (
	"context"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// withSpecs is a shelf whose repo has specifications.
type withSpecs struct {
	shelf
	specs  []session.RepoFile
	unread []session.CodeFile
}

func (l *withSpecs) ReadCode(ctx context.Context, repo string, paths []string, private bool) (github.CodeRead, error) {
	read, err := l.shelf.ReadCode(ctx, repo, paths, private)
	read.Specs, read.UnreadSpecs = l.specs, l.unread
	return read, err
}

func TestCollectKeepsSpecifications(t *testing.T) {
	const text = "## Purpose\nCare.\n\n## Requirements\n### Requirement: Dry plants\nThe app SHALL report them.\n"
	for name, answers := range map[string][]string{
		"with code":    {nameShop, nothing},
		"without code": {`{"files": []}`},
	} {
		reader := &withSpecs{specs: []session.RepoFile{{Path: "openspec/specs/care/spec.md", Text: text}}}
		model := &script{answers: answers}
		got, err := Collect(t.Context(), model, reader, planned(), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Specs) != 1 || got.Specs[0].Name != "care" || len(got.Specs[0].Requirements) != 1 || got.Specs[0].Requirements[0].Name != "Dry plants" {
			t.Errorf("%s: %+v", name, got.Specs)
		}
		if len(model.asked) != len(answers) {
			t.Errorf("%s: the model was asked %d times", name, len(model.asked))
		}
		for _, r := range model.asked {
			if strings.Contains(r.System, "Dry plants") {
				t.Errorf("%s: the specification is in the rules", name)
			}
		}
	}
}

func TestCollectKeepsNamesOfUnreadSpecifications(t *testing.T) {
	reader := &withSpecs{unread: []session.CodeFile{{Path: "openspec/specs/jobs/spec.md", Reason: "It is too large."}}}
	got, err := Collect(t.Context(), &script{answers: []string{`{"files": []}`}}, reader, planned(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Specs) != 1 || got.Specs[0].Name != "jobs" || got.Specs[0].Unread != "It is too large." {
		t.Errorf("got %+v", got.Specs)
	}
}
