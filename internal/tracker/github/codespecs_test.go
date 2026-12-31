package github

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func specPath(name string) string { return "openspec/specs/" + name + "/spec.md" }

func TestReadCodeReadsSpecifications(t *testing.T) {
	h := &codeHub{
		tree: slices.Concat(blobs(specPath("jobs"), specPath("care"), specPath("Bad_Name"), "openspec/specs/care/design.md",
			"openspec/changes/x/specs/care/spec.md", "docs/openspec/specs/care/spec.md", "main.go"), sized(maxCodeFile+1, specPath("large"))),
		texts: map[string]string{specPath("care"): "# Care", specPath("jobs"): "a\x00b", "main.go": "package main"},
	}
	read, leftOut, got := mustRead(t, h, "main.go")
	if len(got.Specs) != 1 || got.Specs[0].Path != specPath("care") || got.Specs[0].Text != "# Care" {
		t.Errorf("specifications %+v", got.Specs)
	}
	if !slices.Equal(read, []string{"main.go"}) {
		t.Errorf("the code is %q", read)
	}
	for _, name := range []string{"jobs", "Bad_Name", "large"} {
		if !slices.Contains(leftOut, specPath(name)) {
			t.Errorf("%s is not among the files that were left out: %q", name, leftOut)
		}
	}
	for _, ref := range h.refs {
		if ref != codeCommit {
			t.Errorf("a file of the commit %s was read", ref)
		}
	}
}

func TestSpecificationsHaveTheirOwnLimits(t *testing.T) {
	code := numbered(MaxCodeFiles)
	tree := sized(maxCode/MaxCodeFiles, code...)
	for i := range MaxCodeFiles + 1 {
		tree = append(tree, sized(10, specPath(fmt.Sprintf("part%02d", i)))...)
	}
	read, leftOut, got := mustRead(t, &codeHub{tree: tree}, code...)
	if len(read) != MaxCodeFiles || len(got.Specs) != MaxCodeFiles || !slices.Equal(leftOut, []string{specPath("part12")}) {
		t.Errorf("%d files, %d specifications, left out %q", len(read), len(got.Specs), leftOut)
	}

	_, leftOut, got = mustRead(t, &codeHub{tree: sized(maxCodeFile, specPath("a"), specPath("b"), specPath("c"), specPath("d"))})
	if len(got.Specs) != 3 || !slices.Equal(leftOut, []string{specPath("d")}) {
		t.Errorf("%d specifications, left out %q", len(got.Specs), leftOut)
	}
}

func TestSpecificationsOfPrivateRepoNeedAYes(t *testing.T) {
	h := &codeHub{private: true, tree: blobs(specPath("care"))}
	if got, err := readCode(t, h, false); err == nil || len(got.Specs) != 0 || len(h.files) != 0 {
		t.Errorf("got %+v, %v, requested %s", got, err, strings.Join(h.files, " "))
	}
	if got, err := readCode(t, h, true); err != nil || len(got.Specs) != 1 {
		t.Errorf("with a yes: %+v, %v", got, err)
	}
}
