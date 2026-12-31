package server

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
)

func download(s *Server, id string) *httptest.ResponseRecorder {
	return call(s, "GET", "/api/sessions/"+id+"/openspec.zip", "")
}

// unpacked returns the texts of the files in the archive by the end of their names.
func unpacked(t *testing.T, w *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		texts[f.Name] = string(data)
	}
	return texts
}

// wantSpecFiles wants every criterion of the plan and a number in the files of the session.
func wantSpecFiles(t *testing.T, id string, p plan.Plan, texts map[string]string) {
	t.Helper()
	folder := "openspec/changes/ideamill-" + id + "/"
	spec := texts[folder+"specs/remind/spec.md"]
	for _, ticket := range p.Tickets {
		for _, criterion := range ticket.Acceptance {
			if !strings.Contains(spec, criterion) {
				t.Errorf("spec.md does not have %q:\n%s", criterion, spec)
			}
		}
	}
	for name, part := range map[string]string{"specs/remind/spec.md": "<!-- R1 -->", "tasks.md": "(R1", "traceability.md": "| R1 "} {
		if !strings.Contains(texts[folder+name], part) {
			t.Errorf("%s does not have %q:\n%s", name, part, texts[folder+name])
		}
	}
}

// breakSpec takes the results out of the first scenario of the stored specification.
func breakSpec(t *testing.T, s *Server, id string) {
	t.Helper()
	change(t, s, id, func(v *session.Session) {
		spec := v.Specs[planHash(v)]
		spec.Requirements[0].Scenarios[0].Then = nil
		v.Specs[planHash(v)] = spec
	})
}

func wantSentence(t *testing.T, w *httptest.ResponseRecorder, words string) {
	t.Helper()
	if !strings.Contains(w.Body.String(), words) {
		t.Errorf("the answer is %s, want %q in it", w.Body, words)
	}
	wantError(t, w, http.StatusUnprocessableEntity)
}

func TestSpecDownload(t *testing.T) {
	s := sessionServer(t)
	id, _ := specified(t, s) // none of the criteria has a condition
	change(t, s, id, func(v *session.Session) {
		v.NumberStatements(session.NoMessage, nil)
		v.Specs[planHash(v)].Requirements[0].From = []int{1}
	})
	texts := unpacked(t, download(s, id))
	wantSpecFiles(t, id, goodPlan(), texts)
	if table := texts["openspec/changes/ideamill-"+id+"/traceability.md"]; !strings.Contains(table, "| S1: "+reminder) {
		t.Errorf("the table does not have the statement:\n%s", table)
	}

	// Only the one of the present plan counts.
	change(t, s, id, func(v *session.Session) { v.Specs = map[string]plan.Spec{"other": v.Specs[planHash(v)]} })
	wantSentence(t, download(s, id), "When X, Y")
}

func TestSpecDownloadCompletes(t *testing.T) {
	s := sessionServer(t)
	id, _ := specified(t, s)
	change(t, s, id, func(v *session.Session) {
		spec := v.Specs[planHash(v)]
		spec.Requirements = spec.Requirements[:1]
		v.Specs[planHash(v)] = spec
	})
	wantSpecFiles(t, id, goodPlan(), unpacked(t, download(s, id)))

	breakSpec(t, s, id)
	wantSentence(t, download(s, id), "R1.1 has no then")
}

func TestExportWithoutSpecIsUnchanged(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	save(t, s, id, specPlan())
	texts := unpacked(t, download(s, id))
	v := read(t, s, id)
	want, err := openspec.Files(id, v.Brief, *v.Plan)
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
		if strings.Contains(text, "<!--") || strings.Contains(text, "R1") || strings.HasSuffix(name, "traceability.md") {
			t.Errorf("%s has something of a specification:\n%s", name, text)
		}
	}
}

func TestSpecPullRequest(t *testing.T) {
	s := sessionServer(t)
	h := withCreationHub(t, s) // keeps the texts of the tree
	id, stored := specified(t, s)
	answer[session.Session](t, approveBoth(s, id, stored.Hash, stored.SpecHash), http.StatusOK)
	change(t, s, id, func(v *session.Session) {
		v.Stage = session.StagePublished
		v.Issues = map[string]session.Issue{}
		for i, key := range []string{"remind", "send", "store"} {
			v.Issues[key] = session.Issue{Repo: "octo/shop", Number: i + 1}
		}
	})
	h.exists, h.main = true, strings.Repeat("1", 40)
	answer[tracker.SpecificationResult](t, bring(t, s, id, stored.Hash, "octo/shop"), http.StatusOK)
	wantSpecFiles(t, id, goodPlan(), h.files)

	h.calls = nil
	breakSpec(t, s, id)
	wantSentence(t, bring(t, s, id, stored.Hash, "octo/shop"), "R1.1 has no then")
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
}

func TestSpecNewRepo(t *testing.T) {
	s := sessionServer(t)
	h := withCreationHub(t, s)
	id := scoped(t, s)
	save(t, s, id, goodPlan())
	stored := answer[specReport](t, putSpec(t, s, id, report(t, s, id).Hash, "", plan.Spec{}), http.StatusOK)
	answer[session.Session](t, approveBoth(s, id, stored.Hash, stored.SpecHash), http.StatusOK)
	spec := read(t, s, id).Specs[stored.Hash]
	breakSpec(t, s, id)
	wantSentence(t, createIt(t, s, id, stored.Hash, nil), "Nothing was created")
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}

	change(t, s, id, func(v *session.Session) { v.Specs[stored.Hash] = spec })
	if w := createIt(t, s, id, stored.Hash, nil); w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	wantSpecFiles(t, id, goodPlan(), h.files)
}
