package openspec

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/session"
)

func TestDraftPassesTheStrictCheck(t *testing.T) {
	p, spec, statements := fullSpec()
	files := specFiles(t, session.Brief{Problem: "Plants die"}, p, spec, statements)
	before := text(t, files, "/proposal.md")
	draft, err := Draft(files, []string{"Answer this:\n## Why\n<b>who</b>?", "The score is 89 of 100."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(text(t, draft, "/proposal.md"), "\n")
	if lines[0] != "# Proposal" || !strings.Contains(lines[2], "DRAFT") || !strings.Contains(lines[2], "&lt;b>who") || !strings.Contains(lines[2], "89 of 100") {
		t.Errorf("proposal.md starts with %q", lines[:3])
	}
	if text(t, files, "/proposal.md") != before {
		t.Error("the files that it got have changed")
	}
	if err := CheckSpecFiles(draft); err != nil {
		t.Error(err)
	}

	program, err := exec.LookPath("openspec")
	if err != nil {
		t.Log("openspec is not installed, so its own validate did not run")
		return
	}
	dir := t.TempDir()
	write(t, dir, draft)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "validate", "ideamill-"+sessionID, "--strict", "--json", "--no-interactive")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "OPENSPEC_TELEMETRY=0", "DO_NOT_TRACK=1")
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("openspec validate: %v\n%s", err, out)
	}
}

func TestReadySpecificationIsNoDraft(t *testing.T) {
	p, spec, statements := fullSpec()
	files := specFiles(t, session.Brief{}, p, spec, statements)
	got, err := Draft(files, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		if got[i] != f {
			t.Errorf("%s has changed:\n%s", f.Name, got[i].Text)
		}
	}
	if _, err := Draft(nil, []string{"x"}, nil); err == nil {
		t.Error("files without proposal.md are marked")
	}
}
