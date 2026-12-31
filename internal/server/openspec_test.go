package server

import (
	"archive/zip"
	"bytes"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestOpenSpecZip(t *testing.T) {
	s := sessionServer(t)
	id := scoped(t, s)
	get := func(id string) (int, http.Header, []byte) {
		w := call(s, "GET", "/api/sessions/"+id+"/openspec.zip", "")
		return w.Code, w.Header(), w.Body.Bytes()
	}
	refused := func(id string, status int, words string) {
		t.Helper()
		w := call(s, "GET", "/api/sessions/"+id+"/openspec.zip", "")
		if !strings.Contains(w.Body.String(), words) {
			t.Errorf("the answer is %s, want %q in it", w.Body, words)
		}
		wantError(t, w, status)
	}
	refused(unknownID, http.StatusNotFound, "Choose a session")
	refused(id, http.StatusNotFound, "Make the plan first")

	p := goodPlan() // none of its criteria has a condition
	save(t, s, id, p)
	refused(id, http.StatusUnprocessableEntity, "When X, Y")

	p.Tickets[0].Acceptance[0] = "When a plant is added, the list shows it"
	p.Tickets[1].After = []string{"send"} // a circle
	save(t, s, id, p)
	refused(id, http.StatusUnprocessableEntity, "Correct the errors")

	p.Tickets[1].After = []string{}
	save(t, s, id, p)
	before := read(t, s, id)
	status, header, body := get(id)
	if status != http.StatusOK || header.Get("Content-Type") != "application/zip" ||
		header.Get("Content-Disposition") != `attachment; filename="ideamill-`+id+`.zip"` {
		t.Fatalf("status %d, header %v", status, header)
	}
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	folder := "openspec/changes/ideamill-" + id + "/"
	if want := []string{folder + "proposal.md", folder + "design.md", folder + "tasks.md", folder + "specs/remind/spec.md"}; !reflect.DeepEqual(names, want) {
		t.Errorf("files %q, want %q", names, want)
	}
	if after := read(t, s, id); after.Stage != session.StagePlanned || !reflect.DeepEqual(after, before) {
		t.Error("the download changed the session")
	}
}
