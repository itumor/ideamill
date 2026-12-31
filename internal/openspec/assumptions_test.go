package openspec

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestDesignShowsCheckedAssumptions(t *testing.T) {
	p, spec, _ := fullSpec()
	brief := session.Brief{Assumptions: []string{"The list is sorted", "Mails go out.", "There is a queue", "People like plants"}}
	statement := func(id, text string) session.Statement {
		return session.Statement{ID: id, Kind: session.KindAssumption, Text: text}
	}
	statements := map[string]session.Statement{
		"S1": statement("S1", "The list is sorted"), "S2": statement("S2", "Mails go out."),
		"S3": statement("S3", "There is a queue"), "S4": statement("S4", "People like plants"),
	}
	checks := map[string]session.Check{
		"S1": {State: session.CheckRefuted, Critical: true, Evidence: []session.Proof{{File: "web/list.go", Line: 12, Says: "It keeps\n# the <b>order"}}},
		"S2": {State: session.CheckConfirmed, Evidence: []session.Proof{{File: "mail.go", Line: 3, Says: "It sends mails."}, {File: "smtp.go", Line: 7, Says: "It connects"}}},
		"S3": {State: session.CheckUnknown, Evidence: []session.Proof{}},
	}
	design := func(checks map[string]session.Check) string {
		t.Helper()
		files, err := SpecFilesWithChecks(sessionID, brief, p, plan.Complete(p, spec), statements, checks)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f.Name, "/design.md") {
				return f.Text
			}
		}
		t.Fatal("there is no design.md")
		return ""
	}
	wantIn(t, design(checks),
		"- Assumption: The list is sorted. State: refuted (critical). Code: web/list.go:12: It keeps # the &lt;b>order.\n",
		"- Assumption: Mails go out. State: confirmed. Code: mail.go:3: It sends mails; smtp.go:7: It connects.\n",
		"- Assumption: There is a queue. State: unknown.\n",
		"- Assumption: People like plants\n",
	)
	if strings.Contains(design(nil), "State:") || brief.Assumptions[0] != "The list is sorted" {
		t.Error("a session without checks gets states, or the brief changed")
	}
}
